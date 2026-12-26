package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"workbench/internal/accounts"
	"workbench/internal/computers"
	"workbench/internal/database"
	"workbench/internal/dbtest"
	"workbench/internal/events"
	"workbench/internal/files"
	"workbench/internal/runs"
	"workbench/internal/tickets"
	"workbench/internal/workspaces"
)

// Each task has one old row in its own table. The run needs a ticket and an agent.
// The workspace due for erasure is separate so it cannot hide another task's failure.
const hourlySetup = `
INSERT INTO users (name,email,password_hash) VALUES ('Ana','ana@example.com','');
INSERT INTO workspaces (name) VALUES ('Acme');
INSERT INTO members (workspace_id,user_id,role) SELECT w.id,u.id,'owner' FROM workspaces w, users u;
INSERT INTO computers (workspace_id,user_id,name,system,version,key_hash)
 SELECT workspace_id,user_id,'Desk','linux','1','' FROM members;
INSERT INTO agents (id,workspace_id,owner_id,computer_id,name,instructions)
 SELECT uuidv7(),workspace_id,user_id,id,'Helper','' FROM computers;
INSERT INTO channels (workspace_id,name) SELECT workspace_id,'general' FROM members;
INSERT INTO projects (id,workspace_id,name,prefix,home_channel_id)
 SELECT uuidv7(),workspace_id,'App','APP',id FROM channels;
INSERT INTO messages (id,workspace_id,channel_id,author_id,number,text)
 SELECT uuidv7(),workspace_id,id,user_id,1,'Fix it' FROM channels JOIN members USING (workspace_id);
INSERT INTO tickets (id,workspace_id,project_id,number,title,description,creator_id,thread_id,place)
 SELECT uuidv7(),workspace_id,p.id,1,'Fix it','',m.author_id,m.id,'nnnnaaaa' FROM projects p JOIN messages m USING (workspace_id);
INSERT INTO runs (workspace_id,ticket_id,project_id,number,agent_id,starter_id,state,most_minutes,most_cost,ended_at)
 SELECT workspace_id,t.id,t.project_id,1,a.id,t.creator_id,'stopped',10,1,now()-interval '91 days'
 FROM tickets t JOIN agents a USING (workspace_id);`

const oldRows = `
INSERT INTO sign_in_attempts (key,attempts,last_attempt) VALUES ('old',1,now()-interval '2 hours');
INSERT INTO invitations (workspace_id,created_by,code_hash,expires_at) SELECT workspace_id,user_id,'',now()-interval '1 day' FROM members;
INSERT INTO pairings (name,system,version,code_hash,key_hash,expires_at) VALUES ('Desk','linux','1','','',now()-interval '2 hours');
INSERT INTO events (workspace_id,number,kind,created_at) SELECT workspace_id,1,'message_sent',now()-interval '8 days' FROM members;
INSERT INTO files (workspace_id,uploader_id,name,size,created_at) SELECT workspace_id,user_id,'unfinished',0,now()-interval '2 days' FROM members;
INSERT INTO run_log (workspace_id,run_id,number,happened_at,kind) SELECT workspace_id,id,1,ended_at,'note' FROM runs;
INSERT INTO inbox_items (workspace_id,user_id,kind,done_at) SELECT workspace_id,user_id,'note',now()-interval '31 days' FROM members;
INSERT INTO workspaces (name,deleted_at,deleted_by) SELECT 'Old',now()-interval '31 days',id FROM users;`

func TestHourlyTasksRetry(t *testing.T) {
	address := dbtest.Ready(t, database.Migrate)
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	pool, err := database.Open(ctx, dbtest.Pooled(address))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	folder, err := files.OpenFolder(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	log, people := events.New(pool), accounts.New(pool, false)
	defer log.Stop()
	defer people.StopMail()
	tasks := hourlyTasks(pool, people, workspaces.New(pool, log), computers.New(pool, log, people), log, files.New(pool, folder, 1000), runs.New(pool, log, tickets.Rights{}))
	tables := []string{"sign_in_attempts", "invitations", "pairings", "events", "files", "run_log", "inbox_items", "workspaces WHERE deleted_at IS NOT NULL"}
	if len(tasks) != len(tables) {
		t.Fatal("each hourly task needs an old row")
	}
	if _, err := pool.Exec(ctx, hourlySetup); err != nil {
		t.Fatal(err)
	}

	var output bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&output, nil)))
	defer slog.SetDefault(previous)
	for failed, table := range tables {
		t.Run(table, func(t *testing.T) {
			if _, err := pool.Exec(ctx, oldRows); err != nil {
				t.Fatal(err)
			}
			output.Reset()
			tries := make([]int, len(tasks))
			var checks []func(context.Context) error
			for i, task := range tasks {
				checks = append(checks, func(ctx context.Context) error {
					tries[i]++
					if i == failed && tries[i] <= 2 {
						return errors.New("failed " + table)
					}
					return task(ctx)
				})
			}
			round := make(chan struct{}, 1)
			checks = append(checks, func(context.Context) error { round <- struct{}{}; return nil })
			hours := make(chan time.Time, 1)
			running, stop := context.WithCancel(ctx)
			done := make(chan struct{})
			go func() { defer close(done); runCleanUps(running, hours, checks) }()
			defer func() { stop(); <-done }()
			for n := 1; n <= 3; n++ {
				if n > 1 {
					hours <- time.Now().Add(time.Duration(n-1) * time.Hour)
				}
				select {
				case <-round:
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
				if strings.Count(output.String(), "failed "+table) != min(n, 2) || strings.Count(output.String(), "msg=") != min(n, 2) {
					t.Fatalf("round %d: %s", n, output.String())
				}
				for i, from := range tables {
					if tries[i] != n {
						t.Fatalf("%s ran %d times by round %d", from, tries[i], n)
					}
					var left bool
					if err := pool.QueryRow(ctx, "SELECT EXISTS (SELECT FROM "+from+")").Scan(&left); err != nil {
						t.Fatal(err)
					}
					if left != (i == failed && n < 3) {
						t.Fatalf("round %d: %s row left = %v", n, from, left)
					}
				}
			}
		})
	}
}
