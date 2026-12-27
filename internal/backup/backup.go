// Package backup copies everything that a server keeps into one stream, and brings it back. That is
// the database and the folder for files together, as they were at one moment.
//
// The stream is a tar file: first a header, then the uploaded files, then the database in pieces, and
// a checksum of all of it at the end. SECRETS_KEY isn't in it, so whoever finds a backup can't open
// the keys of AI services.
package backup

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/database"
	"workbench/internal/files"
)

const (
	firstName    = "workngn-backup.json"
	filePrefix   = "files/"
	databaseName = "database/"
	lastName     = "complete.json"

	format = 1 // of the stream. A program refuses one that it doesn't know
)

var pieceSize = 4 << 20 // bytes of the database in one entry. A test makes it smaller

var (
	ErrNoFolder     = errors.New("there are uploaded files, but FILES_FOLDER is not set")
	ErrDatabaseUsed = errors.New("the database isn't empty, and restoring never overwrites anything. Use a new, empty one that wasn't prepared with migrate or serve")
	ErrFolderUsed   = errors.New("the folder for files isn't empty, and restoring never overwrites anything. Use a new one")
	errNotOne       = errors.New("this isn't a backup that this program made. Choose a complete backup and try again")
	errDamaged      = errors.New("the backup is damaged or cut off. Nothing was restored. Try again with a complete backup")
)

// Report says what a backup holds.
type Report struct {
	Local   bool // saved on one computer
	Files   int
	Missing int // files that people sent, but that weren't in the folder any more
	Deleted int // files that people deleted while the backup was made, before it came to them
}

type header struct {
	Local    bool      `json:"local,omitempty"`
	Format   int       `json:"format"`
	Database int64     `json:"database"` // the number of its last change
	Made     time.Time `json:"made"`
	Files    int       `json:"files"` // how many it can have
}

type trailer struct {
	SHA256  string `json:"sha256"` // of every entry before this one
	Missing int    `json:"missing"`
	Deleted int    `json:"deleted,omitempty"`
}

// Write makes a backup of a server, which may go on running. If it fails, out is incomplete, and
// Restore refuses it.
func Write(ctx context.Context, address string, folder *files.Folder, out io.Writer) (Report, error) {
	return write(ctx, address, folder, out, false)
}

// WriteLocal marks an app backup so a team restore can stop runs left on the first computer.
func WriteLocal(ctx context.Context, address string, folder *files.Folder, out io.Writer) (Report, error) {
	return write(ctx, address, folder, out, true)
}

func write(ctx context.Context, address string, folder *files.Folder, out io.Writer, local bool) (Report, error) {
	pool, err := database.Open(ctx, address)
	if err != nil {
		return Report{}, err
	}
	defer pool.Close()
	// Every part shows the database as it is now, however long this takes.
	moment, err := pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return Report{}, fmt.Errorf("read database: %w", err)
	}
	defer moment.Rollback(context.WithoutCancel(ctx))
	var snapshot string
	if err := moment.QueryRow(ctx, "SELECT pg_export_snapshot()").Scan(&snapshot); err != nil {
		return Report{}, fmt.Errorf("read database: %w", err)
	}
	version, err := database.Version(ctx, moment)
	if err != nil {
		return Report{}, err
	}
	rows, _ := moment.Query(ctx, "SELECT id::text FROM files WHERE type IS NOT NULL AND removed_at IS NULL ORDER BY id") // CollectRows reports the error
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return Report{}, fmt.Errorf("find files: %w", err)
	}
	if len(ids) > 0 && folder == nil {
		return Report{}, ErrNoFolder
	}

	to := &writer{tar: tar.NewWriter(out), sum: sha256.New(), made: time.Now().UTC().Truncate(time.Second)}
	if err := to.addJSON(firstName, header{Local: local, Format: format, Database: version, Made: to.made, Files: len(ids)}); err != nil {
		return Report{}, err
	}
	report := Report{Local: local}
	var gone []string
	for _, id := range ids {
		found, err := addFile(ctx, pool, folder, to, id)
		if err != nil {
			return Report{}, err
		}
		if found {
			report.Files++
		} else {
			gone = append(gone, id)
		}
	}
	if err := dump(ctx, address, snapshot, to); err != nil {
		return Report{}, err
	}
	if len(gone) > 0 {
		// The snapshot isn't needed any more, and it can't see what was deleted since.
		if err := moment.Rollback(ctx); err != nil {
			return Report{}, fmt.Errorf("read database: %w", err)
		}
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM files WHERE id = ANY($1::uuid[]) AND removed_at IS NULL", gone).Scan(&report.Missing); err != nil {
			return Report{}, fmt.Errorf("look for missing files: %w", err)
		}
		report.Deleted = len(gone) - report.Missing
	}
	if err := to.addJSON(lastName, trailer{hex.EncodeToString(to.sum.Sum(nil)), report.Missing, report.Deleted}); err != nil {
		return Report{}, err
	}
	if err := to.tar.Close(); err != nil {
		return Report{}, writeError(err)
	}
	return report, nil
}

