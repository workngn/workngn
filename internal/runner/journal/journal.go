// Package journal is the runner's own log of a run. Each event is first written to a file on this
// computer, and gets its number there. Then it's sent in groups, as often as needed: the same number
// always means the same event, so sending twice changes nothing.
//
// It must never stop a run. If the disk is full, or the log is, Append says so and the run goes on.
//
// Events must be free of secrets before they get here.
package journal

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"
)

var (
	// ErrBusy means that someone else has the log of this run open.
	ErrBusy = errors.New("another program is using the log of this run")
	// ErrFull means that the log has reached its size. Its last event says so to the reader.
	ErrFull = errors.New("the log of this run is full")
	// ErrDiskFull means that the event isn't in the log. The next one that fits comes after a note
	// about what is missing.
	ErrDiskFull = errors.New("the disk is full. Make some room, so that the log can go on")
	// ErrNumber means that the log never had this number.
	ErrNumber = errors.New("the log of this run doesn't have this number")
	ErrClosed = errors.New("the log of this run is already closed")
)

const (
	mostBytes = 10 << 20 // for one run, with all notes
	spare     = 1 << 10  // of these, what is kept for the last notes
	mostEvent = 1 << 20  // for one event. Real ones are much shorter
)

const fullNote = `{"kind":"note","text":"The log is full. The run goes on, but the rest isn't shown."}`

// lostNote stands in for an event that was damaged on the disk, so that no number is left out.
const lostNote = `{"kind":"note","text":"This part of the log was damaged on the computer."}`

// twiceNote comes before events that get new numbers although the server may have them already.
const twiceNote = `{"kind":"note","text":"The computer lost track of what it had sent. Some events may be here twice."}`

func missingNote(count int) string {
	events := "1 event is"
	if count > 1 {
		events = fmt.Sprint(count, " events are")
	}
	return `{"kind":"note","text":"` + events + ` missing here, because the computer couldn't save them."}`
}

// Event is one event with its number, as the server gets it.
type Event struct {
	Number int64           `json:"number"`
	Event  json.RawMessage `json:"event"`
}

// Limits say how large a group may be. Bytes counts only the events themselves.
type Limits struct{ Events, Bytes int }

// State is what there is to know about a log.
type State struct {
	Last      int64 // the last number, or 0
	Confirmed int64 // the server has everything up to this number
	Full      bool
	Missing   int   // how many events aren't in the log since it was opened: refused, or not written
	Problem   error // the last trouble with the disk, until an event is written again
}

// Journal is the open log of one run. It can be used by several goroutines at once.
type Journal struct {
	mu       sync.Mutex
	file     *os.File
	path     string // without its ending
	places   []place
	end      int64 // where the next line starts
	state    State
	pending  int   // missing events that no note tells about yet
	known    int64 // up to this number, someone else may know the event. It's on disk before Next returns
	unsure   bool  // that number was lost, so the server may know more of the old events
	torn     bool  // there may be half a line after the end
	unsynced bool  // a power cut could still take away the last lines
	safe     int64 // everything before this place survives a power cut
	doubtful bool  // a sync failed, so the lines after that may be gone although they can be read
	unsaved  bool  // the confirmed number isn't on disk
	closed   bool
	write    func([]byte, int64) (int, error) // for tests, as the next three
	truncate func(int64) error
	sync     func() error
	readAt   func([]byte, int64) (int, error)
}

// place is where the line of an event is. Its size is 0 if the event is lost.
type place struct{ start, size int64 }

