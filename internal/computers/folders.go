package computers

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"workbench/internal/members"
	"workbench/internal/visible"
)

// People approve folders on the computer itself, and the list there decides. The server only keeps a
// copy to show. It can take an approval back, but never give one.

var (
	ErrNoProject     = errors.New("no such project for this person")
	ErrBadFolders    = errors.New("this isn't a list of approved folders")
	ErrNotYourFolder = errors.New("this folder is on someone else's computer")
)

const folderLimit = 100 // for one computer

// Folder is an approved folder as its computer names it.
type Folder struct {
	ApprovalID, ProjectID string
	Name                  string // only the last part of the path
	Answers               bool   // agents may answer questions about the project in its channel
}

// ShownFolder is an approved folder as the page shows it.
type ShownFolder struct {
	ProjectID, Prefix, Project, Name string
	Removed                          bool // on the page. The computer hasn't confirmed it yet
	Answers                          bool // agents may answer questions about the project in its channel
}

// Project is what a computer needs to know before its owner approves a folder.
type Project struct {
	ID, Name, Prefix, Workspace string
	People                      []string `db:"-"` // everyone else who can use an agent on this computer
}

// Choice is a project that the computer's owner can approve a folder for.
type Choice struct{ ID, Name, Prefix string }

// Choices returns every project that the computer's owner can see now. In an archived channel, projects
// are read-only, so those are left out. It is only for choosing: FindProject checks the chosen one again.
func (s *Service) Choices(ctx context.Context, computer Known) ([]Choice, error) {
	rows, _ := s.db.Query(ctx, `
		SELECT p.id::text, p.name, p.prefix
		FROM projects AS p JOIN channels AS c ON c.id = p.home_channel_id
		WHERE p.workspace_id = $1 AND c.archived_at IS NULL AND c.id IN (SELECT channel_id FROM visible_channels($1, $2))
		ORDER BY lower(p.name), p.id`, computer.WorkspaceID, computer.userID) // CollectRows reports the error
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Choice])
	if err != nil {
		return nil, fmt.Errorf("list projects for a computer: %w", err)
	}
	return list, nil
}

// FindProject returns the project with this prefix, if the computer's owner can see it.
func (s *Service) FindProject(ctx context.Context, computer Known, prefix string) (Project, error) {
	rows, _ := s.db.Query(ctx, `
		SELECT p.id::text, p.name, p.prefix, w.name
		FROM projects AS p JOIN workspaces AS w ON w.id = p.workspace_id
		WHERE p.workspace_id = $1 AND p.prefix = $3 AND p.home_channel_id IN (SELECT channel_id FROM visible_channels($1, $2))`,
		computer.WorkspaceID, computer.userID, strings.ToUpper(visible.Text(prefix))) // CollectExactlyOneRow reports the error
	project, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Project])
	if errors.Is(err, pgx.ErrNoRows) {
		return Project{}, ErrNoProject
	}
	if err != nil {
		return Project{}, fmt.Errorf("find project for a folder: %w", err)
	}
	rows, _ = s.db.Query(ctx, `
		SELECT u.name FROM users AS u WHERE u.id IN (
			SELECT x.user_id FROM agent_users AS x JOIN agents AS a ON a.id = x.agent_id
			WHERE a.computer_id = $1 AND a.archived_at IS NULL
		) ORDER BY lower(u.name), u.id`, computer.ID)
	if project.People, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
		return Project{}, fmt.Errorf("find who can use agents on a computer: %w", err)
	}
	return project, nil
}

