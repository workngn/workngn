// Package local looks after a Workngn on somebody's own computer: its folder, its port, its key and its own
// Postgres. One start works in the folder at a time, and every start repairs what an earlier one left behind.
//
// The folder holds people's messages. Nothing in here deletes a finished database.
package local

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"workbench/internal/secrets"
)

const (
	firstPort, lastPort = 8470, 8489 // the first start takes a free one of these, and keeps it for ever
	firstSpace          = 300 << 20  // bytes that the first start needs, with room for some work
	littleSpace         = 20 << 20   // with less, a full disk is the likely reason why Postgres ended
)

var errMemory = errors.New("this computer has no shared memory left for another database. Databases that crashed can have used it up. Restart the computer, then start again")

var errFull = errors.New("the disk is full. Make space on it, then start again. Everything that was saved is still there")

// Place is the folder, held by this start until Close.
type Place struct {
	Folder string
	Port   int
	// Listener has the port already, so that no other program takes it during the start. Only this computer reaches it.
	Listener net.Listener
	unlock   func()
}

// Open takes the folder, and makes it if it's missing. Before a new one exists, it asks may, which can refuse
// and which gives back its answer only when the folder says its port: from then on, agents stay away from it.
func Open(folder string, may func() (done func(), err error)) (*Place, error) {
	names, err := os.ReadDir(folder)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("can't open the folder of this Workngn: %w", err)
	}
	isNew := !isThere(filepath.Join(folder, "port"))
	if isNew {
		for _, name := range names { // only a start that was cut off leaves these alone
			if name.Name() != "lock" && !strings.HasPrefix(name.Name(), "port.new") {
				return nil, fmt.Errorf("the folder %s has no file \"port\", but other files. Nothing was changed. Move them away, or restore the whole folder", folder)
			}
		}
		done, err := may()
		switch {
		case err == nil:
			defer done()
		case !comes(filepath.Join(folder, "port")): // otherwise only another first start was in the way
			return nil, err
		}
	}
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return nil, fmt.Errorf("can't make the folder of this Workngn: %w", err)
	}
	if err := os.Chmod(folder, 0o700); err != nil {
		return nil, fmt.Errorf("can't close the folder of this Workngn for others: %w", err)
	}
	if folder, err = filepath.EvalSymlinks(folder); err != nil {
		return nil, err
	}
	p := &Place{Folder: folder}
	if p.unlock, err = Lock(p.path("lock")); errors.Is(err, ErrBusy) {
		if p.readPort() == nil {
			return nil, fmt.Errorf("Workngn already runs on this computer. Open %s", p.Address())
		}
		return nil, errors.New("Workngn already starts on this computer. Wait a moment")
	} else if err != nil {
		return nil, fmt.Errorf("can't write to the folder of this Workngn: %w", err)
	}
	if err := p.takePort(); err != nil {
		p.Close()
		return nil, err
	}
	return p, nil
}

// Close lets another start take the folder.
func (p *Place) Close() {
	if p.Listener != nil {
		p.Listener.Close()
	}
	p.unlock()
}

// Address is where the page is. It never changes, because the rules for agents name the port.
func (p *Place) Address() string {
	return "http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(p.Port))
}

func (p *Place) path(names ...string) string {
	return filepath.Join(append([]string{p.Folder}, names...)...)
}

// Files is the folder for uploads.
func (p *Place) Files() string { return p.path("files") }

func (p *Place) readPort() error {
	text, err := os.ReadFile(p.path("port"))
	if err != nil {
		return err
	}
	port, err := strconv.ParseUint(strings.TrimSpace(string(text)), 10, 16)
	if err != nil || port == 0 {
		return fmt.Errorf("the file %s must hold one number", p.path("port"))
	}
	p.Port = int(port)
	return nil
}

func (p *Place) takePort() error {
	err := p.readPort()
	if err == nil {
		if !p.listen() {
			return fmt.Errorf("another program uses port %d, which this Workngn needs. End that program, then start again", p.Port)
		}
		return nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for p.Port = firstPort; !p.listen(); p.Port++ {
		if p.Port == lastPort {
			return fmt.Errorf("other programs use all ports from %d to %d. End one of them, then start again", firstPort, lastPort)
		}
	}
	return p.write("port", strconv.Itoa(p.Port)+"\n")
}

// listen returns false if another program has the port. It also asks whether somebody answers, because a Mac lets two programs share a port if one of them
// listens on all addresses.
func (p *Place) listen() bool {
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(p.Port))
	if conn, err := net.DialTimeout("tcp", address, time.Second); err == nil {
		conn.Close()
		return false
	}
	listener, err := net.Listen("tcp", address)
	if err == nil {
		p.Listener = listener
	}
	return err == nil
}

// KeyFile returns the file with the key for the secrets in the database. The first start makes it, and only this
// person can read it.
func (p *Place) KeyFile() (string, error) {
	path := p.path("secrets-key")
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("%s must be a file. Nothing was changed", path)
		}
		if info.Mode().Perm()&0o077 != 0 { // a copy from elsewhere can be open for others
			if err := os.Chmod(path, 0o600); err != nil {
				return "", fmt.Errorf("can't close the file with the key for others: %w", err)
			}
		}
		return path, nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("can't look at the file with the key: %w", err)
	}
	return path, p.write("secrets-key", secrets.NewKey().Reveal()+"\n")
}

// write makes a whole file or none, also if the power goes.
func (p *Place) write(name, text string) error {
	half, err := os.CreateTemp(p.Folder, name+".new-") // only this person can read it
	if err != nil {
		return p.reason("save a file", err)
	}
	defer os.Remove(half.Name())
	_, err = half.WriteString(text)
	if err = errors.Join(err, half.Sync(), half.Close()); err == nil {
		err = os.Rename(half.Name(), p.path(name))
	}
	if err != nil {
		return p.reason("save a file", err)
	}
	return syncFolder(p.Folder)
}

// reason says in plain words that the disk is full, if that is why something failed.
func (p *Place) reason(what string, err error) error {
	if isFull(err) || p.space() < littleSpace {
		return errFull
	}
	return fmt.Errorf("can't %s: %w", what, err)
}

// comes waits a moment for a file that another first start is just making.
func comes(path string) bool {
	for range 25 {
		if isThere(path) {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

func syncFolder(path string) error {
	folder, err := os.Open(path)
	if err != nil {
		return err
	}
	defer folder.Close()
	return folder.Sync()
}

func isThere(path string) bool {
	_, err := os.Lstat(path)
	return !errors.Is(err, fs.ErrNotExist)
}