// Names end up as names of files. macOS doesn't tell capital and small letters apart there.
var runName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,63}$`)

func pathOf(folder, run string) (string, error) {
	if !supported {
		return "", errors.New("runs don't work on this system yet")
	}
	if !filepath.IsAbs(folder) {
		return "", errors.New("the folder for logs needs its full path")
	}
	if !runName.MatchString(run) {
		return "", fmt.Errorf("%q isn't the name of a run", run)
	}
	return filepath.Join(folder, run), nil
}

// Open opens the log of a run, or starts one. Only one can have it open. The folder belongs to the
// runner, and no agent may write there.
func Open(folder, run string) (*Journal, error) {
	path, err := pathOf(folder, run)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return nil, err
	}
	file, err := take(path+logEnd, os.O_CREATE)
	if err != nil {
		return nil, err
	}
	j := &Journal{file: file, path: path, write: file.WriteAt, truncate: file.Truncate, sync: file.Sync, readAt: file.ReadAt}
	if err := j.load(); err != nil {
		release(file)
		return nil, fmt.Errorf("can't read the log of run %s: %w", run, err)
	}
	return j, nil
}

func (j *Journal) load() error {
	info, err := j.file.Stat()
	if err != nil {
		return err
	}
	if info.Mode().Perm() != 0o600 {
		if err := j.file.Chmod(0o600); err != nil {
			return err
		}
	}
	if info.Size() > mostBytes {
		return errors.New("the file is larger than a log can be")
	}
	if info.Size() == 0 {
		// Without this, the whole file could be gone after a power cut, and its numbers would start again.
		if err := syncFolder(filepath.Dir(j.path)); err != nil {
			return err
		}
	}
	data := make([]byte, info.Size())
	if _, err := io.ReadFull(j.file, data); err != nil {
		return err
	}
	j.read(data)
	if j.end < info.Size() {
		// The runner ended in the middle of this line, so nobody was told about its number.
		if err := j.truncate(j.end); err != nil {
			return err
		}
	}
	// Without this number, everything is sent once more, which does no harm.
	j.state.Confirmed, _ = readNumber(j.path + sentEnd)
	// Without this one, we can't tell the events that someone got from those that nobody got. Resume
	// then rather stores an event twice than loses it.
	given, ok := readNumber(j.path + givenEnd)
	j.unsure = !ok && j.last() > 0
	if !ok && !j.unsure {
		writeGiven(j.path, 0) // so that it has its place before the disk is full. Next tries again
	}
	j.known = max(given, j.state.Confirmed)
	j.loseUpTo(j.known) // others know these numbers, even if this file doesn't any more
	j.unsynced = true   // we can't know what the last runner did
	return nil
}

// read finds the events in a file. A line that isn't as we wrote it is lost, but it keeps its number:
// the next good line says how many there were. After the last good one, each broken line counts.
func (j *Journal) read(data []byte) {
	broken := int64(0)
	for {
		size := int64(bytes.IndexByte(data[j.end:], '\n') + 1)
		if size == 0 {
			break
		}
		number, kind, _, ok := decode(data[j.end : j.end+size])
		if ok && number > j.last() && number <= mostNumbers {
			j.loseUpTo(number - 1)
			j.places = append(j.places, place{j.end, size})
			j.state.Full = j.state.Full || kind == fullKind
			broken = 0
		} else {
			broken++
		}
		j.end += size
	}
	j.loseUpTo(min(j.last()+broken, mostNumbers))
}

func (j *Journal) last() int64 { return int64(len(j.places)) }

func (j *Journal) loseUpTo(number int64) {
	for j.last() < number {
		j.places = append(j.places, place{})
	}
}

// Append writes an event, which is a JSON object, and returns its number. After an error, the event
// isn't in the log and has no number, but the run can go on and so can the log. A note counts such
// events later.
func (j *Journal) Append(event []byte) (int64, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closed {
		return 0, ErrClosed
	}
	if j.state.Full {
		return 0, ErrFull
	}
	event, err := clean(event)
	if err != nil {
		j.pending++
		j.state.Missing++
		return 0, err
	}
	lines := []line{{eventKind, event}}
	if j.pending > 0 {
		lines = []line{j.missing(), lines[0]}
	}
	full := !j.fits(lines)
	if full {
		lines = lines[:len(lines)-1]
		if !j.fits(lines) {
			lines = nil // the last note says enough
		}
		lines = append(lines, line{fullKind, []byte(fullNote)})
	}
	if err := j.put(lines); err != nil {
		j.pending++
		j.state.Missing++
		return 0, err
	}
	j.pending = 0
	if full {
		j.state.Full = true
		return 0, ErrFull
	}
	return j.last(), nil
}

// line is what one line will hold, without its number.
type line struct {
	kind  byte
	event []byte
}

func (j *Journal) missing() line { return line{eventKind, []byte(missingNote(j.pending))} }

func (j *Journal) fits(lines []line) bool {
	end := j.end
	for i, line := range lines {
		end += int64(len(encode(j.last()+1+int64(i), line.kind, line.event)))
	}
	return end <= mostBytes-spare
}

// put writes all of these lines or none. A note about missing events goes together with the next
// event. Alone, it could still fit on an almost full disk, again and again.
func (j *Journal) put(lines []line) error {
	if err := j.mend(); err != nil {
		return j.trouble(err)
	}
	var data []byte
	var places []place
	for i, line := range lines {
		text := encode(j.last()+1+int64(i), line.kind, line.event)
		places = append(places, place{j.end + int64(len(data)), int64(len(text))})
		data = append(data, text...)
	}
	if _, err := j.write(data, j.end); err != nil {
		j.torn = true
		j.mend() // if this fails too, the next write tries again
		return j.trouble(err)
	}
	j.places = append(j.places, places...)
	j.end += int64(len(data))
	j.unsynced = true
	j.state.Problem = nil
	return nil
}

// mend cuts off half a line.
func (j *Journal) mend() error {
	if !j.torn {
		return nil
	}
	if err := j.truncate(j.end); err != nil {
		return err
	}
	j.torn = false
	return nil
}

// trouble remembers a problem for State.
func (j *Journal) trouble(err error) error {
	if isDiskFull(err) {
		err = fmt.Errorf("%w (%w)", ErrDiskFull, err)
	}
	j.state.Problem = err
	return err
}

// Next returns the events after a number, as many as the limits allow. If there are any, at least one
// comes, because otherwise a long one would block the rest for good.
func (j *Journal) Next(after int64, most Limits) ([]Event, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closed {
		return nil, ErrClosed
	}
	if after < 0 || after > j.last() {
		return nil, fmt.Errorf("%w: %d. The last one is %d", ErrNumber, after, j.last())
	}
	if after == j.last() {
		return nil, nil
	}
	// What the server gets must still be here after a power cut. Otherwise its number would come back
	// with another event.
	if err := j.keep(); err != nil {
		return nil, err
	}
	var events []Event
	size := 0
	for number := after + 1; number <= j.last(); number++ {
		event := j.eventAt(number)
		size += len(event)
		if len(events) > 0 && (len(events) >= most.Events || size > most.Bytes) {
			break
		}
		events = append(events, Event{number, event})
	}
	// After a restart, we must still know which numbers are taken.
	if given := after + int64(len(events)); given > j.known {
		if err := writeGiven(j.path, given); err != nil {
			return nil, j.trouble(err)
		}
		j.known = given
	}
	return events, nil
}

// keep waits until everything is safe from a power cut.
func (j *Journal) keep() error {
	if !j.unsynced {
		return nil
	}
	if j.doubtful {
		// Some systems report such a failure only once, and then forget the lines.
		lines := make([]byte, j.end-j.safe)
		if _, err := j.readAt(lines, j.safe); err != nil {
			return j.trouble(err)
		}
		if _, err := j.write(lines, j.safe); err != nil {
			return j.trouble(err)
		}
	}
	if err := j.sync(); err != nil {
		j.doubtful = true
		return j.trouble(err)
	}
	j.unsynced, j.doubtful, j.safe = false, false, j.end
	return nil
}

// eventAt returns an event, or a note if it can't be read. The others must still go out.
func (j *Journal) eventAt(number int64) []byte {
	if _, event, ok := j.lineAt(number); ok {
		return event
	}
	j.places[number-1] = place{} // from now on, this number means the note
	return []byte(lostNote)
}

func (j *Journal) lineAt(number int64) (kind byte, event []byte, ok bool) {
	at := j.places[number-1]
	if at.size == 0 {
		return 0, nil, false
	}
	text := make([]byte, at.size)
	for try := 1; ; try++ {
		_, err := j.readAt(text, at.start)
		if err == nil {
			break
		}
		if try == 3 {
			j.trouble(err)
			return 0, nil, false
		}
		time.Sleep(20 * time.Millisecond)
	}
	found, kind, event, ok := decode(text)
	return kind, event, ok && found == number
}

// Resume belongs at the start of every connection, before Next. It needs the highest number that the
// server has for this run, with everything before it. The server may know numbers that were lost here.
// Then the log goes on behind them, and events that nobody got yet move there too.
func (j *Journal) Resume(number int64) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closed {
		return ErrClosed
	}
	if number < 0 || number > mostNumbers {
		return fmt.Errorf("%w: %d", ErrNumber, number)
	}
	var err error
	if number > j.known {
		err = j.moveBehind(number)
	}
	if number > j.state.Confirmed {
		j.state.Confirmed, j.unsaved = number, true
	}
	return errors.Join(err, j.saveConfirmed())
}

// moveBehind gives the events after the last known number new numbers.
func (j *Journal) moveBehind(number int64) error {
	var lines []line
	end := j.end
	for at := j.known + 1; at <= j.last(); at++ {
		if j.places[at-1].size > 0 {
			end = min(end, j.places[at-1].start)
		}
		kind, event, ok := j.lineAt(at)
		if !ok {
			kind, event = eventKind, []byte(lostNote)
		}
		lines = append(lines, line{kind, event})
	}
	if len(lines) == 0 {
		j.loseUpTo(number)
		j.known = number
		return nil
	}
	if j.unsure {
		lines = append([]line{{eventKind, []byte(twiceNote)}}, lines...)
	}
	// The old lines have to go first, because their numbers now mean something else.
	if err := j.truncate(end); err != nil {
		return j.trouble(err)
	}
	// A power cut mustn't bring them back.
	if err := j.sync(); err != nil {
		j.trouble(err) // Next tries again before it gives out anything
	}
	j.places, j.end, j.safe = j.places[:j.known], end, min(j.safe, end)
	j.loseUpTo(number)
	j.known = number
	if err := j.put(lines); err != nil {
		j.state.Full = false
		j.pending += len(lines)
		j.state.Missing += len(lines)
		return err
	}
	return nil
}

// Confirmed remembers that the server has everything up to a number. A lower number than before is a
// late answer and changes nothing. If it can't be saved, it still counts until the log is closed, and
// after that, some events are only sent once more.
func (j *Journal) Confirmed(number int64) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closed {
		return ErrClosed
	}
	if number < 0 || number > j.last() {
		return fmt.Errorf("%w: %d. The last one is %d", ErrNumber, number, j.last())
	}
	if number > j.state.Confirmed {
		j.state.Confirmed = number
		j.unsaved = true
	}
	return j.saveConfirmed()
}

func (j *Journal) saveConfirmed() error {
	if !j.unsaved {
		return nil
	}
	if err := writeConfirmed(j.path, j.state.Confirmed); err != nil {
		return j.trouble(err)
	}
	j.unsaved = false
	return nil
}

// State works after closing too.
func (j *Journal) State() State {
	j.mu.Lock()
	defer j.mu.Unlock()
	state := j.state
	state.Last = j.last()
	return state
}

// Close lets others open the log. Whatever it returns, the log is closed then.
func (j *Journal) Close() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closed {
		return nil
	}
	j.closed = true
	var missing error
	if note := []line{j.missing()}; j.pending > 0 && j.fits(note) {
		missing = j.put(note)
	}
	err := errors.Join(missing, j.mend(), j.saveConfirmed(), j.keep())
	release(j.file)
	return err
}
