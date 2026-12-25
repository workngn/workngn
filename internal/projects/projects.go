// Package projects handles the projects of a workspace. A project is a set of tickets with a home channel.
// The access check has already made sure that the person belongs to the workspace.
package projects

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/channels"
	"workbench/internal/events"
	"workbench/internal/members"
	"workbench/internal/names"
)

var (
	ErrInvalidID     = errors.New("the project ID is not a UUID")
	ErrIDTaken       = errors.New("another project has this ID")
	ErrInvalidName   = errors.New("a project name must have 1 to 80 characters, and one that can be seen")
	ErrInvalidPrefix = errors.New("a prefix must have 2 to 6 letters from A to Z")
	// ErrChangedMeanwhile protects a name or prefix that the person hasn't seen yet.
	ErrChangedMeanwhile = errors.New("someone else changed the project in the meantime")
	ErrPrefixTaken      = errors.New("another project in the workspace has this prefix")
	ErrPrefixFixed      = errors.New("the prefix can't change once the project has a ticket")
	// ErrNotFound also covers projects whose home channel the person can't see, so nobody can find out which exist.
	ErrNotFound = errors.New("no such project for this person")
)

// Project is a set of tickets. Its home channel never changes, and decides who can see it.
type Project struct {
	ID, Name, Prefix, HomeChannelID string
}

// Changes says what to change. A field that is nil stays as it is.
type Changes struct {
	Name, Prefix         *string
	NameFrom, PrefixFrom *string // what the new ones started from
}

// Service does the work. Create it with New.
type Service struct {
	db  *pgxpool.Pool
	log *events.Log
}

func New(db *pgxpool.Pool, log *events.Log) *Service { return &Service{db: db, log: log} }

// Every query for projects starts with this. visible_channels is the rule for who can see what.
const selectProject = `
	SELECT p.id::text, p.name, p.prefix, p.home_channel_id::text
	FROM projects AS p
	WHERE p.workspace_id = $1 AND p.home_channel_id IN (SELECT channel_id FROM visible_channels($1, $2))`

// List returns every project that the person can see, sorted by name. The ones with an archived home channel too.
func (s *Service) List(ctx context.Context, workspaceID, userID string) ([]Project, error) {
	rows, _ := s.db.Query(ctx, selectProject+" ORDER BY lower(p.name), p.prefix", workspaceID, userID) // CollectRows reports the error
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Project])
	if err != nil {
		return nil, fmt.Errorf("list projects: %w", err)
	}
	return list, nil
}

// Create makes a project in a channel that the person can see. They don't have to be in it.
// With the ID of a project that is already there, because the first answer got lost, it returns that one.
func (s *Service) Create(ctx context.Context, workspaceID, userID, projectID, name, prefix, homeChannelID string) (Project, error) {
	name, err := cleanName(name)
	if err != nil {
		return Project{}, err
	}
	if prefix, err = cleanPrefix(prefix); err != nil {
		return Project{}, err
	}
	var id pgtype.UUID
	if id.Scan(projectID) != nil {
		return Project{}, ErrInvalidID
	}
	created := Project{ID: id.String(), Name: name, Prefix: prefix}
	err = s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		if _, err := members.Lock(ctx, tx, workspaceID, userID); err != nil {
			return err
		}
		home, err := channels.Find(ctx, tx, workspaceID, homeChannelID, userID, channels.KeepOpen)
		if err != nil {
			return err
		}
		created.HomeChannelID = home.ID
		saved, err := look(ctx, tx, workspaceID, userID, id)
		switch {
		case err == nil && saved.HomeChannelID != home.ID:
			return ErrIDTaken
		case err == nil:
			created = saved
			return nil
		case !errors.Is(err, ErrNotFound):
			return err
		}
		if home.Archived {
			return channels.ErrArchived
		}
		_, err = tx.Exec(ctx, "INSERT INTO projects (workspace_id, id, name, prefix, home_channel_id) VALUES ($1, $2, $3, $4, $5)",
			workspaceID, id, name, prefix, home.ID)
		if err != nil {
			return taken(err)
		}
		return record(ctx, tx, workspaceID, created)
	})
	if err != nil {
		return Project{}, fmt.Errorf("create project: %w", err)
	}
	return created, nil
}

