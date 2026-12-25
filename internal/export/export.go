// Package export writes what everyone in a workspace can see into one zip file, for an owner who wants
// to keep it or take it elsewhere: public channels, their tickets and files, and the members.
//
// The file is made to be passed on. So private channels and direct messages are never in it, not even
// those that the owner is in, and nothing in it tells that they exist.
package export

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/files"
	"workbench/internal/members"
	"workbench/internal/messages"
	"workbench/internal/workspaces"
)

const leftOut = "Private channels and direct messages are left out, also those of the owner who made this export."

const readme = `This is an export of %s, made with Workngn on %s.

%s
Tickets of private channels, and links to them, are left out too.

workspace.json   the workspace, its members, and a list of the channels and projects
channels/        every public channel with its messages, also the archived ones. "agent" marks
                 what an agent answered or wrote there
tickets/         the tickets of every project whose channel is public
files/           the files that people sent in these channels. The messages say where each one is

Not in here either: deleted messages, files that nobody sent, the history of tickets, the work of
agents, email addresses, passwords and keys. This is not a backup. It can't be restored.
`

// Service makes exports. Create it with New.
type Service struct {
	db    *pgxpool.Pool
	files *files.Service
}

func New(db *pgxpool.Pool, files *files.Service) *Service { return &Service{db: db, files: files} }

// Export is ready to be sent. Its texts are from one moment, and wait in a temporary file, so a slow
// download doesn't keep the database busy. Close it at the end.
type Export struct {
	Name string // for the zip file

	service             *Service
	workspaceID, userID string
	texts               *os.File
	target              *target
	archive             *zip.Writer
	made                time.Time
	files               []attached
}

// target lets one zip file begin in the temporary file and go on to the person who downloads it.
type target struct{ io.Writer }

type person struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type attached struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int64  `json:"size"`
	Type string `json:"type"`
	Path string `json:"path"` // where it is in the export
}

// Prepare collects all texts. userID is the owner who asks.
func (s *Service) Prepare(ctx context.Context, workspaceID, userID string) (_ *Export, err error) {
	texts, err := os.CreateTemp("", "workngn-export-") // only the server's own user can read it
	if err != nil {
		return nil, fmt.Errorf("prepare export: %w", err)
	}
	to := &target{texts}
	export := &Export{service: s, workspaceID: workspaceID, userID: userID, texts: texts, target: to, archive: zip.NewWriter(to), made: time.Now().UTC()}
	defer func() {
		if err != nil {
			export.Close()
		}
	}()
	oneMoment := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	if err := pgx.BeginTxFunc(ctx, s.db, oneMoment, func(tx pgx.Tx) error { return export.write(ctx, tx) }); err != nil {
		return nil, fmt.Errorf("prepare export: %w", err)
	}
	if err := export.archive.Flush(); err != nil {
		return nil, fmt.Errorf("prepare export: %w", err)
	}
	return export, nil
}

// Close removes the temporary file.
func (e *Export) Close() {
	e.texts.Close()
	if err := os.Remove(e.texts.Name()); err != nil {
		var reason syscall.Errno // without the path, which can hold a person's name
		errors.As(err, &reason)
		slog.Error("could not remove temporary export", "error", reason)
	}
}

// Send writes the whole zip file. After an error, it isn't complete, and the caller must make sure that
// the person sees that.
func (e *Export) Send(ctx context.Context, to io.Writer) error {
	if _, err := e.texts.Seek(0, io.SeekStart); err != nil {
		return fmt.Errorf("send export: %w", err)
	}
	if _, err := io.Copy(to, e.texts); err != nil {
		return fmt.Errorf("send export: %w", err)
	}
	e.target.Writer = to
	var missing []attached
	for _, file := range e.files {
		sent, err := e.sendFile(ctx, file)
		if err != nil {
			return fmt.Errorf("send export: %w", err)
		}
		if !sent {
			missing = append(missing, file)
		}
	}
	if len(missing) > 0 {
		note, err := e.create("missing-files.txt", zip.Deflate)
		if err != nil {
			return fmt.Errorf("send export: %w", err)
		}
		fmt.Fprintln(note, "These files aren't in the export. They were deleted while it was made, or the server doesn't have them.")
		for _, file := range missing {
			fmt.Fprintln(note, file.Path) // Close reports an error
		}
	}
	if err := e.archive.Close(); err != nil {
		return fmt.Errorf("send export: %w", err)
	}
	return nil
}

