package local

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"workbench/internal/backup"
	"workbench/internal/database"
)

// saved begins the name of a backup that somebody asked for. Nothing ever deletes it.
const saved = "saved-"

// Kept is how many backups stay from before an update, and as many from before going back. All others stay.
const Kept = kept

// Backup is one in the folder.
type Backup struct {
	Name, Path string
	Why        string // "saved" by a person, or made by itself before an "update", before going "back", or before an "opening"
	Made       time.Time
	Size       int64 // bytes
	Files      int   // uploaded ones that it holds
	Missing    int   // others whose content was already gone from the folder, so it doesn't hold them
	Opens      bool  // with this version
	Newer      bool  // only a newer version can open it. If it doesn't open either way, it's damaged
}

// Backups returns those that a person can open, the newest first. It only reads how each one begins. Whether one is
// whole, opening it checks.
func (p *Place) Backups() []Backup {
	var all []Backup
	for kind, why := range map[string]string{saved: "saved", beforeUpdate: "update", beforeBack: "back", beforeOpen: "opening"} {
		for _, path := range p.backups(kind) {
			info, err := os.Stat(path)
			if err != nil {
				continue // it was just deleted
			}
			one := Backup{Name: filepath.Base(path), Path: path, Why: why, Made: info.ModTime(), Size: info.Size()}
			first, missing, err := look(path)
			if one.Opens, one.Newer = err == nil, errors.Is(err, database.ErrNewer); one.Opens || one.Newer {
				one.Made, one.Files, one.Missing = first.Made, first.Files-missing, missing
			}
			all = append(all, one)
		}
	}
	slices.SortFunc(all, func(a, b Backup) int {
		if order := b.Made.Compare(a.Made); order != 0 {
			return order
		}
		return strings.Compare(a.Name, b.Name)
	})
	return all
}

func look(path string) (first backup.About, missing int, err error) {
	from, err := os.Open(path)
	if err != nil {
		return backup.About{}, 0, err
	}
	defer from.Close()
	first, err = backup.Look(from, latest())
	if missing, end := backup.Missing(from); end == nil {
		return first, missing, err
	}
	return first, 0, err // it was cut off, and opening it says so
}

// SaveBackup makes a backup that stays until a person deletes it. Workngn may go on running.
func (d *Database) SaveBackup(ctx context.Context, out io.Writer) (Backup, error) {
	size, uploads, err := d.size(ctx)
	if err != nil {
		return Backup{}, err
	}
	if err := d.place.fits(size + uploads); err != nil {
		return Backup{}, err
	}
	path, report, err := d.write(ctx, saved, out)
	if err != nil {
		return Backup{}, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return Backup{}, err
	}
	first, _, err := look(path)
	newer := errors.Is(err, database.ErrNewer) // an older version saved it. It's whole all the same
	if err != nil && !newer {
		return Backup{}, err
	}
	return Backup{Name: filepath.Base(path), Path: path, Why: "saved", Made: first.Made, Size: info.Size(), Files: report.Files, Missing: report.Missing, Opens: !newer, Newer: newer}, nil
}

// Running is the database of a Workngn that already serves this folder, for whoever only wants to read it.
func Running(folder string) (*Database, error) {
	folder, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return nil, fmt.Errorf("can't open the folder of this Workngn: %w", err)
	}
	p := &Place{Folder: folder}
	return &Database{Address: address(p.path("run"), user), place: p}, nil
}
