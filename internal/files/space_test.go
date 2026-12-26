package files

import (
	"errors"
	"os"
	"strings"
	"syscall"
	"testing"
)

// Keep real files so the tests can check both partial writes and cleanup.
type fullFile struct {
	uploadFile
	stage string
}

func (f fullFile) Write(p []byte) (int, error) {
	if f.stage == "middle" {
		n, _ := f.uploadFile.Write(p[:len(p)/2])
		return n, syscall.ENOSPC
	}
	return f.uploadFile.Write(p)
}

func (f fullFile) Sync() error {
	if f.stage == "sync" {
		return syscall.ENOSPC
	}
	return f.uploadFile.Sync()
}

func (f fullFile) Close() error {
	err := f.uploadFile.Close()
	if f.stage == "close" {
		return errors.Join(err, syscall.ENOSPC)
	}
	return err
}

func (f fullFile) WriteAt(p []byte, off int64) (int, error) {
	if f.stage == "place" {
		return 0, syscall.ENOSPC
	}
	return f.uploadFile.WriteAt(p, off)
}

func RefuseUpload(s *Service, stage string) func() {
	open := s.folder.openUpload
	s.folder.openUpload = func(id string, flag int, mode os.FileMode) (uploadFile, error) {
		if stage == "start" {
			return nil, syscall.ENOSPC
		}
		file, err := open(id, flag, mode)
		return fullFile{file, stage}, err
	}
	return func() { s.folder.openUpload = open }
}

// The location note makes the server rewrite part of the finished picture.
const PhotoWithPlace = "\xff\xd8\xff\xe1\x00\x42http://ns.adobe.com/xap/1.0/\x00<exif:GPSLatitude=\"48,51.5N\"/>"

var UploadStages = []string{"start", "middle", "sync", "close", "place"}

func TestFullDiskInFolder(t *testing.T) {
	folder, err := OpenFolder(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer folder.root.Close()
	s := New(nil, folder, 1000)
	for _, stage := range UploadStages {
		file := File{ID: stage, Size: int64(len(PhotoWithPlace))}
		free := RefuseUpload(s, stage)
		err := s.receive(&file, strings.NewReader(PhotoWithPlace))
		free()
		if !errors.Is(err, syscall.ENOSPC) || errors.Is(err, ErrIncomplete) {
			t.Errorf("%s: %v", stage, err)
		}
		file.ID = stage + "-retry"
		if err := s.receive(&file, strings.NewReader(PhotoWithPlace)); err != nil {
			t.Fatal(err)
		}
		saved, err := folder.root.ReadFile(file.ID)
		if err != nil || len(saved) != len(PhotoWithPlace) || strings.Contains(string(saved), "48,51.5N") {
			t.Fatalf("retry %s: %q, %v", stage, saved, err)
		}
	}
}
