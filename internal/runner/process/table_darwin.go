package process

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"slices"
	"strconv"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// We ask the system itself, and not ps. When too many programs run, ps can't start, and that is just
// when we need the list most.
const (
	ctlKern      = 1
	kernProc     = 14
	kernProcAll  = 0
	kernProcArgs = 49
)

// Where the system's description of a program has what we need. It is the same on all Macs with 64
// bits. table checks that it finds itself there.
const (
	infoSize    = 648
	atStart     = 0
	atState     = 36
	atPID       = 40
	atName      = 243
	atUser      = 392
	atParent    = 560
	atGroup     = 564
	nameSize    = 17
	stateZombie = 5
)

// More numbers of the system, for questions about one program.
const (
	aboutProgram = 2
	aboutFile    = 3

	listFiles    = 1
	whichFolders = 9
	whichProgram = 11
	whichFamily  = 17
	whichPath    = 2

	folderPath = 152 // where the path is in the answers
	filePath   = 176
	isFile     = 1
)

func ask(call, pid, question, about int, into []byte) (size int, err error) {
	n, _, failed := syscall.Syscall6(syscall.SYS_PROC_INFO, uintptr(call), uintptr(pid), uintptr(question), uintptr(about),
		uintptr(unsafe.Pointer(&into[0])), uintptr(len(into)))
	if failed != 0 {
		return 0, failed
	}
	return int(n), nil
}

// birth returns the numbers of a program and its first parent, or zeros for someone else's program.
func birth(pid int) (itself, mother uint64) {
	var info [56]byte
	if n, err := ask(aboutProgram, pid, whichFamily, 0, info[:]); err != nil || n < len(info) {
		return 0, 0
	}
	return binary.NativeEndian.Uint64(info[16:]), binary.NativeEndian.Uint64(info[24:])
}

// holds returns something in the folders that the program has open: its own file, the folder it works
// in, or another file. Programs of other people don't tell.
func holds(p Process, folders []string) string {
	text := func(raw []byte) string { path, _, _ := bytes.Cut(raw, []byte{0}); return string(path) }
	var raw [4096]byte
	if n, err := ask(aboutProgram, p.PID, whichProgram, 0, raw[:]); err == nil {
		if path := text(raw[:max(n, 1)]); inside(path, folders) {
			return path
		}
	}
	raw = [4096]byte{}
	if n, err := ask(aboutProgram, p.PID, whichFolders, 0, raw[:]); err == nil && n > folderPath {
		if path := text(raw[folderPath:n]); inside(path, folders) {
			return path
		}
	}
	files := make([]byte, 8*1024)
	n, err := ask(aboutProgram, p.PID, listFiles, 0, files)
	for err == nil && n == len(files) && n < 8<<20 {
		files = make([]byte, 4*len(files))
		n, err = ask(aboutProgram, p.PID, listFiles, 0, files)
	}
	if err != nil {
		return ""
	}
	for file := range slices.Chunk(files[:n], 8) {
		if len(file) < 8 || binary.NativeEndian.Uint32(file[4:]) != isFile {
			continue
		}
		raw = [4096]byte{}
		n, err := ask(aboutFile, p.PID, whichPath, int(binary.NativeEndian.Uint32(file)), raw[:])
		if err != nil || n <= filePath {
			continue
		}
		if path := text(raw[filePath:n]); inside(path, folders) {
			return path
		}
	}
	return ""
}

// realName is how the system writes the path of a folder, for example with its own capitals.
func realName(folder string) string {
	const getPath = 50
	file, err := os.Open(folder)
	if err != nil {
		return folder
	}
	defer file.Close()
	var raw [1024]byte
	if _, _, failed := syscall.Syscall(syscall.SYS_FCNTL, file.Fd(), getPath, uintptr(unsafe.Pointer(&raw[0]))); failed != 0 {
		return folder
	}
	path, _, _ := bytes.Cut(raw[:], []byte{0})
	return string(path)
}

// boot is different after each start of the computer.
var boot = sync.OnceValue(func() string {
	id, _ := syscall.Sysctl("kern.bootsessionuuid")
	return id
})

const limitPrograms = 7 // RLIMIT_NPROC