// sendFile looks again whether the file may be passed on, because the ones before it can have taken
// long. It returns false if the file is gone.
func (e *Export) sendFile(ctx context.Context, file attached) (bool, error) {
	if err := mustBeOwner(ctx, e.service.db, e.workspaceID, e.userID); err != nil {
		return false, err
	}
	var public bool
	if err := e.service.db.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM files AS f
			JOIN messages AS m ON m.workspace_id = f.workspace_id AND m.id = f.message_id
			JOIN channels AS c ON c.id = m.channel_id
			WHERE f.workspace_id = $1 AND f.id = $2 AND f.removed_at IS NULL AND m.deleted_at IS NULL AND NOT c.private)`,
		e.workspaceID, file.ID).Scan(&public); err != nil || !public {
		return false, err
	}
	content, err := e.service.files.Content(file.ID)
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, files.ErrNotSetUp) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer content.Close()
	entry, err := e.create(file.Path, zip.Store) // most big files are pictures, which don't get smaller
	if err != nil {
		return false, err
	}
	_, err = io.Copy(entry, content)
	return err == nil, err
}

func (e *Export) create(path string, method uint16) (io.Writer, error) {
	return e.archive.CreateHeader(&zip.FileHeader{Name: path, Method: method, Modified: e.made})
}

type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func mustBeOwner(ctx context.Context, db querier, workspaceID, userID string) error {
	var role members.Role
	err := db.QueryRow(ctx, "SELECT role FROM members WHERE workspace_id = $1 AND user_id = $2 AND removed_at IS NULL", workspaceID, userID).Scan(&role)
	if errors.Is(err, pgx.ErrNoRows) {
		return workspaces.ErrNotFound
	}
	if err == nil && role != members.Owner {
		return workspaces.ErrOwnersOnly
	}
	return err
}

type member struct {
	person
	Role     string    `json:"role"`
	JoinedAt time.Time `json:"joinedAt"`
}

type channel struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
	Archived  bool      `json:"archived"`
	File      string    `json:"file" db:"-"`
}

type project struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Prefix      string    `json:"prefix"`
	HomeChannel string    `json:"homeChannel"`
	CreatedAt   time.Time `json:"createdAt"`
	File        string    `json:"file" db:"-"`
}

type about struct {
	Format    int `json:"format"` // of this export. It grows when something changes its meaning
	Workspace struct {
		ID        string    `json:"id"`
		Name      string    `json:"name"`
		CreatedAt time.Time `json:"createdAt"`
	} `json:"workspace"`
	ExportedAt time.Time `json:"exportedAt"`
	LeftOut    string    `json:"leftOut"`
	Members    []member  `json:"members"`
	Channels   []channel `json:"channels"`
	Projects   []project `json:"projects"`
}

// write puts all texts into the zip file. Every query here says itself that a channel must be public.
// It doesn't ask what the owner can see, because owners are in private channels too.
func (e *Export) write(ctx context.Context, tx pgx.Tx) error {
	if err := mustBeOwner(ctx, tx, e.workspaceID, e.userID); err != nil {
		return err
	}
	all := about{Format: 1, ExportedAt: e.made, LeftOut: leftOut}
	if err := tx.QueryRow(ctx, "SELECT id::text, name, created_at FROM workspaces WHERE id = $1", e.workspaceID).
		Scan(&all.Workspace.ID, &all.Workspace.Name, &all.Workspace.CreatedAt); err != nil {
		return err
	}
	day := e.made.Format(time.DateOnly)
	e.Name = safeName(all.Workspace.Name + " export " + day + ".zip")

	rows, _ := tx.Query(ctx, `
		SELECT u.id::text, u.name, m.role, m.joined_at FROM members AS m JOIN users AS u ON u.id = m.user_id
		WHERE m.workspace_id = $1 AND m.removed_at IS NULL ORDER BY lower(u.name), u.id`, e.workspaceID) // CollectRows reports the error
	var err error
	if all.Members, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (one member, err error) {
		return one, row.Scan(&one.ID, &one.Name, &one.Role, &one.JoinedAt)
	}); err != nil {
		return err
	}
	rows, _ = tx.Query(ctx, `
		SELECT id::text, name, created_at, archived_at IS NOT NULL FROM channels
		WHERE workspace_id = $1 AND NOT private ORDER BY name`, e.workspaceID)
	if all.Channels, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (one channel, err error) {
		err = row.Scan(&one.ID, &one.Name, &one.CreatedAt, &one.Archived)
		one.File = "channels/" + one.Name + ".json" // only letters, numbers, - and _, and no two are the same
		return one, err
	}); err != nil {
		return err
	}
	rows, _ = tx.Query(ctx, `
		SELECT p.id::text, p.name, p.prefix, c.name, p.created_at FROM projects AS p JOIN channels AS c ON c.id = p.home_channel_id
		WHERE p.workspace_id = $1 AND NOT c.private ORDER BY p.prefix`, e.workspaceID)
	if all.Projects, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (one project, err error) {
		err = row.Scan(&one.ID, &one.Name, &one.Prefix, &one.HomeChannel, &one.CreatedAt)
		one.File = "tickets/" + one.Prefix + ".json"
		return one, err
	}); err != nil {
		return err
	}
	// Who was removed too, because their name still stands in old messages. Messages can also name agents.
	rows, _ = tx.Query(ctx, `
		SELECT u.id::text, u.name FROM members AS m JOIN users AS u ON u.id = m.user_id WHERE m.workspace_id = $1
		UNION ALL SELECT id::text, name FROM agents WHERE workspace_id = $1`, e.workspaceID)
	everyone, err := pgx.CollectRows(rows, pgx.RowToStructByPos[messages.Person])
	if err != nil {
		return err
	}

	text, err := e.create("README.txt", zip.Deflate)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(text, readme, all.Workspace.Name, day, leftOut); err != nil {
		return err
	}
	if err := e.writeJSON("workspace.json", all); err != nil {
		return err
	}
	for _, one := range all.Channels {
		if err := e.writeChannel(ctx, tx, one, everyone); err != nil {
			return fmt.Errorf("a channel: %w", err)
		}
	}
	links, err := e.readLinks(ctx, tx)
	if err != nil {
		return fmt.Errorf("links: %w", err)
	}
	for _, one := range all.Projects {
		if err := e.writeTickets(ctx, tx, one, links); err != nil {
			return fmt.Errorf("tickets: %w", err)
		}
	}
	return nil
}

func (e *Export) writeJSON(path string, value any) error {
	to, err := e.create(path, zip.Deflate)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(to)
	encoder.SetEscapeHTML(false) // people should be able to read it
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

type message struct {
	ID            string     `json:"id"`
	ThreadID      string     `json:"threadId,omitempty"` // the message that this one answers
	AlsoInChannel bool       `json:"alsoInChannel,omitempty"`
	Author        person     `json:"author"`
	ByAgent       bool       `json:"agent,omitempty"` // the author is an agent
	SentAt        time.Time  `json:"sentAt"`
	EditedAt      *time.Time `json:"editedAt,omitempty"`
	Notice        bool       `json:"notice,omitempty"`  // a line by the product
	Deleted       bool       `json:"deleted,omitempty"` // it's only here because it has replies
	Text          string     `json:"text"`
	Reactions     []reaction `json:"reactions,omitempty"`
	Files         []attached `json:"files,omitempty"`
}

type reaction struct {
	Emoji  string   `json:"emoji"`
	People []person `json:"people"`
}

// writeChannel writes one message after the other, because a channel can have very many.
func (e *Export) writeChannel(ctx context.Context, tx pgx.Tx, one channel, everyone []messages.Person) error {
	to, err := e.create(one.File, zip.Deflate)
	if err != nil {
		return err
	}
	name, err := json.Marshal(one.Name)
	if err != nil {
		return err
	}
	fmt.Fprintf(to, "{\n\"id\": %q,\n\"name\": %s,\n\"archived\": %v,\n\"messages\": [", one.ID, name, one.Archived) // a later write reports an error
	encoder := json.NewEncoder(to)
	encoder.SetEscapeHTML(false)
	rows, err := tx.Query(ctx, `
		SELECT m.id::text, coalesce(m.thread_id::text, ''), m.also_in_channel, coalesce(a.id, u.id)::text, coalesce(a.name, u.name), a.id IS NOT NULL, m.sent_at, m.edited_at, m.notice AND a.id IS NULL, m.deleted_at IS NOT NULL, m.text,
			(SELECT json_agg(json_build_object('emoji', emoji, 'people', people) ORDER BY first) FROM (
				SELECT r.emoji, min(r.number) AS first, json_agg(json_build_object('id', p.id, 'name', p.name) ORDER BY r.number) AS people
				FROM reactions AS r JOIN users AS p ON p.id = r.user_id
				WHERE r.workspace_id = m.workspace_id AND r.message_id = m.id GROUP BY r.emoji) AS each_emoji),
			(SELECT json_agg(json_build_object('id', f.id, 'name', f.name, 'size', f.size, 'type', f.type) ORDER BY f.place)
				FROM files AS f WHERE f.workspace_id = m.workspace_id AND f.message_id = m.id AND f.removed_at IS NULL)
		FROM messages AS m JOIN users AS u ON u.id = m.author_id JOIN channels AS c ON c.id = m.channel_id
		LEFT JOIN agent_answers AS q ON q.id = m.answer_id LEFT JOIN agents AS a ON a.id = coalesce(m.agent_id, q.agent_id)
		WHERE m.workspace_id = $1 AND m.channel_id = $2 AND NOT c.private AND (m.deleted_at IS NULL OR EXISTS (
			SELECT 1 FROM messages AS r WHERE r.workspace_id = m.workspace_id AND r.thread_id = m.id AND r.deleted_at IS NULL))
		ORDER BY m.number`, e.workspaceID, one.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for between := "\n"; rows.Next(); between = "," {
		var m message
		if err := rows.Scan(&m.ID, &m.ThreadID, &m.AlsoInChannel, &m.Author.ID, &m.Author.Name, &m.ByAgent, &m.SentAt, &m.EditedAt, &m.Notice, &m.Deleted, &m.Text, &m.Reactions, &m.Files); err != nil {
			return err
		}
		if !m.Notice && !m.ByAgent {
			m.Text = messages.WithNames(m.Text, everyone)
		}
		for i := range m.Files {
			m.Files[i].Path = "files/" + m.Files[i].ID + "/" + safeName(m.Files[i].Name)
		}
		e.files = append(e.files, m.Files...)
		io.WriteString(to, between)
		if err := encoder.Encode(m); err != nil {
			return err
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	_, err = io.WriteString(to, "]\n}\n")
	return err
}

type ticket struct {
	Name        string     `json:"name"` // such as APP-12
	ID          string     `json:"id"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	Status      string     `json:"status"`
	Priority    string     `json:"priority"`
	Creator     person     `json:"creator"`
	MadeBy      *person    `json:"madeBy,omitempty"` // the agent that made it, in a run that the creator started
	CreatedAt   time.Time  `json:"createdAt"`
	FinishedAt  *time.Time `json:"finishedAt,omitempty"`
	Assignee    *assignee  `json:"assignee,omitempty"`
	Labels      []string   `json:"labels,omitempty"`
	Links       []link     `json:"links,omitempty"`
	Channel     string     `json:"channel"`  // where its thread is
	ThreadID    string     `json:"threadId"` // the first message of the thread
}

