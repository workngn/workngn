// Package files handles what people upload, to send it in a message.
// The access check has already made sure that the person belongs to the workspace.
package files

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/members"
	"workbench/internal/visible"
)

const (
	SizeLimit    = 25 << 20 // bytes in one file
	MessageLimit = 10       // files in one message
	UnsentLimit  = 20       // files that one person uploaded and didn't send yet
	nameLimit    = 255      // characters
)

var (
	ErrNotSetUp     = errors.New("this server has no folder for files")
	ErrTooLarge     = errors.New("a file can have at most 25 MB")
	ErrFull         = errors.New("all files together would pass the server's limit")
	ErrUnsent       = errors.New("this person has too many files that they didn't send yet")
	ErrBadName      = errors.New("a file name can have at most 255 characters")
	ErrIncomplete   = errors.New("the file didn't arrive as announced")
	ErrTooManyNotes = errors.New("a picture holds too many notes to look for its place")
	ErrNotFound     = errors.New("no such file, or this person can't see its message")
	ErrTooMany      = errors.New("a message can have at most 10 files")
	ErrGone         = errors.New("not all of these are unsent files of this person")
)

// Unknown is the type of everything that isn't a known picture or a PDF. It may only be downloaded.
const Unknown = "application/octet-stream"

// These types may open in the browser. None of them can run anything in our site. SVG isn't here,
// because an SVG can contain scripts.
var known = []string{"image/png", "image/jpeg", "image/gif", "image/webp", "application/pdf"}

// File is what we know about a file, without its content.
type File struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"` // in bytes
	Type string `json:"type"` // a known one, or Unknown
	// The size of a picture in pixels, as people see it. Zero for everything else.
	Width  int `json:"width"`
	Height int `json:"height"`
}

// Service does the work. Create it with New.
type Service struct {
	db     *pgxpool.Pool
	folder *Folder
	limit  int64
}

// New makes the service. limit is how many bytes all files on the server can have together. Without
// a folder nobody can upload or open files.
func New(db *pgxpool.Pool, folder *Folder, limit int64) *Service {
	return &Service{db: db, folder: folder, limit: limit}
}

// Ready says whether this server has a folder, so that people can upload files.
func (s *Service) Ready() bool { return s != nil && s.folder != nil }

// Upload saves a file that was not sent yet. size is what the browser announced, and content must
// have exactly that many bytes.
func (s *Service) Upload(ctx context.Context, workspaceID, userID, name string, size int64, content io.Reader) (File, error) {
	if s.folder == nil {
		return File{}, ErrNotSetUp
	}
	name, err := cleanName(name)
	switch {
	case err != nil:
		return File{}, err
	case size < 0:
		return File{}, ErrIncomplete
	case size > SizeLimit:
		return File{}, ErrTooLarge
	}
	file := File{Name: name, Size: size}
	if file.ID, err = s.reserve(ctx, workspaceID, userID, file); err != nil {
		return File{}, fmt.Errorf("upload file: %w", err)
	}
	if err = s.receive(&file, content); err == nil {
		err = s.finish(ctx, workspaceID, userID, file)
	}
	if err != nil {
		// The browser may be gone, and its request with it.
		after, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		return File{}, fmt.Errorf("upload file: %w", errors.Join(err, s.forget(after, file.ID)))
	}
	return file, nil
}

// reserve writes the line, so the file counts for the limit before it arrives. Otherwise many
// uploads at once could pass the limit together.
func (s *Service) reserve(ctx context.Context, workspaceID, userID string, file File) (id string, err error) {
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := members.Lock(ctx, tx, workspaceID, userID); err != nil {
			return err
		}
		// The limit is for the whole server, so one upload after the other looks at it. Nothing else
		// may be locked after this.
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext('files_limit'))"); err != nil {
			return err
		}
		if err := makeRoom(ctx, tx, userID); err != nil {
			return err
		}
		var used int64
		if err := tx.QueryRow(ctx, "SELECT coalesce(sum(size), 0)::bigint FROM files").Scan(&used); err != nil {
			return err
		}
		if used+file.Size > s.limit {
			return ErrFull
		}
		return tx.QueryRow(ctx, "INSERT INTO files (workspace_id, uploader_id, name, size) VALUES ($1, $2, $3, $4) RETURNING id::text",
			workspaceID, userID, file.Name, file.Size).Scan(&id)
	})
	return id, err
}

// makeRoom refuses an upload if the person has too many that they didn't send. Otherwise one person
// could fill the server, and nobody would see why. Files that wait for more than an hour give way,
// because they are probably from a page that was closed. The clean-up deletes their contents.
func makeRoom(ctx context.Context, tx pgx.Tx, userID string) error {
	const count = "SELECT count(*) FROM files WHERE uploader_id = $1 AND message_id IS NULL AND removed_at IS NULL"
	var unsent int
	if err := tx.QueryRow(ctx, count, userID).Scan(&unsent); err != nil || unsent < UnsentLimit {
		return err
	}
	// It skips files that the person is sending just now in another workspace.
	gone, err := tx.Exec(ctx, `
		UPDATE files SET removed_at = now() WHERE id IN (
			SELECT id FROM files
			WHERE uploader_id = $1 AND message_id IS NULL AND removed_at IS NULL AND created_at < now() - interval '1 hour'
			FOR UPDATE SKIP LOCKED)`, userID)
	if err == nil && gone.RowsAffected() == 0 {
		return ErrUnsent
	}
	return err
}