// Change gives a project another name or prefix.
func (s *Service) Change(ctx context.Context, workspaceID, projectID, userID string, changes Changes) (Project, error) {
	name, prefix := "", ""
	var err error
	if changes.Name != nil {
		if name, err = cleanName(*changes.Name); err != nil {
			return Project{}, err
		}
	}
	if changes.Prefix != nil {
		if prefix, err = cleanPrefix(*changes.Prefix); err != nil {
			return Project{}, err
		}
	}
	var project Project
	err = s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		if _, err := members.Lock(ctx, tx, workspaceID, userID); err != nil {
			return err
		}
		var hasTickets bool
		if project, hasTickets, err = lock(ctx, tx, workspaceID, projectID, userID, prefix); err != nil {
			return err
		}
		before := project
		if changes.Name != nil {
			project.Name = name
		}
		if changes.Prefix != nil {
			project.Prefix = prefix
		}
		if project == before {
			return nil
		}
		if unseen(changes.NameFrom, before.Name, project.Name) || unseen(changes.PrefixFrom, before.Prefix, project.Prefix) {
			return ErrChangedMeanwhile
		}
		if project.Prefix != before.Prefix && hasTickets {
			return ErrPrefixFixed
		}
		if _, err := tx.Exec(ctx, "UPDATE projects SET name = $1, prefix = $2 WHERE workspace_id = $3 AND id = $4", project.Name, project.Prefix, workspaceID, project.ID); err != nil {
			return taken(err)
		}
		return record(ctx, tx, workspaceID, project)
	})
	if err != nil {
		return Project{}, fmt.Errorf("change project: %w", err)
	}
	return project, nil
}

// unseen says whether a change would replace something else than what the person started from.
func unseen(from *string, now, wanted string) bool {
	return from != nil && *from != now && wanted != now
}

// lock finds a project and locks it, after its home channel and before the workspace's counter.
// Until the change is saved, nobody else can change the project, and its channel can't be archived.
//
// It also locks the project that has the prefix this one wants, if there is one. Two people who
// swap the prefixes of two projects would otherwise wait for each other. The lowest ID comes first.
func lock(ctx context.Context, tx pgx.Tx, workspaceID, projectID, userID, prefix string) (project Project, hasTickets bool, err error) {
	var id pgtype.UUID
	if id.Scan(projectID) != nil {
		return Project{}, false, ErrNotFound // it isn't even an ID
	}
	project, err = look(ctx, tx, workspaceID, userID, id) // only to learn the channel, which never changes
	if err != nil {
		return Project{}, false, err
	}
	_, err = lockHome(ctx, tx, workspaceID, project.HomeChannelID, userID)
	if errors.Is(err, channels.ErrNotFound) {
		err = ErrNotFound // the person lost sight of the channel a moment ago
	}
	if err != nil {
		return Project{}, false, err
	}
	_, err = tx.Exec(ctx, "SELECT 1 FROM projects WHERE workspace_id = $1 AND (id = $2 OR prefix = $3) ORDER BY id FOR UPDATE", workspaceID, id, prefix)
	if err != nil {
		return Project{}, false, err
	}
	// Again, because someone else may have changed it while this waited.
	if project, err = look(ctx, tx, workspaceID, userID, id); err != nil {
		return Project{}, false, err
	}
	err = tx.QueryRow(ctx, "SELECT last_ticket > 0 FROM projects WHERE workspace_id = $1 AND id = $2", workspaceID, id).Scan(&hasTickets)
	return project, hasTickets, err
}

// Find returns a project, if the person can see it. It locks nothing. Its home channel never changes, but
// everything else may.
func Find(ctx context.Context, db querier, workspaceID, projectID, userID string) (Project, error) {
	var id pgtype.UUID
	if id.Scan(projectID) != nil {
		return Project{}, ErrNotFound // it isn't even an ID
	}
	return look(ctx, db, workspaceID, userID, id)
}