// addFile copies one file. found is false if its content is missing.
func addFile(ctx context.Context, pool *pgxpool.Pool, folder *files.Folder, to *writer, id string) (found bool, err error) {
	content, err := folder.Open(id)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read file: %w", err)
	}
	defer content.Close()
	info, err := content.Stat()
	if err != nil {
		return false, fmt.Errorf("read file: %w", err)
	}
	return true, to.add(filePrefix+id, info.Size(), content)
}

// dump lets Postgres's own program copy the database.
func dump(ctx context.Context, address, snapshot string, to *writer) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	program, problems, err := prepare(ctx, address, "pg_dump", "--format=custom", "--no-owner", "--no-acl", "--snapshot="+snapshot)
	if err != nil {
		return err
	}
	from, err := program.StdoutPipe()
	if err != nil {
		return err
	}
	if err := program.Start(); err != nil {
		return cannotStart(err)
	}
	piece := make([]byte, pieceSize)
	for number := 1; ; number++ {
		size, err := io.ReadFull(from, piece)
		if size > 0 {
			if err := to.add(fmt.Sprintf("%s%06d", databaseName, number), int64(size), bytes.NewReader(piece[:size])); err != nil {
				cancel()
				program.Wait()
				return err
			}
		}
		if err != nil {
			break // the end, or a problem that Wait explains
		}
	}
	if err := program.Wait(); err != nil {
		return fmt.Errorf("copy the database: %w: %s", err, strings.TrimSpace(problems.String()))
	}
	return nil
}

// Check reads a whole backup and says whether Restore would accept it. It needs no database and changes
// nothing, so people can ask before they delete the data that the backup replaces.
func Check(in io.Reader) (Report, error) {
	from, first, err := begin(in, database.Latest())
	if err != nil {
		return Report{}, err
	}
	return check(from, first)
}

// CheckNewerToo says whether a backup is whole, also if only a newer program can restore it.
func CheckNewerToo(in io.Reader) (Report, error) {
	from, first, err := begin(in, database.Latest())
	if err != nil && !errors.Is(err, database.ErrNewer) {
		return Report{}, err
	}
	return check(from, first)
}

// About is what a backup says about itself at its beginning.
type About struct {
	Made     time.Time
	Database int64 // its version
	Files    int   // how many it can have
}

// Look reads only the beginning. The error is database.ErrNewer if only a newer program than one that knows the
// changes of the database up to latest can restore it.
func Look(in io.Reader, latest int64) (About, error) {
	_, first, err := begin(in, latest)
	return About{first.Made, first.Database, first.Files}, err
}

