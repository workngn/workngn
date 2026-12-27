package skills

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"testing"
)

func invoiceFiles() []File {
	files := []File{
		{Path: "SKILL.md", Text: "See templates/invoice.txt and tables/items.csv."},
		{Path: "templates/invoice.txt", Text: "Total: {{total}}\n"},
		{Path: "tables/items.csv", Text: "item,price\r\npen,2\r\n"},
		{Path: "scripts/total.sh", Text: "echo total\n"},
		{Path: "scripts/check.sh", Text: "echo check\n"},
	}
	for i := 0; i < 26; i++ {
		files = append(files, File{Path: fmt.Sprintf("templates/parts/%02d.txt", i), Text: fmt.Sprintf("  Part %d €\n", i)})
	}
	return files
}

func previewInvoice(files []File) (Imported, error) {
	entries := make([]any, len(files))
	for i, f := range files {
		entries[i] = file(f.Path, f.Text)
	}
	return unpack(bytes.NewReader(pack(entries...)), place{owner: "acme", project: "invoice"})
}

func TestThirtyFileImport(t *testing.T) {
	files := invoiceFiles()
	got, err := previewInvoice(files)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Files, files) {
		t.Fatal("the archive changed during import")
	}
	content := Content{Description: "Invoice", Instructions: got.Files[0].Text, Files: got.Files[1:]}
	cleaned, err := content.clean()
	if err != nil || cleaned.Instructions != files[0].Text || len(cleaned.Files) != 30 {
		t.Fatalf("clean: %v", err)
	}
	for _, f := range files[1:] {
		if !slices.Contains(cleaned.Files, f) {
			t.Errorf("save changed %s", f.Path)
		}
	}
}

// The runner writes them on any system, so two names that are one on a Mac are refused everywhere.
func TestClashingNamesOfFiles(t *testing.T) {
	for _, path := range []string{"Templates/INVOICE.txt", "Templates/other.txt", "Templates", "skill.md", "templates/invoice.txt/part"} {
		files := append(invoiceFiles()[1:], File{Path: path, Text: "different"})
		_, err := Content{Description: "Invoice", Instructions: "Read it.", Files: files}.clean()
		var file FileError
		if !errors.Is(err, ErrPathTaken) || !errors.As(err, &file) || file.Path != path {
			t.Errorf("%s: %v", path, err)
		}
	}
}