// receive stores the content, and fills in what it shows: the type, and the size of a picture.
func (s *Service) receive(file *File, content io.Reader) error {
	reader := bufio.NewReader(io.LimitReader(content, file.Size+1)) // one more, to notice too many
	start, err := reader.Peek(512)                                  // as much as DetectContentType looks at
	if err != nil && !errors.Is(err, io.EOF) {
		return errors.Join(ErrIncomplete, err)
	}
	kind := http.DetectContentType(start) // now, because the next read may change what start holds
	hasPlace := mayHavePlace(kind, start)
	from := &source{reader: reader}
	size, err := s.folder.Save(file.ID, from)
	switch {
	case from.failed != nil:
		return errors.Join(ErrIncomplete, from.failed)
	case err != nil:
		return err // our own problem, such as a full disk
	case size != file.Size:
		return ErrIncomplete
	}
	if hasPlace {
		if err := s.folder.change(file.ID, forgetPlace); err != nil {
			return fmt.Errorf("remove the place from a picture: %w", err)
		}
	}
	file.Type = Unknown
	if !slices.Contains(known, kind) {
		return nil
	}
	if kind != "application/pdf" {
		saved, err := s.folder.Open(file.ID)
		if err != nil {
			return err
		}
		defer saved.Close()
		if file.Width, file.Height, err = pictureSize(kind, saved); err != nil {
			return nil // broken, or far too large to show. People can still download it
		}
	}
	file.Type = kind
	return nil
}

// source remembers whether reading failed, to tell a broken line from a full disk.
type source struct {
	reader io.Reader
	failed error
}

func (s *source) Read(p []byte) (int, error) {
	n, err := s.reader.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		s.failed = err
	}
	return n, err
}

// finish makes the file ready to send. The person may have been removed since it began.
func (s *Service) finish(ctx context.Context, workspaceID, userID string, file File) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := members.Lock(ctx, tx, workspaceID, userID); err != nil {
			return err
		}
		done, err := tx.Exec(ctx, "UPDATE files SET type = $1, width = NULLIF($2, 0), height = NULLIF($3, 0) WHERE workspace_id = $4 AND id = $5 AND removed_at IS NULL",
			file.Type, file.Width, file.Height, workspaceID, file.ID)
		if err == nil && done.RowsAffected() != 1 {
			return ErrIncomplete // it took so long that the clean-up came first
		}
		return err
	})
}

// Open returns a file and its content, which the caller must close. It checks each time that the
// person can see the file's message now. Only its uploader can open a file that isn't sent yet. For
// everyone else, the answer is the same as for a file that doesn't exist.
func (s *Service) Open(ctx context.Context, workspaceID, userID, fileID string) (File, *os.File, error) {
	if s.folder == nil {
		return File{}, nil, ErrNotSetUp
	}
	var id pgtype.UUID
	if id.Scan(fileID) != nil {
		return File{}, nil, ErrNotFound // it isn't even an ID
	}
	// visible_channels is the rule for who can see what. See the channels package.
	rows, _ := s.db.Query(ctx, `
		SELECT f.id::text, f.name, f.size, f.type, coalesce(f.width, 0), coalesce(f.height, 0)
		FROM files AS f LEFT JOIN messages AS m ON m.workspace_id = f.workspace_id AND m.id = f.message_id
		WHERE f.workspace_id = $1 AND f.id = $3 AND f.removed_at IS NULL AND f.type IS NOT NULL AND CASE
			WHEN f.message_id IS NULL THEN f.uploader_id = $2
			ELSE m.deleted_at IS NULL AND m.channel_id IN (SELECT channel_id FROM visible_channels($1, $2))
		END`, workspaceID, userID, id) // CollectExactlyOneRow reports the error
	file, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[File])
	if errors.Is(err, pgx.ErrNoRows) {
		return File{}, nil, ErrNotFound
	}
	if err != nil {
		return File{}, nil, fmt.Errorf("find file: %w", err)
	}
	content, err := s.folder.Open(file.ID)
	if err != nil {
		return File{}, nil, fmt.Errorf("open file: %w", err)
	}
	return file, content, nil
}

// Content opens a content, which the caller must close. It asks nobody whether they may see it, so the
// caller must have done that.
func (s *Service) Content(fileID string) (*os.File, error) {
	if s.folder == nil {
		return nil, ErrNotSetUp
	}
	return s.folder.Open(fileID)
}