// Missing reads only the end of a backup: how many files that people sent it doesn't have, because their content was
// gone. The last entry is short, so together with the end of the archive it fills four blocks of 512 bytes.
func Missing(in io.ReadSeeker) (int, error) {
	if _, err := in.Seek(-4*512, io.SeekEnd); err != nil {
		return 0, damaged(err)
	}
	from := &reader{tar: tar.NewReader(in), sum: sha256.New()}
	var last trailer
	if name, err := from.next(); err != nil || name != lastName || from.readJSON(&last) != nil {
		return 0, errDamaged
	}
	return last.Missing + last.Deleted, nil
}

func check(from *reader, first header) (Report, error) {
	copied, pieces := 0, 0
	for {
		name, err := from.next()
		if err != nil {
			return Report{}, damaged(err)
		}
		switch {
		case name == lastName:
			if pieces == 0 {
				return Report{}, errDamaged
			}
			return from.finish(first, copied)
		case strings.HasPrefix(name, filePrefix) && pieces == 0 && files.IsID(strings.TrimPrefix(name, filePrefix)):
			copied++
		case strings.HasPrefix(name, databaseName):
			pieces++
		default:
			return Report{}, errDamaged
		}
		if _, err := io.Copy(io.Discard, from); err != nil {
			return Report{}, damaged(err)
		}
	}
}

// begin reads the header, and refuses what this program can't restore. With database.ErrNewer, the rest can be read.
func begin(in io.Reader, latest int64) (*reader, header, error) {
	from := &reader{in: in, tar: tar.NewReader(in), sum: sha256.New()}
	var first header
	if name, err := from.next(); err != nil || name != firstName || from.readJSON(&first) != nil || first.Format < 1 {
		return nil, header{}, errNotOne
	}
	if first.Format > format || first.Database > latest {
		return from, first, database.ErrNewer
	}
	return from, first, nil
}

// Restore brings a backup back into an empty database and an empty folder. If anything is wrong, both
// are empty again afterwards.
func Restore(ctx context.Context, address string, folder *files.Folder, in io.Reader) (Report, error) {
	return restore(ctx, address, folder, in, database.Latest(), false)
}

// RestoreBeside brings a backup of this very server back into an empty database, while its files are still in the
// folder. Those stay as they are, and only what is missing or cut off is added. Check the backup first. It refuses one with changes of the database after latest.
func RestoreBeside(ctx context.Context, address string, folder *files.Folder, in io.Reader, latest int64) (Report, error) {
	return restore(ctx, address, folder, in, latest, true)
}

func restore(ctx context.Context, address string, folder *files.Folder, in io.Reader, latest int64, beside bool) (report Report, err error) {
	from, first, err := begin(in, latest)
	if err != nil {
		return Report{}, err
	}
	if err := checkEmpty(ctx, address); err != nil {
		return Report{}, err
	}
	if first.Files > 0 {
		if folder == nil {
			return Report{}, ErrNoFolder
		}
		if empty, err := folder.IsEmpty(); !beside && (err != nil || !empty) {
			return Report{}, errors.Join(err, ErrFolderUsed)
		}
	}

	var saved []string
	there := 0
	defer func() {
		if err == nil {
			return
		}
		// Also after Ctrl+C. If the database was restored after all, its files must stay.
		after, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if checkEmpty(after, address) != nil {
			err = fmt.Errorf("%w. It isn't clear whether the database was restored, so its files are still in the folder", err)
			return
		}
		for _, id := range saved {
			err = errors.Join(err, folder.Remove(id))
		}
	}()

	into := &restoring{address: address}
	defer into.stop()
	for {
		name, err := from.next()
		if err != nil {
			return Report{}, damaged(err)
		}
		switch {
		case name == lastName:
			if into.program == nil {
				return Report{}, errDamaged
			}
			report, err := from.finish(first, there+len(saved))
			if err != nil {
				return Report{}, err
			}
			return report, into.finish()
		case strings.HasPrefix(name, filePrefix) && into.program == nil && folder != nil:
			id := strings.TrimPrefix(name, filePrefix)
			if !files.IsID(id) {
				return Report{}, errDamaged
			}
			if beside {
				whole, err := folder.Has(id, from.size)
				if err == nil && !whole {
					err = folder.Remove(id)
				} else if err == nil {
					there++
					_, err = io.Copy(io.Discard, from)
				}
				if err != nil {
					return Report{}, damaged(err)
				}
				if whole {
					continue
				}
			}
			_, err := folder.Save(id, from)
			if !errors.Is(err, fs.ErrExist) { // otherwise it belongs to someone who restores here too
				saved = append(saved, id)
			}
			if err != nil {
				return Report{}, damaged(err)
			}
		case strings.HasPrefix(name, databaseName):
			piece, err := io.ReadAll(io.LimitReader(from, 64<<20))
			if err != nil {
				return Report{}, damaged(err)
			}
			if err := into.add(ctx, piece); err != nil {
				return Report{}, err
			}
		default:
			return Report{}, errDamaged
		}
	}
}

