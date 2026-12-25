package journal

import (
	"bytes"
	"errors"
	"fmt"
	"hash/crc32"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// A run has three files: its events, the number that the server confirmed, and the highest number that
// was handed out. The first one is also the lock.
const (
	logEnd   = ".log"
	sentEnd  = ".sent"
	newEnd   = ".sent.new" // until it's complete
	givenEnd = ".given"
)

// What a line holds.
const (
	eventKind = 'e'
	fullKind  = 'f' // the last one
)

const mostNumbers = mostBytes / int64(len("1 00000000 e {}\n"))

// encode makes a line: the number, a checksum, the kind and the event. The checksum covers all of the
// others, so no damage passes for an event.
func encode(number int64, kind byte, event []byte) []byte {
	return fmt.Appendf(nil, "%d %08x %c %s\n", number, sum(number, kind, event), kind, event)
}

func sum(number int64, kind byte, event []byte) uint32 {
	return crc32.Update(crc32.ChecksumIEEE(fmt.Appendf(nil, "%d %c ", number, kind)), crc32.IEEETable, event)
}

func decode(line []byte) (number int64, kind byte, event []byte, ok bool) {
	parts := bytes.SplitN(bytes.TrimSuffix(line, []byte("\n")), []byte(" "), 4)
	if len(parts) != 4 || len(parts[2]) != 1 {
		return 0, 0, nil, false
	}
	number, err := strconv.ParseInt(string(parts[0]), 10, 64)
	kind, event = parts[2][0], parts[3]
	return number, kind, event, err == nil && bytes.Equal(encode(number, kind, event), line)
}

func numberLine(number int64) string {
	text := strconv.FormatInt(number, 10)
	return fmt.Sprintf("%s %08x\n", text, crc32.ChecksumIEEE([]byte(text)))
}

// readNumber says if there is a good number. If not, it returns 0.
func readNumber(path string) (number int64, ok bool) {
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() || info.Size() > 100 {
		return 0, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	text, _, _ := strings.Cut(string(data), " ")
	number, err = strconv.ParseInt(text, 10, 64)
	if err != nil || number < 0 || number > mostNumbers || numberLine(number) != string(data) {
		return 0, false
	}
	return number, true
}

// writeConfirmed replaces the file in one step, so a crash leaves the old number or the new one.
func writeConfirmed(path string, number int64) error {
	os.Remove(path + newEnd)
	file, err := os.OpenFile(path+newEnd, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = file.WriteString(numberLine(number))
	if err = errors.Join(err, file.Close()); err == nil {
		err = os.Rename(path+newEnd, path+sentEnd)
	}
	if err != nil {
		os.Remove(path + newEnd)
	}
	return err
}

// writeGiven writes over the old number, because that needs no room on a full disk. It returns when the
// new one is safe from a power cut. If it's interrupted, the number may be lost, and Open notices that.
func writeGiven(path string, number int64) error {
	file, err := openFile(path+givenEnd, os.O_WRONLY|os.O_CREATE)
	if err != nil {
		return err
	}
	line := numberLine(number)
	_, err = file.WriteAt([]byte(line), 0)
	if err == nil {
		err = file.Truncate(int64(len(line)))
	}
	if err == nil {
		err = file.Sync()
	}
	return errors.Join(err, file.Close())
}

// take opens a log and locks it. In between, someone may have removed the file. Then the lock is
// worth nothing, and we look again.
func take(path string, create int) (*os.File, error) {
	for range 10 {
		file, err := openFile(path, os.O_RDWR|create)
		if err != nil {
			return nil, err
		}
		if err := lockFile(file); err != nil {
			file.Close()
			return nil, err
		}
		ours, err := file.Stat()
		there, gone := os.Lstat(path)
		if err == nil && gone == nil && os.SameFile(ours, there) {
			if !ours.Mode().IsRegular() {
				release(file)
				return nil, fmt.Errorf("%s isn't a file", path)
			}
			return file, nil
		}
		release(file)
	}
	return nil, ErrBusy
}

func release(file *os.File) {
	unlockFile(file)
	file.Close()
}

func syncFolder(path string) error {
	folder, err := os.Open(path)
	if err != nil {
		return err
	}
	defer folder.Close()
	return folder.Sync()
}

// Remove deletes the log of a run, also the part that the server doesn't have. It returns ErrBusy
// while someone has it open. If there is no log, there is nothing to do.
func Remove(folder, run string) error {
	path, err := pathOf(folder, run)
	if err != nil {
		return err
	}
	_, err = remove(path, func(fs.FileInfo) bool { return true })
	return err
}

// RemoveOlder deletes the logs whose last event was written before a time, and names their runs. Logs
// that someone has open stay, and so does everything else in the folder.
func RemoveOlder(folder string, before time.Time) (removed []string, err error) {
	files, err := os.ReadDir(folder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var failed []error
	if err != nil {
		failed = append(failed, err)
	}
	for _, file := range files {
		run, isLog := strings.CutSuffix(file.Name(), logEnd)
		if !isLog || !file.Type().IsRegular() {
			continue
		}
		path, err := pathOf(folder, run)
		if err != nil {
			continue // not one of ours
		}
		done, err := remove(path, func(info fs.FileInfo) bool { return info.ModTime().Before(before) })
		if done {
			removed = append(removed, run)
		} else if err != nil && !errors.Is(err, ErrBusy) {
			failed = append(failed, err)
		}
	}
	return removed, errors.Join(failed...)
}

// remove deletes the files of a run if it should. The log goes last: without it, the old numbers would
// count for a new log.
func remove(path string, should func(fs.FileInfo) bool) (done bool, err error) {
	file, err := take(path+logEnd, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer release(file)
	if info, err := file.Stat(); err != nil || !should(info) {
		return false, err
	}
	for _, end := range []string{newEnd, sentEnd, givenEnd, logEnd} {
		if err := os.Remove(path + end); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return false, err
		}
	}
	return true, syncFolder(filepath.Dir(path))
}