type assignee struct {
	person
	Kind string `json:"kind"` // person or agent
}

type link struct {
	Kind   string `json:"kind"`
	Ticket string `json:"ticket"`
}

// publicTickets has every ticket that everyone can see: its project's home channel is public, and so is
// the channel of its thread. Links go only from one of these to another.
const publicTickets = `
	WITH open AS (
		SELECT t.*, p.prefix || '-' || t.number AS called, c.name AS channel
		FROM tickets AS t
		JOIN projects AS p ON p.workspace_id = t.workspace_id AND p.id = t.project_id
		JOIN channels AS home ON home.id = p.home_channel_id
		JOIN messages AS m ON m.workspace_id = t.workspace_id AND m.id = t.thread_id
		JOIN channels AS c ON c.id = m.channel_id
		WHERE t.workspace_id = $1 AND NOT home.private AND NOT c.private
	)`

// readLinks returns the links of each ticket, from both of its ends.
func (e *Export) readLinks(ctx context.Context, tx pgx.Tx) (map[string][]link, error) {
	rows, _ := tx.Query(ctx, publicTickets+`
		SELECT l.kind, a.id::text, a.called, b.id::text, b.called
		FROM ticket_links AS l JOIN open AS a ON a.id = l.ticket_id JOIN open AS b ON b.id = l.other_id
		WHERE l.workspace_id = $1 ORDER BY a.created_at, a.id, b.created_at, b.id`, e.workspaceID) // ForEachRow reports the error
	links := map[string][]link{}
	var kind, fromID, from, toID, to string
	_, err := pgx.ForEachRow(rows, []any{&kind, &fromID, &from, &toID, &to}, func() error {
		there, back := "relates_to", "relates_to"
		switch kind {
		case "blocks":
			there, back = "blocks", "blocked_by"
		case "parent":
			there, back = "sub_ticket", "parent"
		}
		links[fromID] = append(links[fromID], link{there, to})
		links[toID] = append(links[toID], link{back, from})
		return nil
	})
	return links, err
}

