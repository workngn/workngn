package copies

import (
	"strings"
	"testing"
	"time"
)

// macOS shows everything of a person a second time, under the disk that holds it. No link leads there.
func TestClosedFoldersUnderTheirSecondPath(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	second := "/System/Volumes/Data" + w.home
	w.needSame(w.project, second+"/code/web-app")
	w.make()
	err := w.copies.Prepare(t.Context(), name, `ln -s "`+second+`/code/web-app/README.md" link`, time.Minute, []string{second + "/code"}, nil)
	if err == nil || !strings.Contains(err.Error(), "stays closed") {
		t.Errorf("prepare: %v", err)
	}
}
