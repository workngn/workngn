//go:build darwin || linux

package process

import (
	"errors"
	"maps"
	"os"
	"slices"
	"strings"
	"syscall"
	"time"
)

// How long ending a family by force may take, before we say what is left.
const forceTime = 5 * time.Second

// How long the last look may be ago, so that a group or session without anyone we know still counts.
const recent = 5 * time.Second

// family is the program of a run and everything that it started, as far as we have seen.
type family struct {
	run     string
	helper  Process          // it never belongs to the family, but its session does
	members map[int]Process  // by number, alive at the last look
	births  map[uint64]bool  // of everyone who ever belonged to it, and of the helper. False if loose
	checked map[Process]bool // strangers whose label we have looked at, so we don't do it every time

	since   uint64       // the helper's Birth. Nobody older can belong to the run
	lived   map[int]bool // every group that a member was ever in, also from the record. It only names
	last    time.Time    // of our own last look, and what we could prove then:
	groups  map[int]bool // the groups of our members
	session bool         // that the helper's session was still ours
}

func newFamily(run string, helper Process, members ...Process) *family {
	f := &family{run: run, helper: helper, members: map[int]Process{}, births: map[uint64]bool{helper.Birth: true}, since: helper.Birth, lived: map[int]bool{}}
	for _, p := range members {
		f.add(p)
	}
	return f
}

func (f *family) add(p Process) {
	f.members[p.PID] = p
	f.births[p.Birth] = true
	f.lived[p.Group] = true
}

func (f *family) list() []Process {
	return slices.SortedFunc(maps.Values(f.members), func(a, b Process) int { return a.PID - b.PID })
}

func byNumber(all []Process) map[int]Process {
	now := make(map[int]Process, len(all))
	for _, p := range all {
		now[p.PID] = p
	}
	return now
}

// look brings the family up to date with everything that runs now, and says if there is anyone new.
// A program belongs to it if its parent does or did, if it's in the helper's session, or in the group of
// a member. Session, group and the number of the first parent stay when the parent is gone.
//
// The number of a group or session can be given out again once nobody is left in it. So it only counts
// while someone we know lives in it, or did a moment ago when we looked ourselves. A record proves
// nothing about that, because it can be old.
func (f *family) look(all []Process) (grown bool) {
	now := byNumber(all)
	groups, session := map[int]bool{}, false
	if time.Since(f.last) < recent {
		maps.Copy(groups, f.groups)
		session = f.session
	}
	f.groups, f.session = map[int]bool{}, f.helperIn(now)
	session = session || f.session
	members := map[int]Process{}
	add := func(p Process, loose bool) {
		p.loose = loose
		members[p.PID] = p
		groups[p.Group], f.groups[p.Group], f.lived[p.Group] = true, true, true
		if f.helper.PID > 1 && p.Session == f.helper.PID {
			session, f.session = true, true
		}
		f.births[p.Birth] = f.births[p.Birth] || !loose
	}
	for _, old := range f.members {
		if p, ok := now[old.PID]; ok && p.same(old) {
			add(p, old.loose)
		}
	}
	// First everyone with a proof of their own, and only then those who are just in a group or session.
	for loose := false; ; {
		more := false
		for _, p := range all {
			if _, ok := members[p.PID]; ok || p.PID <= 1 || p.PID == f.helper.PID || p.PID == os.Getpid() || f.older(p) {
				continue
			}
			parent, child := members[p.Parent]
			firm := child && !parent.loose || adopts && p.Parent == f.helper.PID && f.helperIn(now)
			if p.Mother > 1 { // 1 is the system's first program, which starts nearly everyone
				proved, known := f.births[p.Mother]
				firm, child = firm || proved, child || known
			}
			if firm || loose && (child || session && f.inSession(p, now) || f.inGroup(p, groups, members, now)) {
				add(p, !firm)
				more = true
			}
		}
		if !more && loose {
			break
		}
		loose = !more
	}
	for pid, p := range members {
		if old, ok := f.members[pid]; !ok || !old.same(p) {
			grown = true
		}
	}
	f.members, f.last = members, time.Now()
	return grown
}

