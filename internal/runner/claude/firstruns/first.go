//go:build darwin || linux

package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"time"

	"workbench/internal/runner/area"
	"workbench/internal/runner/claude"
	"workbench/internal/runner/programs"
	"workbench/internal/runner/srt"
	"workbench/internal/runner/tool"
)

// trialPorts are those of the test builds for the browser, the page and the database, see deploy/trial/common.sh. The
// second pair is for the build of a pull request.
var trialPorts = []int{8480, 55480, 8481, 55481}

// checkFirst looks for whatever is missing or in the way. It asks the programs only for their version, with an empty
// home folder and without a key. It installs and stops nothing.
func checkFirst(beside bool, claudePath string, helper []string, ports []int) error {
	if !beside {
		if err := besideNone(); err != nil {
			return err
		}
	}
	if info, err := os.Stat(claudePath); err != nil || info.IsDir() || info.Mode()&0o111 == 0 {
		return errors.New("Claude Code wasn't found on this computer")
	}
	if !beside {
		for _, port := range ports {
			if connection, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), time.Second); err == nil {
				connection.Close()
				return errors.New("Workngn Trial is running on this Mac. Double-click \"Stop Workngn\" in its folder, then start this again")
			}
		}
	}
	if version, err := versionOf(helper, claudePath); err != nil {
		return errors.New("Claude Code doesn't say its version, so it can't be used here")
	} else if tool.Older(version, claude.OldestVersion) {
		return fmt.Errorf("Claude Code %s is too old. Update it to %s or newer", version, claude.OldestVersion)
	}
	if !beside {
		return nil
	}
	if _, err := exec.LookPath("node"); err != nil {
		return errors.New("these five runs need the program Node, and it wasn't found. \"Read me first\" says how to get it")
	}
	path, err := exec.LookPath("srt")
	if err != nil {
		return errors.New("these five runs need the program Sandbox Runtime " + srt.Version + ", and it wasn't found. \"Read me first\" says how to get it")
	}
	if version, err := versionOf(helper, path); err != nil || version != srt.Version {
		return errors.New("these five runs need Sandbox Runtime in exactly the version " + srt.Version + ", and this Mac has another one. \"Read me first\" says how to get it")
	}
	return nil
}

var versionText = regexp.MustCompile(`^v?(\d+\.\d+\.\d+)\b`)

// versionOf asks a program for its version. It gets no key and none of the person's settings.
func versionOf(helper []string, path string) (string, error) {
	empty, err := os.MkdirTemp("", "workbench-version-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(empty)
	out, err := programs.Ask(context.Background(), helper, []string{"HOME=" + empty, "TMPDIR=" + empty, "CLAUDE_CONFIG_DIR=" + empty, "PATH=" + os.Getenv("PATH"),
		"DISABLE_AUTOUPDATER=1", "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1"}, path, "--version")
	if err != nil {
		return "", err
	}
	found := versionText.FindStringSubmatch(out)
	if found == nil {
		return "", errors.New("this isn't a version")
	}
	return found[1], nil
}

// besideNone refuses the ten runs on a computer with a Workngn. Only Claude Code's own sandbox would keep it away from
// the messages there, and these runs are to find out whether that one holds.
func besideNone() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	if local, err := area.Find(home); err != nil {
		return err
	} else if local != nil {
		return errors.New("this Mac has a Workngn of its own, and these ten runs could reach its messages if Claude Code's limits don't hold. Only the five runs beside a Workngn work here")
	}
	return nil
}