// SaveFolders replaces the server's copy with the computer's list. It returns the approvals in the
// list that were taken back on the page. The computer must remove those and send its list again.
// It leaves out projects that the owner can't see, without saying so.
func (s *Service) SaveFolders(ctx context.Context, computer Known, list []Folder) (removed []string, err error) {
	projects, wanted := []string{}, map[string]Folder{}
	for _, folder := range list {
		var approval, project pgtype.UUID
		if approval.Scan(folder.ApprovalID) != nil || project.Scan(folder.ProjectID) != nil ||
			folder.Name == "" || utf8.RuneCountInString(folder.Name) > 255 || visible.Text(folder.Name) != folder.Name {
			return nil, ErrBadFolders
		}
		folder.ApprovalID, folder.ProjectID = approval.String(), project.String()
		projects = append(projects, folder.ProjectID)
		wanted[folder.ProjectID] = folder
	}
	if len(wanted) != len(list) || len(list) > folderLimit {
		return nil, ErrBadFolders
	}
	err = s.log.Save(ctx, computer.WorkspaceID, func(tx pgx.Tx) error {
		removed = nil
		_, err := members.Lock(ctx, tx, computer.WorkspaceID, computer.userID)
		if errors.Is(err, members.ErrNotFound) {
			return ErrDisconnected
		}
		if err != nil {
			return err
		}
		// Projects come before computers in the order of locks, and the lines below point to them.
		rows, _ := tx.Query(ctx, `
			SELECT p.id::text FROM projects AS p
			WHERE p.workspace_id = $1 AND p.id = ANY($3) AND p.home_channel_id IN (SELECT channel_id FROM visible_channels($1, $2))
			ORDER BY p.id FOR KEY SHARE OF p`, computer.WorkspaceID, computer.userID, projects)
		seen, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		if err := lockConnected(ctx, tx, computer.ID); err != nil {
			return err
		}
		rows, _ = tx.Query(ctx, "SELECT approval_id::text, project_id::text, folder, answers, removed_at IS NOT NULL FROM approved_folders WHERE computer_id = $1", computer.ID)
		type line struct {
			Folder
			Removed bool
		}
		lines, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (l line, err error) {
			err = row.Scan(&l.ApprovalID, &l.ProjectID, &l.Name, &l.Answers, &l.Removed)
			return l, err
		})
		if err != nil {
			return err
		}
		before, keep := map[string]Folder{}, []string{}
		for _, line := range lines {
			before[line.ProjectID] = line.Folder
			if line.Removed && wanted[line.ProjectID].ApprovalID == line.ApprovalID {
				removed = append(removed, line.ApprovalID)
				keep = append(keep, line.ProjectID)
				delete(wanted, line.ProjectID)
			}
		}
		changed := false
		for _, id := range seen {
			folder, ok := wanted[id]
			if !ok {
				continue
			}
			keep = append(keep, id)
			if before[id] == folder {
				continue
			}
			changed = true
			_, err := tx.Exec(ctx, `
				INSERT INTO approved_folders (computer_id, workspace_id, project_id, approval_id, folder, answers) VALUES ($1, $2, $3, $4, $5, $6)
				ON CONFLICT (computer_id, project_id) DO UPDATE SET approval_id = $4, folder = $5, answers = $6, removed_at = NULL`,
				computer.ID, computer.WorkspaceID, id, folder.ApprovalID, folder.Name, folder.Answers)
			if err != nil {
				return err
			}
		}
		gone, err := tx.Exec(ctx, "DELETE FROM approved_folders WHERE computer_id = $1 AND project_id <> ALL($2)", computer.ID, keep)
		if err != nil || (!changed && gone.RowsAffected() == 0) {
			return err
		}
		return recordComputers(ctx, tx, computer.WorkspaceID)
	})
	if err != nil {
		return nil, fmt.Errorf("save approved folders: %w", err)
	}
	return removed, nil
}

func lockConnected(ctx context.Context, tx pgx.Tx, computerID string) error {
	var connected bool
	err := tx.QueryRow(ctx, "SELECT disconnected_at IS NULL FROM computers WHERE id = $1 FOR UPDATE", computerID).Scan(&connected)
	if err == nil && !connected {
		err = ErrDisconnected
	}
	return err
}

// Folders returns what is approved on a computer, for projects that this person can see. A
// disconnected computer has nothing.
func (s *Service) Folders(ctx context.Context, workspaceID, userID, computerID string) ([]ShownFolder, error) {
	var id pgtype.UUID
	if id.Scan(computerID) != nil {
		return nil, ErrNoComputer // it isn't even an ID
	}
	var exists bool
	if err := s.db.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM computers WHERE id = $1 AND workspace_id = $2)", id, workspaceID).Scan(&exists); err != nil {
		return nil, fmt.Errorf("list approved folders: %w", err)
	}
	if !exists {
		return nil, ErrNoComputer
	}
	rows, _ := s.db.Query(ctx, `
		SELECT p.id::text, p.prefix, p.name, f.folder, f.removed_at IS NOT NULL, f.answers
		FROM approved_folders AS f
		JOIN computers AS c ON c.id = f.computer_id
		JOIN projects AS p ON p.workspace_id = f.workspace_id AND p.id = f.project_id
		WHERE f.computer_id = $3 AND c.disconnected_at IS NULL AND p.home_channel_id IN (SELECT channel_id FROM visible_channels($1, $2))
		ORDER BY p.prefix`, workspaceID, userID, id) // CollectRows reports the error
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[ShownFolder])
	if err != nil {
		return nil, fmt.Errorf("list approved folders: %w", err)
	}
	return list, nil
}

// RemoveFolder takes back an approval. Only the computer's owner may do this. The open connection of
// the computer hears about it, and an offline computer hears it as soon as it is back.
func (s *Service) RemoveFolder(ctx context.Context, workspaceID, userID, computerID, projectID string) error {
	err := s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		if _, err := members.Lock(ctx, tx, workspaceID, userID); err != nil {
			return err
		}
		var computer, project pgtype.UUID
		if project.Scan(projectID) != nil {
			return ErrNoProject
		}
		if computer.Scan(computerID) != nil {
			return ErrNoComputer
		}
		// The project first, so that nobody learns about one that they can't see.
		var seen bool
		err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM projects WHERE workspace_id = $1 AND id = $3 AND home_channel_id IN (SELECT channel_id FROM visible_channels($1, $2)))",
			workspaceID, userID, project).Scan(&seen)
		if err != nil {
			return err
		}
		if !seen {
			return ErrNoProject
		}
		var mine bool
		err = tx.QueryRow(ctx, "SELECT user_id = $3 FROM computers WHERE id = $1 AND workspace_id = $2 FOR UPDATE", computer, workspaceID, userID).Scan(&mine)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoComputer
		}
		if err != nil {
			return err
		}
		if !mine {
			return ErrNotYourFolder
		}
		changed, err := tx.Exec(ctx, "UPDATE approved_folders SET removed_at = clock_timestamp() WHERE computer_id = $1 AND project_id = $2 AND removed_at IS NULL", computer, project)
		if err != nil || changed.RowsAffected() == 0 {
			return err
		}
		return recordComputers(ctx, tx, workspaceID)
	})
	if err != nil {
		return fmt.Errorf("remove approved folder: %w", err)
	}
	return nil
}
