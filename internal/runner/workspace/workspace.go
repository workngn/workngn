// Package workspace gives a working agent the tools to look things up in the workspace, to comment on its
// ticket, to create tickets and to suggest changes to others, and also the tools that the workspace's owners
// connected. They are tools of an MCP server, which every coding tool can use.
//
// The coding tool starts our own program as that server, see Pass. That program only passes everything on
// to the runner, through a socket. It knows no key, and nothing in it decides anything. All of it is
// decided here, in the runner, and then again by our server. Each run has its own socket, so an agent
// can't ask in the name of another run.
package workspace

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	"workbench/internal/api"
	"workbench/internal/runner/tool"
)

// Name is how the coding tool calls our server.
const Name = "workngn"

// Command makes our own program the one that passes requests on. The path of the socket follows.
const Command = "workspace-tools"

// What Ask can say besides an answer.
var (
	ErrWrong = errors.New("our server can't do what was asked")
	ErrOver  = errors.New("the run is over")
)

// Ask sends one request to our server. It gives the request its number. If the connection fails, it tries
// again with the same number, so nothing is written twice.
type Ask func(ctx context.Context, request api.NewWorkspaceRequest) (api.WorkspaceAnswer, error)

// Desk takes the requests of one run.
type Desk struct {
	folder string
	listen net.Listener
	ask    Ask        // nil if this agent has no tools for the workspace
	others *Connected // or nil
	clean  func(string) string
	fails  func(error)
	stop   context.CancelFunc
	open   sync.WaitGroup
	shut   chan struct{} // closed when nobody else may come in
	once   sync.Once
}

// Open begins to take requests. ask is nil for an agent that may only use connected tools. clean hides keys that we know, in everything that the agent writes. fails hears it once if the
// agent can't reach the desk. The desk goes on trying.
//
// The socket is in a new folder that only this person can open. It isn't in the run's own folder, because
// the path of a socket can only have about 100 characters. Agents can't open the folder for temporary files.
func Open(ask Ask, others *Connected, clean func(string) string, fails func(error)) (*Desk, error) {
	folder, err := os.MkdirTemp("", "workngn-")
	if err != nil {
		return nil, err
	}
	if folder, err = filepath.EvalSymlinks(folder); err != nil { // whoever closes it needs its real name
		return nil, err
	}
	listen, err := net.Listen("unix", filepath.Join(folder, "s"))
	if err != nil {
		os.RemoveAll(folder)
		return nil, err
	}
	d := &Desk{folder: folder, listen: listen, ask: ask, others: others, clean: clean, fails: fails}
	d.start()
	return d, nil
}

func (d *Desk) start() {
	ctx, stop := context.WithCancel(context.Background())
	d.stop, d.shut = stop, make(chan struct{})
	d.open.Go(func() { d.take(ctx) })
}

// take waits for connections until ctx ends. A failure, such as too many open files on this computer, can pass.
func (d *Desk) take(ctx context.Context) {
	const longest = time.Second
	said, wait := false, 5*time.Millisecond
	for {
		conn, err := d.listen.Accept()
		if ctx.Err() != nil {
			if err == nil {
				conn.Close()
			}
			return
		}
		if err != nil {
			select {
			case <-d.shut:
				return
			default:
			}
			if !said {
				said = true
				d.fails(err)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			wait = min(2*wait, longest)
			continue
		}
		wait = 5 * time.Millisecond
		d.open.Go(func() {
			defer conn.Close()
			defer context.AfterFunc(ctx, func() { conn.Close() })()
			d.serve(ctx, conn)
		})
	}
}

// Server is what the coding tool needs to know. program is our own.
func (d *Desk) Server(program string) *tool.Server {
	socket := d.listen.Addr().String()
	server := &tool.Server{Name: Name, Command: []string{program, Command, socket}, Socket: socket, Shut: d.Shut}
	for _, one := range d.list() {
		server.Tools = append(server.Tools, one["name"].(string))
	}
	return server
}

// Shut lets nobody else in. Whoever is connected stays.
func (d *Desk) Shut() {
	d.once.Do(func() {
		close(d.shut)
		d.listen.Close()
	})
}

// Folder must stay closed for the agent.
func (d *Desk) Folder() string { return d.folder }

// Close ends all requests, and waits for that.
func (d *Desk) Close() {
	d.stop()
	d.Shut()
	d.open.Wait()
	os.RemoveAll(d.folder)
}

// Pass is what our program does after Command: it connects the coding tool with the runner, until one of
// them ends. It returns the code to exit with. The coding tool may hand it a key, and it never looks.
func Pass(path string, in io.Reader, out io.Writer) int {
	conn, err := net.Dial("unix", path)
	if err != nil {
		return 1
	}
	defer conn.Close()
	go func() {
		io.Copy(conn, in)
		conn.(*net.UnixConn).CloseWrite() // the runner still answers what it has, and then closes
	}()
	if _, err := io.Copy(out, conn); err != nil {
		return 1
	}
	return 0
}
