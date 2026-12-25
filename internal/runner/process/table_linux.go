package process

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
)

// Start times count from when the computer started, so they need to say which start that was.
var boot = sync.OnceValue(func() string {
	id, _ := os.ReadFile("/proc/sys/kernel/random/boot_id")
	return strings.TrimSpace(string(id))
})

const limitPrograms = 6 // RLIMIT_NPROC

// read returns every program that runs now, without those that ended but still have a number, and
// how many of all of them are this person's. For that number, Linux counts each thread.
func read() (all, ended []Process, mine int, err error) {
	folders, err := os.ReadDir("/proc")
	if err != nil {
		return nil, nil, 0, err
	}
	user := uint32(os.Getuid())
	found := false
	for _, folder := range folders {
		pid, err := strconv.Atoi(folder.Name())
		if err != nil {
			continue
		}
		text, err := os.ReadFile("/proc/" + folder.Name() + "/stat")
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ESRCH) {
			continue // it ended just now
		}
		if err != nil {
			return nil, nil, 0, err
		}
		// The name is in brackets, and can itself hold brackets and spaces.
		open, shut := bytes.IndexByte(text, '('), bytes.LastIndexByte(text, ')')
		if open < 0 || shut < open {
			return nil, nil, 0, errNoTable
		}
		f := strings.Fields(string(text[shut+1:]))
		if len(f) < 20 {
			return nil, nil, 0, errNoTable
		}
		p := Process{PID: pid, Started: boot() + " " + f[19], Name: string(text[open+1 : shut])}
		p.Birth, _ = strconv.ParseUint(f[19], 10, 64) // several programs can have the same
		p.Parent, _ = strconv.Atoi(f[1])
		p.Group, _ = strconv.Atoi(f[2])
		p.Session, _ = strconv.Atoi(f[3])
		if info, err := os.Stat("/proc/" + folder.Name()); err == nil {
			if owner, ok := info.Sys().(*syscall.Stat_t); ok && owner.Uid == user {
				threads, _ := strconv.Atoi(f[17])
				mine += max(threads, 1)
			}
		}
		if f[0] == "Z" || f[0] == "X" {
			ended = append(ended, p)
		} else {
			found = found || pid == os.Getpid()
			all = append(all, p)
		}
	}
	if !found {
		return nil, nil, 0, errNoTable
	}
	return all, ended, mine, nil
}

// labelled finds the programs of a run by their environment.
func labelled(all []Process, run string) (found []Process, err error) {
	for _, p := range all {
		environment, err := os.ReadFile("/proc/" + strconv.Itoa(p.PID) + "/environ")
		// It has ended, or belongs to someone else.
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ESRCH) || errors.Is(err, fs.ErrPermission) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if slices.Contains(strings.Split(string(environment), "\x00"), Label+"="+run) {
			found = append(found, p)
		}
	}
	return found, nil
}

// holds returns something in the folders that the program has open: its own file, the folder it works
// in, or another file. Programs of other people don't tell.
func holds(p Process, folders []string) string {
	place := "/proc/" + strconv.Itoa(p.PID)
	links := []string{place + "/exe", place + "/cwd"}
	files, _ := os.ReadDir(place + "/fd")
	for _, file := range files {
		links = append(links, place+"/fd/"+file.Name())
	}
	for _, link := range links {
		if path, err := os.Readlink(link); err == nil && inside(path, folders) {
			return path
		}
	}
	return ""
}

// realName is how the system writes the path of a folder.
func realName(folder string) string {
	file, err := os.Open(folder)
	if err != nil {
		return folder
	}
	defer file.Close()
	if path, err := os.Readlink("/proc/self/fd/" + strconv.Itoa(int(file.Fd()))); err == nil {
		return path
	}
	return folder
}

// adopt makes the helper the new parent of every program in the family that loses its own. So
// nobody can leave the family.
func adopt() {
	const setChildSubreaper = 36
	syscall.RawSyscall(syscall.SYS_PRCTL, setChildSubreaper, 1, 0)
}

// adopts says that all children of the helper belong to the run, because it starts nothing but the program.
var adopts = true