func sysctl(name []int32, into []byte) (size uintptr, err error) {
	size = uintptr(len(into))
	var to unsafe.Pointer
	if len(into) > 0 {
		to = unsafe.Pointer(&into[0])
	}
	_, _, failed := syscall.Syscall6(syscall.SYS___SYSCTL, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)),
		uintptr(to), uintptr(unsafe.Pointer(&size)), 0, 0)
	if failed != 0 {
		return 0, failed
	}
	return size, nil
}

// read returns every program that runs now, without those that ended but still have a number, and
// how many of all of them are this person's.
func read() (all, ended []Process, mine int, err error) {
	name := []int32{ctlKern, kernProc, kernProcAll}
	var raw []byte
	for try := 0; ; try++ {
		size, err := sysctl(name, nil)
		if err != nil {
			return nil, nil, 0, err
		}
		raw = make([]byte, size+100*infoSize) // new ones can start in between
		size, err = sysctl(name, raw)
		if err == nil {
			raw = raw[:size]
			break
		}
		if err != syscall.ENOMEM || try == 10 {
			return nil, nil, 0, err
		}
	}
	if all, ended, mine, err = parse(raw); err != nil {
		return nil, nil, 0, err
	}
	for i := range all {
		all[i].Birth, all[i].Mother = birth(all[i].PID)
	}
	return all, ended, mine, nil
}

func parse(raw []byte) (all, ended []Process, mine int, err error) {
	number := func(info []byte, at int) int { return int(int32(binary.NativeEndian.Uint32(info[at:]))) }
	user := os.Getuid()
	found := false
	for info := range slices.Chunk(raw, infoSize) {
		if len(info) < infoSize {
			break
		}
		if number(info, atUser) == user {
			mine++
		}
		// If one of these places means something else in a new macOS, we could end programs that aren't
		// ours. So we trust the list only if it tells the truth about ourselves.
		if number(info, atPID) == os.Getpid() {
			started := time.Unix(int64(binary.NativeEndian.Uint64(info[atStart:])), 0)
			found = number(info, atParent) == os.Getppid() && number(info, atGroup) == syscall.Getpgrp() && number(info, atUser) == user &&
				info[atState] != stateZombie && started.After(time.Now().AddDate(-5, 0, 0)) && started.Before(time.Now().Add(24*time.Hour))
		}
		p := Process{PID: number(info, atPID), Parent: number(info, atParent), Group: number(info, atGroup)}
		p.Started = strconv.FormatUint(binary.NativeEndian.Uint64(info[atStart:]), 10) + "." + strconv.Itoa(number(info, atStart+8))
		title, _, _ := bytes.Cut(info[atName:atName+nameSize], []byte{0})
		p.Name = string(title)
		if info[atState] == stateZombie {
			ended = append(ended, p)
			continue
		}
		if session, _, failed := syscall.Syscall(syscall.SYS_GETSID, uintptr(p.PID), 0, 0); failed == 0 {
			p.Session = int(session)
		}
		all = append(all, p)
	}
	if !found {
		return nil, nil, 0, errNoTable
	}
	return all, ended, mine, nil
}

// programStart is what the system knows about a program's start. A test replaces it.
var programStart = func(pid int, into []byte) (uintptr, error) {
	return sysctl([]int32{ctlKern, kernProcArgs, int32(pid)}, into)
}

// labelled finds the programs of a run by their environment. macOS doesn't show it for programs that
// are a part of the system, but it does for all others, such as Claude Code.
func labelled(all []Process, run string) (found []Process, err error) {
	raw := make([]byte, 1<<20)
	for _, p := range all {
		size, err := programStart(p.PID, raw)
		// It has ended, or belongs to someone else.
		if errors.Is(err, syscall.ESRCH) || errors.Is(err, syscall.EINVAL) || errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EIO) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if size >= 4 && hasLabel(raw[:size], run) {
			found = append(found, p)
		}
	}
	return found, nil
}

// hasLabel reads what the system knows about a program's start: the number of arguments, the program's
// path, some zeros, the arguments, and the environment. Someone's search for our label is an argument,
// and must not count.
func hasLabel(raw []byte, run string) bool {
	count := int(binary.NativeEndian.Uint32(raw))
	_, rest, _ := bytes.Cut(raw[4:], []byte{0})
	parts := bytes.Split(bytes.TrimLeft(rest, "\x00"), []byte{0})
	return len(parts) > count && slices.ContainsFunc(parts[count:], func(part []byte) bool { return string(part) == Label+"="+run })
}

// On macOS, a program without a parent goes to the system, never to the helper.
func adopt() {}

var adopts = false