// lookEverywhere also finds members that have left their parent, their group and their session, by the
// label. If the list of programs can't be read, it changes nothing.
func (f *family) lookEverywhere() (grown bool, err error) {
	all, err := table()
	if err != nil {
		return false, err
	}
	var unknown []Process
	checked := make(map[Process]bool, len(all))
	for _, p := range all {
		id := Process{PID: p.PID, Started: p.Started}
		if checked[id] = true; !f.checked[id] {
			unknown = append(unknown, p)
		}
	}
	found, err := f.search(unknown)
	if err != nil {
		return false, err
	}
	f.checked = checked
	return f.look(all) || found, nil
}

// search adds everyone in the list who has our label, and says if there was anyone new.
func (f *family) search(all []Process) (found bool, err error) {
	ours, err := withLabel(all, f.run)
	for _, p := range ours {
		if p.PID != f.helper.PID && p.PID != os.Getpid() && !f.members[p.PID].same(p) {
			f.add(p)
			found = true
		}
	}
	return found, err
}

// older says that p started before the helper, so it can't belong to the run. 0 means that we don't know.
func (f *family) older(p Process) bool { return p.Birth != 0 && p.Birth < f.since }

// helperIn says if the helper still runs, and not a stranger with its number.
func (f *family) helperIn(now map[int]Process) bool {
	p, ok := now[f.helper.PID]
	return ok && f.helper.PID > 1 && p.same(f.helper)
}

// inSession says if p is in the helper's session. The number of a session is the number of its first
// program. If a stranger has that number now, it was given out again. The runner's own session is
// never the helper's.
func (f *family) inSession(p Process, now map[int]Process) bool {
	if f.helper.PID <= 1 || p.Session != f.helper.PID || p.Session == ownSession() && f.helper.PID != os.Getpid() {
		return false
	}
	_, taken := now[f.helper.PID]
	return !taken || f.helperIn(now)
}

// inGroup says if p is in one of these groups. A group's number is the number of its first program. If
// a stranger has that number now, then our group is gone, and the number was given out again. Our own
// group is never one of the run's.
func (f *family) inGroup(p Process, groups map[int]bool, members, now map[int]Process) bool {
	if p.Group <= 1 || p.Group == f.helper.PID || !groups[p.Group] || p.Group == syscall.Getpgrp() {
		return false
	}
	_, taken := now[p.Group]
	_, ours := members[p.Group]
	return !taken || ours
}

func ownSession() int {
	session, _, failed := syscall.Syscall(syscall.SYS_GETSID, 0, 0, 0)
	if failed != 0 {
		return 0
	}
	return int(session)
}

// mayEnd is a second lock before every signal, in case look is wrong. Never ourselves, nobody who
// started us, nobody who is older than the run, and in our own group or session only someone with a
// proof of their own.
func (f *family) mayEnd(p Process, now map[int]Process) bool {
	if p.PID <= 1 || p.PID == os.Getpid() || f.older(p) {
		return false
	}
	for up, steps := os.Getppid(), 0; up > 1 && steps <= len(now); up, steps = now[up].Parent, steps+1 {
		if up == p.PID {
			return false
		}
	}
	if p.loose && f.helper.PID != os.Getpid() {
		return p.Group != syscall.Getpgrp() && p.Session != ownSession()
	}
	return true
}

func (f *family) signal(p Process, now map[int]Process, signal syscall.Signal) {
	if f.mayEnd(p, now) {
		kill(p.PID, signal)
	}
}

