// Package skills keeps the skills of a workspace: texts that tell agents how a team works.
//
// Everyone in the workspace can read, write and edit every skill. That gives an agent nothing yet. Every
// edit makes a new version, and no version ever changes.
//
// Every change locks in this order: member, skill, and the workspace's counter last.
package skills

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/events"
	"workbench/internal/members"
)

var (
	ErrInvalidID           = errors.New("the skill ID is not a UUID")
	ErrIDTaken             = errors.New("another skill has this ID")
	ErrInvalidName         = errors.New("a skill's name has up to 64 small letters, digits and single hyphens")
	ErrNameTaken           = errors.New("the workspace already has a skill with that name")
	ErrInvalidDescription  = errors.New("a skill needs one sentence of up to 300 characters")
	ErrInvalidInstructions = errors.New("a skill needs instructions of up to 200 KB")
	ErrInvalidSource       = errors.New("the source is one line of up to 300 characters")
	ErrTooManyFiles        = errors.New("a skill has up to 50 files")
	ErrTooLarge            = errors.New("a version of a skill has up to 1 MB")
	ErrInvalidPath         = errors.New("this name of a file doesn't work on every computer")
	ErrInvalidFile         = errors.New("a file of a skill is text of up to 200 KB")
	ErrPathTaken           = errors.New("another file of the skill has the same name")
	ErrNotFound            = errors.New("no such skill in this workspace")
	ErrNoVersion           = errors.New("the skill has no such version")
	ErrChangedMeanwhile    = errors.New("the skill has a newer version")
	ErrArchived            = errors.New("this skill is archived")
)

// FileError says which file of a skill is wrong. It is one of the errors above too.
type FileError struct {
	Path string
	Err  error
}

func (e FileError) Error() string { return fmt.Sprintf("%q: %v", e.Path, e.Err) }
func (e FileError) Unwrap() error { return e.Err }

// Service does the work. Create it with New.
type Service struct {
	db     *pgxpool.Pool
	log    *events.Log
	github *gitHub
}

func New(db *pgxpool.Pool, log *events.Log) *Service {
	return &Service{db: db, log: log, github: newGitHub()}
}

// Skill is a skill as it is now, without its texts.
type Skill struct {
	ID, Name    string
	Archived    bool
	Description string // of the newest version, like the rest
	Version     int
	AuthorID    string
	AuthorName  string
	ChangedAt   time.Time
}

// Version says who made one version and how, without its texts.
type Version struct {
	Number       int
	AuthorID     string
	AuthorName   string
	CreatedAt    time.Time
	Source       string // where it was imported from, if it was. A person's page said so, and nobody checked it
	RestoredFrom int    // 0 if it is new
}

const selectSkills = `
	SELECT s.id::text, s.name, s.archived_at IS NOT NULL, v.description, v.number, u.id::text, u.name, v.created_at
	FROM skills AS s
	JOIN LATERAL (SELECT * FROM skill_versions WHERE skill_id = s.id ORDER BY number DESC LIMIT 1) AS v ON true
	JOIN users AS u ON u.id = v.author_id
	WHERE s.workspace_id = $1`

// List returns every skill of a workspace, also the archived ones, sorted by name.
func (s *Service) List(ctx context.Context, workspaceID string) ([]Skill, error) {
	rows, _ := s.db.Query(ctx, selectSkills+" ORDER BY s.name", workspaceID) // CollectRows reports the error
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Skill])
	if err != nil {
		return nil, fmt.Errorf("list skills: %w", err)
	}
	return list, nil
}

type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func find(ctx context.Context, db querier, workspaceID, skillID string) (Skill, error) {
	var id pgtype.UUID
	if id.Scan(skillID) != nil {
		return Skill{}, ErrNotFound // it isn't even an ID
	}
	rows, _ := db.Query(ctx, selectSkills+" AND s.id = $2", workspaceID, id) // CollectExactlyOneRow reports the error
	skill, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Skill])
	if errors.Is(err, pgx.ErrNoRows) {
		return Skill{}, ErrNotFound
	}
	return skill, err
}

const selectVersions = `
	SELECT v.number, u.id::text, u.name, v.created_at, v.source, coalesce(v.restored_from, 0)
	FROM skill_versions AS v JOIN users AS u ON u.id = v.author_id
	WHERE v.skill_id = $1`

// History returns a skill and all its versions, the newest first.
func (s *Service) History(ctx context.Context, workspaceID, skillID string) (Skill, []Version, error) {
	skill, err := find(ctx, s.db, workspaceID, skillID)
	if err != nil {
		return Skill{}, nil, fmt.Errorf("read a skill: %w", err)
	}
	rows, _ := s.db.Query(ctx, selectVersions+" ORDER BY v.number DESC", skill.ID) // CollectRows reports the error
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Version])
	if err != nil {
		return Skill{}, nil, fmt.Errorf("list the versions of a skill: %w", err)
	}
	return skill, list, nil
}

