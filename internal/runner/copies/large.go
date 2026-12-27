package copies

import (
	"crypto/sha1"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
)

// Git LFS keeps large files outside of the commits, with a small pointer in their place. Normally
// it's a program that Git starts for each file. We do its work ourselves, so none has to start.

var pointerText = regexp.MustCompile(`^version https://git-lfs\.github\.com/spec/v1\noid sha256:([0-9a-f]{64})\nsize ([0-9]+)\n?$`)

const longestPointer = 1024

// readPointer returns ok if the file holds a pointer instead of the large content.
func readPointer(file *os.File) (oid string, size int64, ok bool) {
	text, err := io.ReadAll(io.LimitReader(file, longestPointer+1))
	if _, back := file.Seek(0, io.SeekStart); err != nil || back != nil {
		return "", 0, false
	}
	found := pointerText.FindSubmatch(text)
	if found == nil {
		return "", 0, false
	}
	size, err = strconv.ParseInt(string(found[2]), 10, 64)
	return string(found[1]), size, err == nil
}

func (r *run) largePath(oid string) string {
	return filepath.Join(r.Large, "objects", oid[:2], oid[2:4], oid)
}

// largeNames finds the files of the copy that belong to Git LFS. Links and folders never do.
func (r *run) largeNames(index string) ([]string, error) {
	all, err := r.withIndex(index, nil, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil || len(all) == 0 {
		return nil, err
	}
	out, err := r.withIndex(index, all, "check-attr", "-z", "--stdin", "filter")
	if err != nil {
		return nil, err
	}
	var names []string
	for parts := range slices.Chunk(fields(out), 3) { // name, "filter", value
		if len(parts) == 3 && parts[2] == "lfs" && r.isPlainFile(parts[0]) {
			names = append(names, parts[0])
		}
	}
	slices.Sort(names)
	return slices.Compact(names), nil
}

// isPlainFile also says no if a folder on the way is a link.
func (r *run) isPlainFile(name string) bool {
	info, err := os.Lstat(filepath.Join(r.here(), name))
	return err == nil && info.Mode().IsRegular() && r.inPlainFolders(name)
}

func (r *run) inPlainFolders(name string) bool {
	for folder := filepath.Dir(name); folder != "."; folder = filepath.Dir(folder) {
		if info, err := os.Lstat(filepath.Join(r.here(), folder)); err != nil || !info.IsDir() {
			return false
		}
	}
	return true
}

// fillLarge puts the large files in the place of their pointers, as far as this computer has them.
func (r *run) fillLarge() error {
	names, err := r.largeNames("index")
	if err != nil {
		return err
	}
	for _, name := range names {
		filled, err := r.fillOne(name)
		if err != nil {
			return fmt.Errorf("copy the large file %q: %w", name, err)
		}
		if !filled {
			r.MissingLarge = append(r.MissingLarge, name)
		}
	}
	return nil
}

func (r *run) fillOne(name string) (filled bool, err error) {
	path := filepath.Join(r.here(), name)
	file, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer file.Close()
	oid, _, isPointer := readPointer(file)
	if !isPointer {
		return true, nil // it was committed whole
	}
	info, err := file.Stat()
	if err != nil {
		return false, err
	}
	content, err := os.Open(r.largePath(oid))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer content.Close()
	hash := sha256.New()
	if err := copyOver(content, path, info.Mode().Perm(), hash); err != nil {
		return false, err
	}
	if fmt.Sprintf("%x", hash.Sum(nil)) != oid {
		return false, errors.New("the content in Git LFS is damaged")
	}
	if r.Hydrated == nil {
		r.Hydrated = map[string]string{}
	}
	r.Hydrated[pathMark(name)] = fmt.Sprintf("%t:%s", info.Mode()&0o100 != 0, oid)
	return true, nil
}

// Git sees a hydrated file as modified because its index still holds the pointer.
func (r *run) sameLarge(name, before string) (bool, error) {
	file, err := os.Open(filepath.Join(r.here(), name))
	if err != nil {
		return false, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return false, err
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return false, err
	}
	return before == fmt.Sprintf("%t:%x", info.Mode()&0o100 != 0, hash.Sum(nil)), nil
}

type largeFile struct{ name, mode, hash string }

// saveLarge puts large files into the store of Git LFS, and their pointers into Git's data.
func (r *run) saveLarge(index string, before map[string]file, leaveOut []string) ([]largeFile, error) {
	names, err := r.largeNames(index)
	if err != nil {
		return nil, err
	}
	var files []largeFile
	for _, name := range names {
		if slices.Contains(leaveOut, name) {
			continue
		}
		text, mode, err := r.storeLarge(filepath.Join(r.here(), name))
		if err != nil {
			return nil, fmt.Errorf("save the large file %q: %w", name, err)
		}
		hash := r.blobHash(text)
		if before[name].hash != hash {
			if _, err := r.inCopy(text, "hash-object", "-w", "--stdin"); err != nil {
				return nil, err
			}
		}
		files = append(files, largeFile{name, mode, hash})
	}
	return files, nil
}

// storeLarge returns what the commit gets in place of the file.
func (r *run) storeLarge(path string) (text []byte, mode string, err error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, "", err
	}
	mode = "100644"
	if info.Mode()&0o100 != 0 {
		mode = "100755"
	}
	if _, _, isPointer := readPointer(file); isPointer || info.Size() == 0 {
		text, err = io.ReadAll(file)
		return text, mode, err
	}
	hash := sha256.New()
	size, err := io.Copy(hash, file)
	if err != nil {
		return nil, "", err
	}
	oid := fmt.Sprintf("%x", hash.Sum(nil))
	text = fmt.Appendf(nil, "version https://git-lfs.github.com/spec/v1\noid sha256:%s\nsize %d\n", oid, size)
	if known, err := os.Stat(r.largePath(oid)); err == nil && known.Size() == size {
		return text, mode, nil
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return nil, "", err
	}
	if err := os.MkdirAll(filepath.Dir(r.largePath(oid)), 0o755); err != nil {
		return nil, "", err
	}
	return text, mode, copyOver(file, r.largePath(oid), 0o644, io.Discard)
}

// blobHash is the name that Git gives to a file with this content.
func (r *run) blobHash(text []byte) string {
	head := fmt.Appendf(nil, "blob %d\x00", len(text))
	if r.Format == "sha256" {
		return fmt.Sprintf("%x", sha256.Sum256(append(head, text...)))
	}
	return fmt.Sprintf("%x", sha1.Sum(append(head, text...)))
}
