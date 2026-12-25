package process

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Gone proves that nothing of a run works any more. Only CheckGone makes one, so whoever asks for it can't
// be called without the check. It's true for the moment of the check, so don't keep it.
type Gone struct{ run string }

// Of says if it is about this run. An empty Gone is about none.
func (g Gone) Of(run string) bool { return run != "" && g.run == run }

// StillThere is the error of CheckGone while something of the run works, or may do so.
type StillThere struct{ Left []Process }

func (s *StillThere) Error() string {
	return fmt.Sprintf("%d programs of the run may still work", len(s.Left))
}

// CheckGone ends what a run left behind, as CleanUp does, and proves that nothing is left. Path is the
// run's record. Without a record, the run never started. But its folder must be there, because otherwise
// this is probably the wrong path.
func CheckGone(path, run string) (Gone, error) {
	if run == "" {
		return Gone{}, errors.New("which run should be gone?")
	}
	if info, err := os.Stat(filepath.Dir(path)); err != nil || !info.IsDir() {
		return Gone{}, errors.New("the run's own folder isn't there")
	}
	switch r, err := load(path); {
	case errors.Is(err, fs.ErrNotExist):
		return Gone{run}, nil
	case err != nil:
		return Gone{}, fmt.Errorf("couldn't read what a run left behind: %w", err)
	case r.Run != run:
		return Gone{}, errors.New("this is the list of another run")
	}
	left, err := CleanUp(path)
	if err != nil {
		return Gone{}, err
	}
	if len(left) > 0 {
		return Gone{}, &StillThere{left}
	}
	return Gone{run}, nil
}
