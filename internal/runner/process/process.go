// Package process starts one program for a run, and makes sure that the program and everything it
// started is gone afterwards.
//
// Between the runner and the program sits a helper: the runner's own program, started a second
// time. It keeps a list of the whole family on disk. If the runner disappears, even by force, the
// helper ends the family. If the helper disappears, the runner does it, from the same list. If both
// are gone, CleanUp does it when the runner starts again.
//
// We end a program only if we can prove that it belongs to the run: by its parent, also one that has
// ended since, by the run's label in its environment, or by its group or session, while someone we know
// lives in it. Their numbers are given out again later, so an old record proves nothing about them. On Linux, the system
// itself keeps the family together. On macOS, a program can get away from all of that, for example a
// Perl script that quickly forks twice, because the system hides the environment of its own programs.
// So at the end we also look for younger programs that have the run's folders open. We don't end those,
// because they could be the person's editor. We name them in Left, and until they are gone, nobody may
// save the copy. Someone who gets away and also has nothing open there isn't found.
package process

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"workbench/internal/runner/area"
)

// Label is the name of the environment variable that marks every program of a run.
const Label = "WORKBENCH_RUN"

// ErrNotHere means that this system can't run agents yet.
var ErrNotHere = errors.New("agents can't run on this system yet, only on macOS and Linux")

// ErrStartedBefore means that there is already a record for this run. Whatever became of it, it must
// not start a second time.
var ErrStartedBefore = errors.New("this run was already started once")

// ErrHelperLost means that the helper ended before it said whether the program has started. So it
// perhaps has.
var ErrHelperLost = errors.New("the helper ended before the program started")

// Command says what to start.
type Command struct {
	Helper []string // the runner's own program, with the arguments that make it call Helper
	// Area says what keeps the program away from a Workngn that runs on this computer. Without it, nothing starts.
	Area   area.Kind
	Run    string   // the run's ID, which nothing else uses
	Record string   // the file for the list. It must not exist yet
	Path   string   // the program, as an absolute path
	Args   []string // without the program's name. Everyone on the computer can read them
	Env    []string // everything that the program gets, except the label
	Folder string   // where it starts
	// Folders are all folders of this run, with links followed. Nobody else should have them open.
	Folders []string
	Grace   time.Duration // how long it may take to end after a polite request
	// Longest is when the helper ends the run by itself, also while the computer sleeps. The runner has its
	// own limit, but something could freeze the runner, and then a run would go on and cost money.
	Longest time.Duration
}

// Process is one running program.
type Process struct {
	PID    int `json:"pid"`
	Parent int `json:"parent"`
	Group  int `json:"group"`
	// Session is the helper's number for everything that the program started, unless it left on purpose.
	Session int `json:"session"`
	// Started tells apart two programs that got the same number, one after the other.
	Started string `json:"started"`
	Name    string `json:"name"`
	// Birth is a number that grows with every program, and is never used again while the computer runs.
	// Mother is the one of the program that started this one, also if that has ended. Linux doesn't tell.
	Birth  uint64 `json:"birth,omitempty"`
	Mother uint64 `json:"mother,omitempty"`
	// Holds is what it has open in the run's folders. If it's there, we couldn't prove that the program
	// belongs to the run, so we didn't try to end it.
	Holds string `json:"holds,omitempty"`
	// loose means that only its group or session says that it belongs to the run.
	loose bool
}

func (p Process) same(other Process) bool { return p.PID == other.PID && p.Started == other.Started }

// End says how the program ended.
type End struct {
	Code       int       // what the program returned, or -1 if it was ended by force
	Forced     bool      // the program itself had to be ended by force
	HelperLost bool      // the helper disappeared, so Code isn't known
	TooMany    int       // how many programs it had, if it was ended because of that. Otherwise 0
	TooLong    bool      // the helper ended it, because it ran longer than Longest
	NoRoom     bool      // for a while, it couldn't start programs, because the person has too many
	Left       []Process // what still runs, or may do so. Normally empty. Otherwise, nobody may touch the copy
}

// record is the file on disk. It exists before anything starts.
type record struct {
	Run    string    `json:"run"`
	Helper *Process  `json:"helper,omitempty"`
	Family []Process `json:"family"`
	// These stay after the family is gone, so that a later look finds who still has the folders open.
	Folders []string `json:"folders,omitempty"`
	Since   uint64   `json:"since,omitempty"` // the helper's Birth. Older programs can't belong to the run
	// Boot is this start of the computer. After the next one, Birth and Mother count from the beginning.
	Boot string `json:"boot,omitempty"`
}

func create(path string, r record) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return ErrStartedBefore
	}
	if err != nil {
		return err
	}
	return errors.Join(json.NewEncoder(file).Encode(r), file.Sync(), file.Close())
}

// save replaces the file in one step, so nobody ever finds half a list.
func save(path string, r record) error {
	file, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	err = errors.Join(json.NewEncoder(file).Encode(r), file.Close())
	if err == nil {
		err = os.Rename(file.Name(), path)
	}
	if err != nil {
		os.Remove(file.Name())
	}
	return err
}

func load(path string) (r record, err error) {
	file, err := os.Open(path)
	if err != nil {
		return r, err
	}
	defer file.Close()
	return r, json.NewDecoder(io.LimitReader(file, 64<<20)).Decode(&r)
}
