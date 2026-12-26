package files

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"syscall"

	"github.com/jackc/pgx/v5/pgtype"
)

// Folder holds the contents. This is the only code that knows where they are, so another kind of
// storage can take its place.
type Folder struct {
	root       *os.Root // a Root never leaves its folder, whatever a name says
	openUpload func(string, int, os.FileMode) (uploadFile, error)
}

type uploadFile interface {
	io.WriteCloser
	io.ReaderAt
	io.WriterAt
	Stat() (os.FileInfo, error)
	Sync() error
}

// noFolder adds the system's reason, such as "permission denied", without the path.
func noFolder(what string, err error) error {
	reason := "unknown"
	if number, ok := errors.AsType[syscall.Errno](err); ok {
		reason = number.Error()
	}
	return fmt.Errorf("can't %s FILES_FOLDER: %s. Choose a folder that the server may write to, like /var/lib/workngn/files", what, reason)
}

// OpenFolder also creates the folder if it's missing. Only the server's own user can look into it.
func OpenFolder(path string) (*Folder, error) {
	if err := os.MkdirAll(path, 0o700); err != nil {
		return nil, noFolder("open", err)
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, noFolder("open", err)
	}
	return &Folder{root: root, openUpload: func(name string, flag int, mode os.FileMode) (uploadFile, error) {
		return root.OpenFile(name, flag, mode)
	}}, nil
}

// CheckWritable tries a new file without touching any uploads.
func (f *Folder) CheckWritable() error {
	name := ".check-" + rand.Text()
	file, err := f.root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err == nil {
		_, err = file.WriteString("test")
		err = errors.Join(err, file.Close(), f.root.Remove(name))
	}
	if err != nil {
		return noFolder("write to", err)
	}
	return nil
}

// Save stores a new content, and returns when it would also survive a power cut.
func (f *Folder) Save(id string, content io.Reader) (size int64, err error) {
	file, err := f.openUpload(id, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return 0, err
	}
	size, err = io.Copy(file, content)
	if err == nil {
		err = file.Sync()
	}
	return size, errors.Join(err, file.Close())
}

// Open gives a content, which the caller must close.
func (f *Folder) Open(id string) (*os.File, error) { return f.root.Open(id) }

// Has says whether a content is there with this size. One that was cut off while it was saved is smaller.
func (f *Folder) Has(id string, size int64) (bool, error) {
	info, err := f.root.Lstat(id)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil && info.Mode().IsRegular() && info.Size() == size, err
}

// change lets do rewrite parts of a content. Do it before anyone can open the file.
func (f *Folder) change(id string, do func(uploadFile) error) error {
	file, err := f.openUpload(id, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	return errors.Join(do(file), file.Close())
}

// Remove deletes a content. It's fine if it's already gone.
func (f *Folder) Remove(id string) error {
	if err := f.root.Remove(id); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// IsEmpty says whether nothing is in the folder.
func (f *Folder) IsEmpty() (bool, error) {
	folder, err := f.root.Open(".")
	if err != nil {
		return false, err
	}
	defer folder.Close()
	_, err = folder.Readdirnames(1)
	if errors.Is(err, io.EOF) {
		return true, nil
	}
	return false, err
}

// IsID says whether a content can have this name.
func IsID(name string) bool {
	var id pgtype.UUID
	return id.Scan(name) == nil && id.String() == name
}
