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
	"path"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"

	"workbench/internal/files"
	"workbench/internal/members"
	"workbench/internal/messages"
	"workbench/internal/workspaces"
)

const leftOut = "Private channels and direct messages are left out, also those of the owner who made this export."

const readme = `This is an export of %s, made with Workngn on %s.

%s
Tickets of private channels, and links to them, are left out too.

Format 1
Start with workspace.json. Check format before reading the rest. Removing or renaming a field,
changing its type, meaning or order in a list, or breaking how files fit together raises the number.
New optional fields can appear at the same number. Ignore fields you don't know.

Each JSON file is one UTF-8 object. Object keys and ZIP entries have no required order.
Each line below gives an object, a field, its type and its meaning. [] means a list.
? means optional. A missing list is empty, a missing boolean is false and other missing
values mean none unless noted. IDs are strings. Compare them exactly within their kind.
Times use RFC 3339, with optional fractional seconds and Z (UTC) or a numeric offset
such as +04:00. Compare instants after adjusting for the offset.

workspace.json (Index)
  Index.format number  Format number, currently 1.
  Index.workspace Workspace  The workspace exported.
  Index.exportedAt time  When the export started, in UTC.
  Index.leftOut string  What the export excludes for privacy.
  Index.members Member[]  Current members by lower-case name, then ID.
  Index.formerMembers Person[] ? Former members in the same order.
  Index.channels ChannelRef[]  Public channels by name, including archived ones.
  Index.projects ProjectRef[]  Projects with public home channels, by prefix.
  Workspace.id string  Workspace ID.
  Workspace.name string  Workspace name.
  Workspace.createdAt time  When the workspace was created.
  Member.id string  Person ID.
  Member.name string  Display name.
  Member.role string  owner or member.
  Member.joinedAt time  When the person joined.
  Person.id string  Person or agent ID, also used in mentions.
  Person.name string  Display name. Deleted accounts appear as "Deleted person".
  ChannelRef.id string  Channel ID.
  ChannelRef.name string  Channel name, used by projects and tickets.
  ChannelRef.general boolean  Whether this is the general channel.
  ChannelRef.createdAt time  When the channel was created.
  ChannelRef.archived boolean  Whether the channel is archived.
  ChannelRef.file string  ZIP path to the Channel object.
  ProjectRef.id string  Project ID.
  ProjectRef.name string  Project name.
  ProjectRef.prefix string  First part of ticket names.
  ProjectRef.homeChannel string  Name of the project's home channel.
  ProjectRef.createdAt time  When the project was created.
  ProjectRef.file string  ZIP path to the Project object.

channels/ (one Channel per file)
  Channel.id string  Channel ID from the index.
  Channel.name string  Channel name.
  Channel.archived boolean  Whether the channel is archived.
  Channel.messages Message[]  Messages and replies together in posting order, oldest first.
  Message.id string  Message ID.
  Message.threadId string ? ID of the first message in this channel's thread. Absent on roots.
  Message.alsoInChannel boolean ? Show this reply in the channel too.
  Message.author Person  Who posted it.
  Message.agent boolean ? The author is an agent.
  Message.sentAt time  When posted.
  Message.editedAt time ? When last edited.
  Message.notice boolean ? A line from Workngn.
  Message.deleted boolean ? A deleted root kept to connect its surviving replies.
  Message.text string  Display text with names for mentions in people's messages. A mention of nobody known is "@someone".
  Message.original string ? Text with mention marks when names were found.
  Message.mentions Person[] ? Names for <@person:ID> and <@agent:ID>, once each in first-use order.
  Message.reactions Reaction[] ? Groups by emoji, earliest remaining reaction first.
  Message.files File[] ? Attachments in the order sent.
  Message.asked Asked ? The agent asked and how far it got.
  Message.answer Answer ? What an answer is based on. Absent if its project is no longer public.
  Reaction.emoji string  The emoji used.
  Reaction.people Person[]  People in the order they reacted.
  Asked.agent Person  Agent asked.
  Asked.state string  waiting, working, answered or failed.
  Asked.reason string ? Failure code.
  Answer.agent Person  Agent that answered.
  Answer.ownerId string  Person ID of the agent's owner.
  Answer.project string  Name of the project read.
  Answer.branch string  Branch read.
  Answer.commit string  Commit read.
  Answer.seconds number  Elapsed time in whole seconds.
  Answer.cost number ? Estimated US dollars. Missing means unknown.
  Answer.cut boolean  Whether the end of the answer was cut off.

files/ holds the original bytes. If any are unavailable, missing-files.txt has one line
of explanation followed by one missing ZIP path per line in attachment order.
  File.id string  Attachment ID.
  File.name string  Original file name.
  File.size number  Size in bytes.
  File.type string  Media type.
  File.width number ? Image width in pixels if known.
  File.height number ? Image height in pixels if known.
  File.path string  ZIP path to the bytes unless listed in missing-files.txt.

tickets/ (one Project per file)
  Project.id string  Project ID from the index.
  Project.name string  Project name.
  Project.prefix string  First part of ticket names.
  Project.homeChannel string  Home channel name.
  Project.createdAt time  When the project was created.
  Project.tickets Ticket[]  Tickets with public threads, in increasing ticket number order.
  Ticket.name string  Prefix and number, such as APP-12. Links use this name.
  Ticket.id string  Ticket ID.
  Ticket.title string  Title with mention marks intact.
  Ticket.description string  Description with mention marks intact.
  Ticket.mentions Person[] ? As for messages, reading title then description.
  Ticket.status string  backlog, todo, in_progress, in_review, done or cancelled.
  Ticket.place string  Sort within a status by this string in ascending character order.
  Ticket.priority string  none, low, medium, high or urgent.
  Ticket.creator Person  Person who created the ticket or started the run that did.
  Ticket.madeBy Person ? Agent that created the ticket.
  Ticket.createdAt time  When created.
  Ticket.finishedAt time ? When finished.
  Ticket.assignee Assignee ? Who works on it.
  Ticket.labels string[] ? Label names by lower-case name.
  Ticket.labelDetails Label[] ? Labels in the same order.
  Ticket.links Link[] ? Both ends list each link, ordered by source then target creation time and ID.
  Ticket.channel string  Name of the channel holding the thread.
  Ticket.threadId string  ID of the first message in that channel's thread.
  Assignee.id string  Person or agent ID.
  Assignee.name string  Display name.
  Assignee.kind string  person or agent.
  Assignee.left boolean ? The person left or the agent was archived.
  Label.id string  Label ID.
  Label.name string  Label name.
  Label.color string  Label color.
  Link.kind string  The other ticket is a parent or sub_ticket, or this ticket blocks, is blocked_by or relates_to it.
  Link.ticket string  Other ticket's name. Look across all projects.

Names of files can be shorter or a little different here, so that every computer can save them. The paths
in the JSON files are the right ones, and "name" is always the full name.

Not in here either: deleted message text, files that nobody sent, the history of tickets, the runs of
agents, skills, settings of agents and of channels, and the email addresses, passwords and keys of accounts.
An answer whose project isn't public any more doesn't say what it is based on. What people wrote or sent in
public is in here as it is, so check it before you pass this on. This is not a backup. It can't be restored.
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

type person = messages.Person

type attached struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	Type   string `json:"type"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
	Path   string `json:"path"` // where it is in the export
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
		fmt.Fprintln(note, "These files aren't in the export. They were deleted or became private while it was made, or the server doesn't have them.")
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
	General   bool      `json:"general"`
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
	ExportedAt    time.Time `json:"exportedAt"`
	LeftOut       string    `json:"leftOut"`
	Members       []member  `json:"members"`
	FormerMembers []person  `json:"formerMembers,omitempty"`
	Channels      []channel `json:"channels"`
	Projects      []project `json:"projects"`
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
	e.Name = safeName(all.Workspace.Name) + " export " + day + ".zip"

	rows, _ := tx.Query(ctx, `
		SELECT u.id::text, u.name, m.role, m.joined_at, m.removed_at IS NOT NULL FROM members AS m JOIN users AS u ON u.id = m.user_id
		WHERE m.workspace_id = $1 ORDER BY lower(u.name), u.id`, e.workspaceID) // ForEachRow reports the error
	names := directory{}
	var one member
	var former bool
	_, err := pgx.ForEachRow(rows, []any{&one.ID, &one.Name, &one.Role, &one.JoinedAt, &former}, func() error {
		names["<@person:"+one.ID+">"] = one.person
		if former {
			all.FormerMembers = append(all.FormerMembers, one.person)
		} else {
			all.Members = append(all.Members, one)
		}
		return nil
	})
	if err != nil {
		return err
	}
	rows, _ = tx.Query(ctx, "SELECT id::text, name FROM agents WHERE workspace_id = $1", e.workspaceID)
	var agent person
	_, err = pgx.ForEachRow(rows, []any{&agent.ID, &agent.Name}, func() error {
		names["<@agent:"+agent.ID+">"] = agent
		return nil
	})
	if err != nil {
		return err
	}
	used := map[string]bool{}
	rows, _ = tx.Query(ctx, `
		SELECT id::text, name, created_at, archived_at IS NOT NULL FROM channels
		WHERE workspace_id = $1 AND NOT private ORDER BY name`, e.workspaceID)
	if all.Channels, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (one channel, err error) {
		err = row.Scan(&one.ID, &one.Name, &one.CreatedAt, &one.Archived)
		one.General = one.Name == "general"
		one.File = "channels/" + channelFile(one.Name, one.ID, used)
		return one, err
	}); err != nil {
		return err
	}
	rows, _ = tx.Query(ctx, `
		SELECT p.id::text, p.name, p.prefix, c.name, p.created_at FROM projects AS p JOIN channels AS c ON c.id = p.home_channel_id
		WHERE p.workspace_id = $1 AND NOT c.private ORDER BY p.prefix`, e.workspaceID)
	if all.Projects, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (one project, err error) {
		err = row.Scan(&one.ID, &one.Name, &one.Prefix, &one.HomeChannel, &one.CreatedAt)
		one.File = "tickets/" + safeName(one.Prefix) + ".json"
		return one, err
	}); err != nil {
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
		if err := e.writeChannel(ctx, tx, one, names); err != nil {
			return fmt.Errorf("a channel: %w", err)
		}
	}
	links, err := e.readLinks(ctx, tx)
	if err != nil {
		return fmt.Errorf("links: %w", err)
	}
	for _, one := range all.Projects {
		if err := e.writeTickets(ctx, tx, one, links, names); err != nil {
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

// Only names actually used in public text go into its list of mentions.
type directory map[string]person

func (names directory) mentions(text string) []person {
	var found []person
	seen := map[string]bool{}
	for _, token := range messages.MentionTokens(text) {
		if p, ok := names[token]; ok && !seen[token] {
			found = append(found, p)
			seen[token] = true
		}
	}
	return found
}

type asked struct {
	Agent  person `json:"agent"`
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
}

type answer struct {
	Agent   person   `json:"agent"`
	OwnerID string   `json:"ownerId"`
	Project string   `json:"project"`
	Branch  string   `json:"branch"`
	Commit  string   `json:"commit"`
	Seconds int      `json:"seconds"`
	Cost    *float64 `json:"cost,omitempty"`
	Cut     bool     `json:"cut"`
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
	Original      string     `json:"original,omitempty"`
	Mentions      []person   `json:"mentions,omitempty"`
	Reactions     []reaction `json:"reactions,omitempty"`
	Files         []attached `json:"files,omitempty"`
	Asked         *asked     `json:"asked,omitempty"`
	Answer        *answer    `json:"answer,omitempty"`
}

type reaction struct {
	Emoji  string   `json:"emoji"`
	People []person `json:"people"`
}

// writeChannel writes one message after the other, because a channel can have very many.
func (e *Export) writeChannel(ctx context.Context, tx pgx.Tx, one channel, names directory) error {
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
			(SELECT json_agg(json_build_object('id', f.id, 'name', f.name, 'size', f.size, 'type', f.type, 'width', f.width, 'height', f.height) ORDER BY f.place)
				FROM files AS f WHERE f.workspace_id = m.workspace_id AND f.message_id = m.id AND f.removed_at IS NULL),
			(SELECT json_build_object('agent', json_build_object('id', g.id, 'name', g.name), 'state', ask.state, 'reason', ask.reason)
				FROM agent_answers AS ask JOIN agents AS g ON g.id = ask.agent_id
				WHERE ask.workspace_id = m.workspace_id AND ask.question_id = m.id AND m.deleted_at IS NULL),
			(SELECT json_build_object('agent', json_build_object('id', a.id, 'name', a.name), 'ownerId', a.owner_id,
				'project', p.name, 'branch', q.branch, 'commit', q.commit_id, 'seconds', extract(epoch FROM q.ended_at - q.taken_at)::int,
				'cost', q.cost, 'cut', q.cut)
				FROM projects AS p JOIN channels AS home ON home.id = p.home_channel_id
				WHERE p.workspace_id = m.workspace_id AND p.id = q.project_id AND NOT home.private AND m.deleted_at IS NULL)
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
		if err := rows.Scan(&m.ID, &m.ThreadID, &m.AlsoInChannel, &m.Author.ID, &m.Author.Name, &m.ByAgent, &m.SentAt, &m.EditedAt, &m.Notice, &m.Deleted, &m.Text, &m.Reactions, &m.Files, &m.Asked, &m.Answer); err != nil {
			return err
		}
		if !m.Notice && !m.ByAgent {
			m.Mentions = names.mentions(m.Text)
			if len(m.Mentions) > 0 {
				m.Original = m.Text
			}
			m.Text = messages.WithNames(m.Text, m.Mentions)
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

type label struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"`
}

type ticket struct {
	Name         string     `json:"name"` // such as APP-12
	ID           string     `json:"id"`
	Title        string     `json:"title"`
	Description  string     `json:"description"`
	Mentions     []person   `json:"mentions,omitempty"`
	Status       string     `json:"status"`
	Place        string     `json:"place"`
	Priority     string     `json:"priority"`
	Creator      person     `json:"creator"`
	MadeBy       *person    `json:"madeBy,omitempty"` // the agent that made it, in a run that the creator started
	CreatedAt    time.Time  `json:"createdAt"`
	FinishedAt   *time.Time `json:"finishedAt,omitempty"`
	Assignee     *assignee  `json:"assignee,omitempty"`
	Labels       []string   `json:"labels,omitempty"`
	LabelDetails []label    `json:"labelDetails,omitempty"`
	Links        []link     `json:"links,omitempty"`
	Channel      string     `json:"channel"`  // where its thread is
	ThreadID     string     `json:"threadId"` // the first message of the thread
}

type assignee struct {
	person
	Kind string `json:"kind"`           // person or agent
	Left bool   `json:"left,omitempty"` // removed from the workspace, or an archived agent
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

func (e *Export) writeTickets(ctx context.Context, tx pgx.Tx, one project, links map[string][]link, names directory) error {
	rows, _ := tx.Query(ctx, publicTickets+`
		SELECT t.called, t.id::text, t.title, t.description, t.status, t.priority, u.id::text, u.name, t.created_at, t.finished_at,
			(SELECT json_build_object('id', a.id, 'name', a.name) FROM agents AS a WHERE a.id = t.made_by),
			(SELECT json_build_object('id', a.id, 'name', a.name, 'kind', 'person', 'left', w.removed_at IS NOT NULL)
				FROM users AS a JOIN members AS w ON w.user_id = a.id AND w.workspace_id = t.workspace_id WHERE a.id = t.assignee_id),
			(SELECT json_build_object('id', a.id, 'name', a.name, 'kind', 'agent', 'left', a.archived_at IS NOT NULL) FROM agents AS a WHERE a.id = t.agent_id),
			(SELECT json_agg(json_build_object('id', l.id, 'name', l.name, 'color', l.color) ORDER BY lower(l.name)) FROM ticket_labels AS k JOIN labels AS l ON l.workspace_id = k.workspace_id AND l.id = k.label_id AND l.project_id = t.project_id
				WHERE k.workspace_id = t.workspace_id AND k.ticket_id = t.id),
			t.channel, t.thread_id::text, t.place
		FROM open AS t JOIN users AS u ON u.id = t.creator_id
		WHERE t.project_id = $2 ORDER BY t.number`, e.workspaceID, one.ID) // CollectRows reports the error
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (t ticket, err error) {
		var agent *assignee
		err = row.Scan(&t.Name, &t.ID, &t.Title, &t.Description, &t.Status, &t.Priority, &t.Creator.ID, &t.Creator.Name, &t.CreatedAt, &t.FinishedAt, &t.MadeBy,
			&t.Assignee, &agent, &t.LabelDetails, &t.Channel, &t.ThreadID, &t.Place)
		t.Mentions = names.mentions(t.Title + "\n" + t.Description)
		for _, l := range t.LabelDetails {
			t.Labels = append(t.Labels, l.Name)
		}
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

// Even different Unicode names can become the same on a case-insensitive disk.
// Channel names cannot contain a dot, so a suffix after one is unambiguous.
func channelFile(name, id string, used map[string]bool) string {
	base := safeName(name)
	key := norm.NFC.String(cases.Fold().String(strings.ToUpper(base)))
	if used[key] {
		base += "." + id
	}
	used[key] = true
	return base + ".json"
}

var device = regexp.MustCompile(`(?i)^(con|conin\$|conout\$|prn|aux|nul|com[1-9¹²³]|lpt[1-9¹²³])$`)

// safeName makes a name that every system can save. Names of files have no folders and nothing
// invisible in them already, but Windows refuses more than that.
func safeName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return '_'
		}
		return r
	}, name)
	name = strings.TrimRight(name, ". ")
	// Leave room for the parent directories, IDs and suffixes.
	const limit = 179 // one more byte for a possible leading underscore
	if len(name) > limit {
		ext := path.Ext(name)
		if len(ext) > 32 {
			ext = ""
		}
		end := limit - len(ext)
		for !utf8.RuneStart(name[end]) {
			end--
		}
		name = strings.TrimRight(name[:end], ". ") + ext
	}
	if name == "" {
		return "_"
	}
	stem, _, _ := strings.Cut(name, ".")
	if device.MatchString(strings.TrimRight(stem, " ")) {
		name = "_" + name
	}
	return name
}