// NextTicket takes the next ticket number of a project, and returns it with the prefix. It locks the
// project: other changes to it, and other new tickets, wait until this one is saved. If it isn't
// saved, the number is free again. Lock the home channel first, and the workspace's counter after.
func NextTicket(ctx context.Context, tx pgx.Tx, workspaceID, projectID string) (number int, prefix string, err error) {
	err = tx.QueryRow(ctx, "UPDATE projects SET last_ticket = last_ticket + 1 WHERE workspace_id = $1 AND id = $2 RETURNING last_ticket, prefix",
		workspaceID, projectID).Scan(&number, &prefix)
	if err != nil {
		return 0, "", fmt.Errorf("take ticket number: %w", err)
	}
	return number, prefix, nil
}

// Lock locks a project, and with it all of its tickets, until the change is saved. Lock the home channel
// first, and the workspace's counter after.
func Lock(ctx context.Context, tx pgx.Tx, workspaceID, projectID string) error {
	if _, err := tx.Exec(ctx, "SELECT 1 FROM projects WHERE workspace_id = $1 AND id = $2 FOR NO KEY UPDATE", workspaceID, projectID); err != nil {
		return fmt.Errorf("lock project: %w", err)
	}
	return nil
}

// querier is the database, or a transaction in it.
type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func look(ctx context.Context, db querier, workspaceID, userID string, id pgtype.UUID) (Project, error) {
	rows, _ := db.Query(ctx, selectProject+" AND p.id = $3", workspaceID, userID, id) // CollectExactlyOneRow reports the error
	found, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Project])
	if errors.Is(err, pgx.ErrNoRows) {
		return Project{}, ErrNotFound
	}
	return found, err
}

// lockHome keeps the home channel as it is until the change is saved. An archived one makes its projects read-only.
func lockHome(ctx context.Context, tx pgx.Tx, workspaceID, channelID, userID string) (channels.Channel, error) {
	home, err := channels.Find(ctx, tx, workspaceID, channelID, userID, channels.KeepOpen)
	if err == nil && home.Archived {
		err = channels.ErrArchived
	}
	return home, err
}

// record announces a change. The home channel decides which open pages hear about it.
func record(ctx context.Context, tx pgx.Tx, workspaceID string, project Project) error {
	_, err := events.Record(ctx, tx, workspaceID, events.Event{Kind: events.ProjectsChanged, ChannelID: project.HomeChannelID})
	return err
}

// taken recognises the database's refusal of a repeated prefix or ID.
func taken(err error) error {
	var problem *pgconn.PgError
	if !errors.As(err, &problem) {
		return err
	}
	switch problem.ConstraintName {
	case "projects_workspace_id_prefix_key":
		return ErrPrefixTaken
	case "projects_pkey":
		return ErrIDTaken // also of a project that the person can't see
	case "labels_name":
		return ErrLabelTaken
	case "labels_pkey":
		return ErrIDTaken // of a label in another project
	}
	return err
}

func cleanName(name string) (string, error) {
	name, ok := CleanLine(name, 80)
	if !ok {
		return "", ErrInvalidName
	}
	return name, nil
}

// CleanLine removes spaces around a name or title. It must be one line that isn't too long, with at least
// one character that can be seen.
func CleanLine(text string, limit int) (clean string, ok bool) {
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) > limit || strings.ContainsFunc(text, unicode.IsControl) || !names.Visible(text) {
		return "", false
	}
	return text, true
}

var allowedPrefix = regexp.MustCompile(`^[A-Za-z]{2,6}$`)

// cleanPrefix turns " app " into "APP". It checks first, because some other letters become ordinary capitals.
func cleanPrefix(prefix string) (string, error) {
	prefix = strings.TrimSpace(prefix)
	if !allowedPrefix.MatchString(prefix) {
		return "", ErrInvalidPrefix
	}
	return strings.ToUpper(prefix), nil
}