// end ends everyone by force, and returns who is left. It first makes them all stand still, because
// otherwise someone could start a new program while we end the old ones.
func (f *family) end() []Process {
	searched := false
	still := map[int]Process{}
	for deadline := time.Now().Add(forceTime); ; time.Sleep(10 * time.Millisecond) {
		all, err := table()
		over := time.Now().After(deadline)
		if err != nil {
			// Not knowing is never the same as nothing being left.
			if over {
				return append(f.list(), Process{Name: unknown})
			}
			continue
		}
		var failed error
		if !searched {
			_, failed = f.search(all)
			searched = failed == nil
		}
		f.look(all)
		more := false
		if len(f.members) == 0 {
			// We search once more, because someone could have left while we ended the others.
			more, failed = f.search(all)
		}
		if over && failed != nil {
			return append(f.list(), Process{Name: unknown})
		}
		if over || failed == nil && !more && len(f.members) == 0 {
			return f.list()
		}
		// Also if the search failed: whoever we know must not work on.
		now, grown := byNumber(all), false
		for pid, p := range f.members {
			if !still[pid].same(p) {
				f.signal(p, now, syscall.SIGSTOP)
				still[pid], grown = p, true
			}
		}
		if grown {
			continue
		}
		for _, p := range f.members {
			f.signal(p, now, syscall.SIGKILL)
		}
	}
}

// How long someone else may have the folders open, such as the system's search, before we name them.
const passingBy = 2 * time.Second

// endAll ends the family, and then also names younger programs that may belong to it: those that have
// the run's folders open, and those in an old group or session of the run.
func (f *family) endAll(folders []string, since uint64) (left []Process) {
	left = f.end()
	known := func(p Process) bool { return slices.ContainsFunc(left, p.same) }
	for deadline := time.Now().Add(passingBy); ; time.Sleep(100 * time.Millisecond) {
		all, err := table()
		now := byNumber(all)
		var others []Process
		for _, p := range all {
			// Someone who is older than the helper can't belong to the run. 0 is another person's.
			if p.Birth == 0 || p.Birth < since || p.PID == os.Getpid() || p.PID == f.helper.PID || known(p) {
				continue
			}
			if len(folders) > 0 {
				p.Holds = holds(p, folders)
			}
			if p.Holds != "" || f.maybe(p, now) {
				others = append(others, p)
			}
		}
		if err == nil && len(others) == 0 {
			return left
		}
		if time.Now().After(deadline) {
			if err != nil {
				others = slices.DeleteFunc([]Process{{Name: unknown}}, known) // end may have said so already
			}
			return append(left, others...)
		}
	}
}

// maybe is for someone in the helper's session or in an old group of the run, while nobody we know lives there.
// It can be the run's, or a stranger's who got the number later.
func (f *family) maybe(p Process, now map[int]Process) bool {
	return f.inSession(p, now) || p.Session != ownSession() && f.inGroup(p, f.lived, f.members, now)
}

func inside(path string, folders []string) bool {
	return slices.ContainsFunc(folders, func(folder string) bool { return path == folder || strings.HasPrefix(path, folder+"/") })
}

// Tests replace these.
var (
	kill      = syscall.Kill
	withLabel = labelled
)

const unknown = "unknown, because the list of programs can't be read"

var errNoTable = errors.New("can't read the list of running programs")

// table returns every program that runs now. An error means that we don't know.
var table = func() ([]Process, error) {
	all, _, _, err := read()
	return all, err
}

// find returns the program with this number. If the list can't be read, it tries again for a second.
func find(pid int) (p Process, ok bool, err error) {
	all, err := table()
	for try := 0; err != nil && try < 20; try++ {
		time.Sleep(50 * time.Millisecond)
		all, err = table()
	}
	if err != nil {
		return Process{}, false, err
	}
	if i := slices.IndexFunc(all, func(p Process) bool { return p.PID == pid }); i >= 0 {
		return all[i], true, nil
	}
	return Process{}, false, nil
}

// reap lets go of adopted programs that have ended. The program itself is waited for elsewhere.
func reap(program int) {
	_, ended, _, _ := read()
	for _, p := range ended {
		if p.Parent == os.Getpid() && p.PID != program {
			syscall.Wait4(p.PID, nil, syscall.WNOHANG, nil)
		}
	}
}
