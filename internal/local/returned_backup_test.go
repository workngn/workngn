package local

import (
	"fmt"
	"os"
	"testing"
)

func TestWhichCopiesAppearInBackups(t *testing.T) {
	p := Place{Folder: t.TempDir()}
	if err := os.Mkdir(p.path("backups"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"saved-shop.tar", "shop.tar", "unused-before-update-shop.tar", "saved-shop.zip"} {
		if err := os.WriteFile(p.path("backups", name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	list := p.Backups()
	if len(list) != 1 || list[0].Name != "saved-shop.tar" || list[0].Opens || list[0].Newer {
		t.Fatalf("expected only the damaged manual backup, got %+v", list)
	}
}

func TestOpeningBackupsDoesNotRotateEarlierWork(t *testing.T) {
	p := Place{Folder: t.TempDir()}
	if err := os.Mkdir(p.path("backups"), 0o700); err != nil {
		t.Fatal(err)
	}
	for day := 1; day <= 5; day++ {
		for _, kind := range []string{beforeOpen, beforeUpdate, beforeBack} {
			name := fmt.Sprintf("%s%s202612%02d-120000.000000.tar", unused, kind, day)
			path := p.path("backups", name)
			if err := os.WriteFile(path, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			p.use(path)
		}
	}
	for kind, want := range map[string]int{beforeOpen: 5, beforeUpdate: 3, beforeBack: 3} {
		if got := len(p.backups(kind)); got != want {
			t.Errorf("%s: kept %d, want %d", kind, got, want)
		}
	}
}