func (e *Export) writeTickets(ctx context.Context, tx pgx.Tx, one project, links map[string][]link) error {
	rows, _ := tx.Query(ctx, publicTickets+`
		SELECT t.called, t.id::text, t.title, t.description, t.status, t.priority, u.id::text, u.name, t.created_at, t.finished_at,
			(SELECT json_build_object('id', a.id, 'name', a.name) FROM agents AS a WHERE a.id = t.made_by),
			(SELECT json_build_object('id', a.id, 'name', a.name, 'kind', 'person') FROM users AS a WHERE a.id = t.assignee_id),
			(SELECT json_build_object('id', a.id, 'name', a.name, 'kind', 'agent') FROM agents AS a WHERE a.id = t.agent_id),
			(SELECT json_agg(l.name ORDER BY lower(l.name)) FROM ticket_labels AS k JOIN labels AS l ON l.workspace_id = k.workspace_id AND l.id = k.label_id
				WHERE k.workspace_id = t.workspace_id AND k.ticket_id = t.id),
			t.channel, t.thread_id::text
		FROM open AS t JOIN users AS u ON u.id = t.creator_id
		WHERE t.project_id = $2 ORDER BY t.number`, e.workspaceID, one.ID) // CollectRows reports the error
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (t ticket, err error) {
		var agent *assignee
		err = row.Scan(&t.Name, &t.ID, &t.Title, &t.Description, &t.Status, &t.Priority, &t.Creator.ID, &t.Creator.Name, &t.CreatedAt, &t.FinishedAt, &t.MadeBy,
			&t.Assignee, &agent, &t.Labels, &t.Channel, &t.ThreadID)
		t.Links = links[t.ID]
		if agent != nil {
			t.Assignee = agent
		}
		return t, err
	})
	if err != nil {
		return err
	}
	return e.writeJSON(one.File, struct {
		project
		File    string   `json:"file,omitempty"` // the reader already has it
		Tickets []ticket `json:"tickets"`
	}{project: one, Tickets: list})
}

// safeName makes a name that every system can save. Names of files have no folders and nothing
// invisible in them already, but Windows refuses more than that.
func safeName(name string) string {
	name = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, name)
	return strings.TrimRight(name, ". ")
}