// Read returns one version with all its texts.
func (s *Service) Read(ctx context.Context, workspaceID, skillID string, number int) (Version, Content, error) {
	skill, err := find(ctx, s.db, workspaceID, skillID)
	if err != nil {
		return Version{}, Content{}, fmt.Errorf("read a skill: %w", err)
	}
	version, content, err := read(ctx, s.db, skill.ID, number)
	if err != nil {
		return Version{}, Content{}, fmt.Errorf("read a version of a skill: %w", err)
	}
	return version, content, nil
}

func read(ctx context.Context, db querier, skillID string, number int) (version Version, content Content, err error) {
	rows, _ := db.Query(ctx, selectVersions+" AND v.number = $2", skillID, number) // CollectExactlyOneRow reports the error
	version, err = pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Version])
	if errors.Is(err, pgx.ErrNoRows) {
		return Version{}, Content{}, ErrNoVersion
	}
	if err != nil {
		return Version{}, Content{}, err
	}
	err = db.QueryRow(ctx, "SELECT description, instructions FROM skill_versions WHERE skill_id = $1 AND number = $2", skillID, number).
		Scan(&content.Description, &content.Instructions)
	if err != nil {
		return Version{}, Content{}, err
	}
	rows, _ = db.Query(ctx, `SELECT path, text FROM skill_files WHERE skill_id = $1 AND number = $2 ORDER BY path COLLATE "C"`, skillID, number)
	content.Files, err = pgx.CollectRows(rows, pgx.RowToStructByPos[File])
	return version, content, err
}

// Details is what a person says about a new skill. The page makes the ID.
type Details struct {
	ID, Name string
	Content  Content
	Source   string // where it was imported from, or nothing
}

// Create adds a skill with its first version. With the ID of a skill that this person has already made,
// because the first answer got lost, it returns that one as it is now.
func (s *Service) Create(ctx context.Context, workspaceID, userID string, details Details) (Skill, error) {
	name, err := cleanName(details.Name)
	if err != nil {
		return Skill{}, err
	}
	content, err := details.Content.clean()
	if err != nil {
		return Skill{}, err
	}
	source, ok := cleanLine(details.Source, sourceLimit)
	if !ok {
		return Skill{}, ErrInvalidSource
	}
	var id pgtype.UUID
	if id.Scan(details.ID) != nil {
		return Skill{}, ErrInvalidID
	}
	created, err := s.save(ctx, workspaceID, userID, func(tx pgx.Tx) (string, bool, error) {
		// A second try of the same person waits in save until the first is done.
		var mine bool
		err := tx.QueryRow(ctx, `
			SELECT v.author_id = $3 AND s.name = $4 FROM skills AS s JOIN skill_versions AS v ON v.skill_id = s.id AND v.number = 1
			WHERE s.workspace_id = $1 AND s.id = $2`, workspaceID, id, userID, name).Scan(&mine)
		if err == nil && !mine {
			return "", false, ErrIDTaken
		} else if err == nil {
			return id.String(), false, nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return "", false, err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO skills (workspace_id, id, name) VALUES ($1, $2, $3)", workspaceID, id, name); err != nil {
			return "", false, taken(err)
		}
		return id.String(), true, add(ctx, tx, workspaceID, id.String(), userID, Version{Number: 1, Source: source}, content)
	})
	if err != nil {
		return Skill{}, fmt.Errorf("create skill: %w", err)
	}
	return created, nil
}

// Edit adds a version. From is the number that the person saw when they began. If there is a newer one,
// the edit is refused, so nobody replaces a text that they haven't seen. An edit that changes nothing
// adds nothing.
func (s *Service) Edit(ctx context.Context, workspaceID, userID, skillID string, from int, content Content, source string) (Skill, error) {
	content, err := content.clean()
	if err != nil {
		return Skill{}, err
	}
	source, ok := cleanLine(source, sourceLimit)
	if !ok {
		return Skill{}, ErrInvalidSource
	}
	return s.change(ctx, workspaceID, userID, skillID, from, func(tx pgx.Tx) (Version, Content, error) {
		return Version{Source: source}, content, nil
	})
}

// Restore adds a version with the content of an earlier one.
func (s *Service) Restore(ctx context.Context, workspaceID, userID, skillID string, from, number int) (Skill, error) {
	return s.change(ctx, workspaceID, userID, skillID, from, func(tx pgx.Tx) (Version, Content, error) {
		old, content, err := read(ctx, tx, skillID, number)
		return Version{Source: old.Source, RestoredFrom: number}, content, err
	})
}

