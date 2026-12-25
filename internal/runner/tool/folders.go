package tool

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode"
)

// Spelled returns a path as the system writes it, with links followed. A disk may also know the folder
// in capitals or with another é, but whoever compares letters doesn't. What isn't there yet keeps its
// name.
func Spelled(path string) string {
	if real, ok := realName(path); ok {
		return real
	}
	up := filepath.Dir(path)
	if up == path {
		return path
	}
	return filepath.Join(Spelled(up), filepath.Base(path))
}

// Spelled returns the job with all open folders as the system writes them.
func (job Job) Spelled() Job {
	job.Folder, job.Copy, job.Temp = Spelled(job.Folder), Spelled(job.Copy), Spelled(job.Temp)
	if job.Skills != "" {
		job.Skills = Spelled(job.Skills)
	}
	job.Read = slices.Clone(job.Read)
	for i, folder := range job.Read {
		job.Read[i] = Spelled(folder)
	}
	return job
}

// Reads are the folders that the agent may only read.
func (job Job) Reads() []string {
	if job.Skills == "" {
		return job.Read
	}
	return append(slices.Clone(job.Read), job.Skills)
}

// BothWays adds the system's spelling to each path. For what stays closed, both count.
func BothWays(paths []string) (all []string) {
	for _, path := range paths {
		for _, way := range []string{path, Spelled(path)} {
			if !slices.Contains(all, way) && Plain(way) == nil {
				all = append(all, way)
			}
		}
	}
	return all
}

// On macOS, everything that isn't part of the system has a second path that begins like this.
const second = "/System/Volumes/Data"

// Inside says if path is folder or somewhere in it, however they are written: in capitals, with é as
// one letter or two, or by a second path. For that, it asks the disk. Both are clean absolute paths.
func Inside(path, folder string) bool {
	if within(path, folder) || runtime.GOOS == "darwin" && within(second+path, folder) {
		return true
	}
	there, err := os.Stat(folder)
	if err != nil {
		return false // nothing that exists can be in it
	}
	for {
		if info, err := os.Stat(path); err == nil && os.SameFile(info, there) {
			return true
		}
		up := filepath.Dir(path)
		if up == path {
			return false
		}
		path = up
	}
}

func within(path, folder string) bool {
	path, folder = strings.ToLower(path), strings.ToLower(folder)
	return path == folder || folder == "/" || strings.HasPrefix(path, folder+"/")
}

// Shared are the folders for temporary files of all programs. Anyone's files can be there.
func Shared() []string { return []string{"/tmp", "/var/tmp", filepath.Clean(os.TempDir())} }

// CheckFolders refuses a job whose folders, commands or websites could open more than they should. closed is
// everything that stays shut on this computer.
func (job Job) CheckFolders(home string, closed []string) error {
	for _, folder := range slices.Concat([]string{job.Folder, job.Copy, job.Temp}, job.Reads()) {
		if err := Plain(folder); err != nil {
			return err
		}
		if real, err := filepath.EvalSymlinks(folder); err != nil {
			return fmt.Errorf("can't open the folder %q", Short(folder))
		} else if real != folder {
			return fmt.Errorf("%q leads somewhere else", Short(folder))
		}
		if info, err := os.Stat(folder); err != nil || !info.IsDir() {
			return fmt.Errorf("%q isn't a folder", Short(folder))
		}
	}
	for _, path := range job.Closed {
		if err := Plain(path); err != nil {
			return err
		}
	}
	if Inside(job.Temp, job.Copy) || Inside(job.Copy, job.Temp) || Inside(job.Folder, job.Copy) || Inside(job.Folder, job.Temp) ||
		Inside(job.Copy, job.Folder) || Inside(job.Temp, job.Folder) {
		return errors.New("copy, temporary folder and our own folder must be apart")
	}
	if Inside(home, job.Copy) || Inside(home, job.Temp) {
		return errors.New("an agent can't work in the whole home folder")
	}
	if err := job.checkSkills(home, closed); err != nil {
		return err
	}
	for _, folder := range job.Read {
		// Nobody knows if capitals count in the rules of a coding tool.
		if real := Spelled(folder); real != folder && strings.EqualFold(real, folder) {
			return fmt.Errorf("write %q as %q", Short(folder), Short(real))
		}
		if Inside(home, folder) {
			return errors.New("the rules can't open the whole home folder")
		}
		if Inside(job.Copy, folder) || Inside(job.Temp, folder) {
			// We couldn't refuse writing there without closing the copy.
			return fmt.Errorf("the rules can't open %q, because the copy is in it", Short(folder))
		}
		for _, shut := range closed {
			if Inside(folder, shut) {
				return fmt.Errorf("the rules can't open %q", Short(folder))
			}
		}
	}
	for _, command := range job.Commands {
		if command == "" || strings.HasPrefix(strings.TrimSpace(command), "*") || strings.ContainsFunc(command, unicode.IsControl) {
			return fmt.Errorf("the rules can't allow the command %q", Short(command))
		}
	}
	for _, website := range job.Websites {
		if website == "" || strings.Trim(website, "*.") == "" || strings.ContainsAny(website, "/ ") {
			return fmt.Errorf("%q isn't the name of a website", Short(website))
		}
	}
	return nil
}

// checkSkills allows exactly one folder in the closed one with all copies: the one that the runner made for
// this job, beside its copy. Unlike for the folders in Read, it's no mistake that a closed folder is around it.
func (job Job) checkSkills(home string, closed []string) error {
	if job.Skills == "" {
		return nil
	}
	if filepath.Dir(job.Skills) != filepath.Dir(job.Copy) {
		return errors.New("the skills must lie beside the copy")
	}
	for _, other := range []string{job.Copy, job.Temp, job.Folder, home} {
		if Inside(other, job.Skills) || other != home && Inside(job.Skills, other) {
			return errors.New("the skills must be apart from every other folder")
		}
	}
	for _, shut := range closed {
		if Inside(job.Skills, shut) && !Inside(job.Copy, shut) {
			return errors.New("the skills are in a folder that must stay closed")
		}
	}
	return nil
}

// Plain refuses paths that a coding tool would read as a pattern, and so as another folder.
func Plain(path string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || path == "/" {
		return fmt.Errorf("%q isn't a full path", Short(path))
	}
	if within(path, second) {
		return fmt.Errorf("write %q without %s", Short(path), second)
	}
	if strings.ContainsAny(path, `*?[]{}()!\`) || strings.ContainsFunc(path, unicode.IsControl) {
		return fmt.Errorf(`the path %q has a character that agents can't work with, one of * ? [ ] { } ( ) ! \`, Short(path))
	}
	return nil
}
