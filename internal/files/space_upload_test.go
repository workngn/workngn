package files_test

import (
	"errors"
	"strings"
	"syscall"
	"testing"

	"workbench/internal/files"
)

func TestNoSpaceLeavesNoUpload(t *testing.T) {
	for _, stage := range files.UploadStages {
		t.Run(stage, func(t *testing.T) {
			s := setUp(t, 1000)
			free := files.RefuseUpload(s.Service, stage)
			const photo = files.PhotoWithPlace
			_, err := s.Upload(t.Context(), s.acme, s.ana, "photo.jpg", int64(len(photo)), strings.NewReader(photo))
			if !errors.Is(err, syscall.ENOSPC) {
				t.Fatal(err)
			}
			if rows, contents := s.count(t); rows != 0 || contents != 0 {
				t.Fatalf("%d rows and %d files", rows, contents)
			}
			free()
			got := s.upload(t, "photo.jpg", photo)
			if data := s.read(t, got.ID); len(data) != len(photo) || strings.Contains(data, "48,51.5N") {
				t.Fatalf("photo after retry: %q", data)
			}
			if rows, contents := s.count(t); rows != 1 || contents != 1 {
				t.Fatalf("%d rows and %d files", rows, contents)
			}
		})
	}
}