// damaged tells a backup that ends too early from a problem of this computer, such as a full disk.
func damaged(err error) error {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, tar.ErrHeader) {
		return errDamaged
	}
	return fmt.Errorf("restore: %w", err)
}

func checkEmpty(ctx context.Context, address string) error {
	pool, err := database.Open(ctx, address)
	if err != nil {
		return err
	}
	defer pool.Close()
	var used bool
	err = pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM pg_class AS c JOIN pg_namespace AS n ON n.oid = c.relnamespace
			WHERE n.nspname NOT LIKE 'pg\_%' AND n.nspname <> 'information_schema')`).Scan(&used)
	if err != nil {
		return fmt.Errorf("look into the database: %w", err)
	}
	if used {
		return ErrDatabaseUsed
	}
	return nil
}

// restoring passes the pieces on to Postgres's own program. It always holds back the latest one, and
// only finish passes that on, when the checksum is right. Without the last piece, the program can't
// come to its end. It does everything in one step, so until then the database stays empty.
type restoring struct {
	address  string
	program  *exec.Cmd
	problems *bytes.Buffer
	to       io.WriteCloser
	held     []byte
	stopNow  context.CancelFunc
}

func (r *restoring) add(ctx context.Context, piece []byte) (err error) {
	if r.program == nil {
		ctx, r.stopNow = context.WithCancel(ctx)
		if r.program, r.problems, err = prepare(ctx, r.address, "pg_restore", "--single-transaction", "--exit-on-error", "--no-owner", "--no-acl"); err != nil {
			return err
		}
		if r.to, err = r.program.StdinPipe(); err != nil {
			return err
		}
		if err := r.program.Start(); err != nil {
			return cannotStart(err)
		}
	} else if err := r.pass(); err != nil {
		return err
	}
	r.held = piece
	return nil
}

func (r *restoring) pass() error {
	if _, err := r.to.Write(r.held); err != nil {
		return r.wait() // it has ended, and says why
	}
	return nil
}

func (r *restoring) finish() error {
	if err := r.pass(); err != nil {
		return err
	}
	r.to.Close()
	return r.wait()
}

func (r *restoring) wait() error {
	if err := r.program.Wait(); err != nil {
		return fmt.Errorf("restore the database: %w: %s", err, strings.TrimSpace(r.problems.String()))
	}
	return nil
}

// stop ends the program if it still runs. Then the database forgets what it did.
func (r *restoring) stop() {
	if r.program == nil || r.program.Process == nil || r.program.ProcessState != nil {
		return
	}
	r.stopNow()
	r.program.Wait()
}

func prepare(ctx context.Context, address, name string, arguments ...string) (*exec.Cmd, *bytes.Buffer, error) {
	to, password, err := connection(address)
	if err != nil {
		return nil, nil, err
	}
	program := exec.CommandContext(ctx, name, append(arguments, "--no-password", "--dbname="+to)...)
	program.Env = os.Environ()
	if password != "" {
		program.Env = append(program.Env, password)
	}
	problems := &bytes.Buffer{}
	program.Stderr = problems
	return program, problems, nil
}

func cannotStart(err error) error {
	if errors.Is(err, exec.ErrNotFound) {
		return fmt.Errorf("%w. It comes with Postgres, and must be at least as new as the database", err)
	}
	return err
}

// connection splits the address, because everyone on a computer can see how a program was called.
func connection(address string) (withoutPassword, environment string, err error) {
	to, err := url.Parse(address)
	if err != nil || (to.Scheme != "postgres" && to.Scheme != "postgresql") {
		return "", "", errors.New("DATABASE_URL must start with postgres://")
	}
	// Postgres and our server take a + for a plus sign, and only %20 for a space. Go's settings read and write a + as a
	// space, so it's changed before and after.
	to.RawQuery = strings.ReplaceAll(to.RawQuery, "+", "%2B")
	settings := to.Query()
	password, given := to.User.Password()
	if !given {
		password = settings.Get("password")
	}
	settings.Del("password")
	for name := range settings {
		if strings.HasPrefix(name, "pool_") { // only our own server knows these
			settings.Del(name)
		}
	}
	to.RawQuery = strings.ReplaceAll(settings.Encode(), "+", "%20")
	if to.User != nil {
		to.User = url.User(to.User.Username())
	}
	if password != "" {
		environment = "PGPASSWORD=" + password
	}
	return to.String(), environment, nil
}

// writer adds entries, and sums up their names, sizes and contents.
type writer struct {
	tar  *tar.Writer
	sum  hash.Hash
	made time.Time
}

func writeError(err error) error {
	if errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) {
		return fmt.Errorf("there is no space left where it is written. Make room, or choose another place: %w", err)
	}
	return fmt.Errorf("write backup: %w", err)
}

func (w *writer) add(name string, size int64, content io.Reader) error {
	fmt.Fprintf(w.sum, "%s\n%d\n", name, size)
	if err := w.tar.WriteHeader(&tar.Header{Name: name, Size: size, Mode: 0o600, ModTime: w.made}); err != nil {
		return writeError(err)
	}
	if _, err := io.CopyN(io.MultiWriter(w.tar, w.sum), content, size); err != nil {
		return writeError(err)
	}
	return nil
}

func (w *writer) addJSON(name string, value any) error {
	text, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return w.add(name, int64(len(text)), bytes.NewReader(text))
}

// reader is the other side of writer. Read gives the content of the current entry.
type reader struct {
	in   io.Reader
	tar  *tar.Reader
	sum  hash.Hash
	size int64 // of the current entry
}

func (r *reader) next() (name string, err error) {
	entry, err := r.tar.Next()
	if err != nil {
		return "", err
	}
	r.size = entry.Size
	if entry.Name != lastName {
		fmt.Fprintf(r.sum, "%s\n%d\n", entry.Name, entry.Size)
	}
	return entry.Name, nil
}

func (r *reader) Read(p []byte) (int, error) {
	n, err := r.tar.Read(p)
	r.sum.Write(p[:n])
	return n, err
}

func (r *reader) readJSON(value any) error {
	text, err := io.ReadAll(io.LimitReader(r, 1<<20))
	if err != nil {
		return err
	}
	return json.Unmarshal(text, value)
}

// finish reads the last entry and the end of the archive, and says whether everything came. The end is two empty
// blocks. The tar package doesn't mind if they are cut off, but then the backup didn't end well.
func (r *reader) finish(first header, copied int) (Report, error) {
	sum := hex.EncodeToString(r.sum.Sum(nil))
	var last trailer
	if err := r.readJSON(&last); err != nil || last.SHA256 != sum || copied+last.Missing+last.Deleted != first.Files {
		return Report{}, errDamaged
	}
	rest := make([]byte, (512-r.size%512)%512+2*512) // the last entry fills its block first
	if _, err := io.ReadFull(r.in, rest); err != nil {
		return Report{}, damaged(err)
	}
	return Report{Local: first.Local, Files: copied, Missing: last.Missing, Deleted: last.Deleted}, nil
}