// Lock makes files that this person wants to send wait for nothing else, such as the clean-up. It is
// called before the message takes its number. Attach says whether they can be sent.
func Lock(ctx context.Context, tx pgx.Tx, workspaceID, userID string, fileIDs []string) error {
	if len(fileIDs) == 0 {
		return nil
	}
	if len(fileIDs) > MessageLimit {
		return ErrTooMany
	}
	for _, text := range fileIDs {
		var id pgtype.UUID
		if id.Scan(text) != nil {
			return ErrGone
		}
	}
	_, err := tx.Exec(ctx, "SELECT 1 FROM files WHERE workspace_id = $1 AND uploader_id = $2 AND id = ANY($3::uuid[]) ORDER BY id FOR UPDATE",
		workspaceID, userID, fileIDs)
	return err
}

// Attach puts files into a new message, in this order. All of them must be unsent files of this
// person. Otherwise someone could send a file of someone else's, and read it that way.
func Attach(ctx context.Context, tx pgx.Tx, workspaceID, userID, messageID string, fileIDs []string) error {
	if len(fileIDs) == 0 {
		return nil
	}
	done, err := tx.Exec(ctx, `
		UPDATE files AS f SET message_id = $3, place = wanted.place
		FROM unnest($4::uuid[]) WITH ORDINALITY AS wanted (id, place)
		WHERE f.workspace_id = $1 AND f.uploader_id = $2 AND f.id = wanted.id
			AND f.message_id IS NULL AND f.type IS NOT NULL AND f.removed_at IS NULL`, workspaceID, userID, messageID, fileIDs)
	if err == nil && done.RowsAffected() != int64(len(fileIDs)) {
		return ErrGone
	}
	return err
}

// Remove is a step of deleting a message. From then on nobody can open its files. Sweep deletes
// their contents afterwards, because a deleted content can't come back if the step fails.
func Remove(ctx context.Context, tx pgx.Tx, workspaceID, messageID string) error {
	_, err := tx.Exec(ctx, "UPDATE files SET removed_at = now() WHERE workspace_id = $1 AND message_id = $2 AND removed_at IS NULL", workspaceID, messageID)
	return err
}

// Delete takes back a file that this person uploaded and didn't send yet. It also succeeds if there is
// no such file, so the answer tells nothing.
func (s *Service) Delete(ctx context.Context, workspaceID, userID, fileID string) error {
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := members.Lock(ctx, tx, workspaceID, userID); err != nil {
			return err
		}
		var id pgtype.UUID
		if id.Scan(fileID) != nil {
			return nil // it isn't even an ID
		}
		_, err := tx.Exec(ctx, "UPDATE files SET removed_at = now() WHERE workspace_id = $1 AND uploader_id = $2 AND id = $3 AND message_id IS NULL AND removed_at IS NULL",
			workspaceID, userID, id)
		return err
	})
	if err != nil {
		return fmt.Errorf("delete upload: %w", err)
	}
	return nil
}

// RemoveUnsent is a step of removing someone from a workspace. What they sent stays.
func RemoveUnsent(ctx context.Context, tx pgx.Tx, workspaceID, userID string) error {
	_, err := tx.Exec(ctx, "UPDATE files SET removed_at = now() WHERE workspace_id = $1 AND uploader_id = $2 AND message_id IS NULL AND removed_at IS NULL", workspaceID, userID)
	return err
}

// CleanUp deletes uploads that nobody sent within a day, and whatever Sweep left.
func (s *Service) CleanUp(ctx context.Context) error {
	if s.folder == nil {
		return nil
	}
	// It skips files that someone is sending just now.
	_, err := s.db.Exec(ctx, `
		UPDATE files SET removed_at = now() WHERE (workspace_id, id) IN (
			SELECT workspace_id, id FROM files
			WHERE message_id IS NULL AND removed_at IS NULL AND created_at < now() - interval '1 day'
			FOR UPDATE SKIP LOCKED)`)
	if err != nil {
		return fmt.Errorf("find old uploads: %w", err)
	}
	return s.Sweep(ctx)
}

// Sweep deletes removed files for good: first the content, then the line.
func (s *Service) Sweep(ctx context.Context) error {
	if s.folder == nil {
		return nil
	}
	rows, _ := s.db.Query(ctx, "SELECT id::text FROM files WHERE removed_at IS NOT NULL") // CollectRows reports the error
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("find removed files: %w", err)
	}
	var problems []error // one bad file doesn't hold up the others
	for _, id := range ids {
		problems = append(problems, s.forget(ctx, id))
	}
	return errors.Join(problems...)
}

func (s *Service) forget(ctx context.Context, id string) error {
	if err := s.folder.Remove(id); err != nil {
		return fmt.Errorf("delete file: %w", err)
	}
	if _, err := s.db.Exec(ctx, "DELETE FROM files WHERE id = $1", id); err != nil {
		return fmt.Errorf("delete file: %w", err)
	}
	return nil
}

// cleanName keeps only the last part of a path, and only characters that people can see. The name is
// for people: the content is stored under the ID.
func cleanName(name string) (string, error) {
	name = visible.FileName(name[strings.LastIndexAny(name, `/\`)+1:])
	if utf8.RuneCountInString(name) > nameLimit {
		return "", ErrBadName
	}
	if strings.Trim(name, ". ") == "" {
		return "file", nil
	}
	return name, nil
}
