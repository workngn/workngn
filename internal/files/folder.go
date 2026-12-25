package files

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"

	"github.com/jackc/pgx/v5/pgtype"
)

// Folder holds the contents. This is the only code that knows where they are, so another kind of
// storage can take its place.
type Folder struct{ root *os.Root } // a Root never leaves its folder, whatever a name says

// OpenFolder also creates the folder if it's missing. Only the server's own user can look into it.
func OpenFolder(path string) (*Folder, error) {
	if err := os.MkdirAll(path, 0o700); err != nil {
		return nil, fmt.Errorf("open the folder for files: %w", err)
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, fmt.Errorf("open the folder for files: %w", err)
	}
	return &Folder{root}, nil
}

// Save stores a new content, and returns when it would also survive a power cut.
func (f *Folder) Save(id string, content io.Reader) (size int64, err error) {
	file, err := f.root.OpenFile(id, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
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

// change lets do rewrite parts of a content. Do it before anyone can open the file.
func (f *Folder) change(id string, do func(*os.File) error) error {
	file, err := f.root.OpenFile(id, os.O_RDWR, 0)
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
