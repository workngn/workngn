package copies

import (
	"os"
	"testing"
	"time"
)

func TestKnowsWhenAFolderWasMade(t *testing.T) {
	t.Parallel()
	path := t.TempDir() + "/folder"
	os.Mkdir(path, 0o700)
	first := born(path)
	if first == 0 {
		t.Skip("this disk doesn't say it")
	}
	if age := time.Since(time.Unix(0, first)); age < -time.Minute || age > time.Minute {
		t.Errorf("made %v ago", age)
	}
	os.Chtimes(path, time.Unix(1, 0), time.Unix(1, 0))
	if born(path) != first {
		t.Error("it changed")
	}
	os.Remove(path)
	time.Sleep(50 * time.Millisecond)
	os.Mkdir(path, 0o700)
	if born(path) == first {
		t.Error("a new folder looks like the old one")
	}
}
