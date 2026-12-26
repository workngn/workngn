package programs

import (
	"context"
	"errors"
	"os/exec"
	"time"
)

// ErrBlocked says that bubblewrap is there, but the system stops it. Ubuntu does since 24.04, with AppArmor, and so do
// many containers.
var ErrBlocked = errors.New("this system doesn't let bubblewrap start, so nothing would keep an agent in its folder. https://workngn.ai/docs/runner/#linux says what helps")

// Bubblewrap starts it for a moment, with what the sandboxes of the coding tools ask of it: programs and a network of
// its own. It returns exec.ErrNotFound or ErrBlocked if no agent could work with it.
func Bubblewrap() error {
	path, err := exec.LookPath("bwrap")
	if err != nil {
		return exec.ErrNotFound
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if exec.CommandContext(ctx, path, "--die-with-parent", "--unshare-net", "--unshare-pid",
		"--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc", "/bin/sh", "-c", ":").Run() != nil {
		return ErrBlocked
	}
	return nil
}