func (s *Service) change(ctx context.Context, workspaceID, userID, skillID string, from int, next func(tx pgx.Tx) (Version, Content, error)) (Skill, error) {
	changed, err := s.save(ctx, workspaceID, userID, func(tx pgx.Tx) (string, bool, error) {
		skill, err := lock(ctx, tx, workspaceID, skillID)
		if err != nil {
			return "", false, err
		}
		if skill.Archived {
			return "", false, ErrArchived
		}
		_, now, err := read(ctx, tx, skill.ID, skill.Version)
		if err != nil {
			return "", false, err
		}
		version, content, err := next(tx)
		if err != nil {
			return "", false, err
		}
		if content.equal(now) { // also a second try, after the first answer got lost
			return skill.ID, false, nil
		}
		if from != skill.Version {
			return "", false, ErrChangedMeanwhile
		}
		version.Number = skill.Version + 1
		return skill.ID, true, add(ctx, tx, workspaceID, skill.ID, userID, version, content)
	})
	if err != nil {
		return Skill{}, fmt.Errorf("change skill: %w", err)
	}
	return changed, nil
}

// lock returns a skill that nobody else can change until the step ends.
func lock(ctx context.Context, tx pgx.Tx, workspaceID, skillID string) (Skill, error) {
	var id pgtype.UUID
	if id.Scan(skillID) != nil {
		return Skill{}, ErrNotFound
	}
	if _, err := tx.Exec(ctx, "SELECT 1 FROM skills WHERE workspace_id = $1 AND id = $2 FOR NO KEY UPDATE", workspaceID, id); err != nil {
		return Skill{}, err
	}
	return find(ctx, tx, workspaceID, id.String())
}

func add(ctx context.Context, tx pgx.Tx, workspaceID, skillID, userID string, version Version, content Content) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO skill_versions (workspace_id, skill_id, number, description, instructions, author_id, source, restored_from, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, NULLIF($8, 0), clock_timestamp())`,
		workspaceID, skillID, version.Number, content.Description, content.Instructions, userID, version.Source, version.RestoredFrom)
	if err != nil {
		return err
	}
	paths, texts := make([]string, len(content.Files)), make([]string, len(content.Files))
	for i, file := range content.Files {
		paths[i], texts[i] = file.Path, file.Text
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO skill_files (workspace_id, skill_id, number, path, text)
		SELECT $1, $2, $3, f.path, f.text FROM unnest($4::text[], $5::text[]) AS f (path, text)`,
		workspaceID, skillID, version.Number, paths, texts)
	return err
}

// Archive puts a skill away. It also succeeds if it already was.
func (s *Service) Archive(ctx context.Context, workspaceID, userID, skillID string) (Skill, error) {
	return s.setArchived(ctx, workspaceID, userID, skillID, "UPDATE skills SET archived_at = clock_timestamp() WHERE id = $1 AND archived_at IS NULL")
}

// Unarchive brings an archived skill back.
func (s *Service) Unarchive(ctx context.Context, workspaceID, userID, skillID string) (Skill, error) {
	return s.setArchived(ctx, workspaceID, userID, skillID, "UPDATE skills SET archived_at = NULL WHERE id = $1 AND archived_at IS NOT NULL")
}

func (s *Service) setArchived(ctx context.Context, workspaceID, userID, skillID, update string) (Skill, error) {
	changed, err := s.save(ctx, workspaceID, userID, func(tx pgx.Tx) (string, bool, error) {
		skill, err := lock(ctx, tx, workspaceID, skillID)
		if err != nil {
			return "", false, err
		}
		result, err := tx.Exec(ctx, update, skill.ID)
		return skill.ID, result.RowsAffected() > 0, err
	})
	if err != nil {
		return Skill{}, fmt.Errorf("archive or restore skill: %w", err)
	}
	return changed, nil
}

// save runs one change of a person who still belongs to the workspace, and returns the skill as it is
// afterwards. The change says which skill it was, and whether anything is different.
func (s *Service) save(ctx context.Context, workspaceID, userID string, change func(tx pgx.Tx) (id string, changed bool, err error)) (Skill, error) {
	var saved Skill
	err := s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		if _, err := members.Lock(ctx, tx, workspaceID, userID); err != nil {
			return err
		}
		id, changed, err := change(tx)
		if err != nil {
			return err
		}
		if saved, err = find(ctx, tx, workspaceID, id); err != nil || !changed {
			return err
		}
		_, err = events.Record(ctx, tx, workspaceID, events.Event{Kind: events.SkillsChanged})
		return err
	})
	return saved, err
}

func taken(err error) error {
	var problem *pgconn.PgError
	if errors.As(err, &problem) {
		switch problem.ConstraintName {
		case "skills_workspace_id_name_key":
			return ErrNameTaken
		case "skills_pkey", "skills_workspace_id_id_key":
			return ErrIDTaken
		}
	}
	return err
}
