package httpapi

import (
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"workbench/internal/api"
)

func (b *browser) agentUse(workspace, month string) (use api.AgentUse) {
	b.t.Helper()
	reply := b.read("GET", workspace+"/agent-use"+month, "")
	if err := json.Unmarshal([]byte(strings.TrimPrefix(reply, "200 ")), &use); err != nil {
		b.t.Fatal(reply)
	}
	return use
}

// stretch is one start of the coding tool. Without a cost, nobody knows it. Without minutes, it isn't over.
type stretch struct {
	began   time.Time
	minutes int
	cost    any
	tokens  []int64 // input, from the cache and output. Empty if nobody knows them
}

// oldRun puts a run into the database that the ticket's creator started, as its computer would have reported it.
func (b *browser) oldRun(ticketID, agentID, computerID, state, model string, stretches ...stretch) {
	b.t.Helper()
	exec := func(sql string, args ...any) {
		b.t.Helper()
		if _, err := b.pool.Exec(b.t.Context(), sql, args...); err != nil {
			b.t.Fatal(err)
		}
	}
	id := newID()
	exec(`INSERT INTO runs (id, workspace_id, ticket_id, project_id, agent_id, starter_id, number, most_minutes, most_cost,
			state, model, computer_id, claim, asked_start, asked_count, taken_at, heard_at, ended_at)
		SELECT $2, workspace_id, id, project_id, $3, creator_id, (SELECT count(*) + 1 FROM runs WHERE ticket_id = $1), 60, 10,
			$4, $5, $6, gen_random_uuid(), 1, 1, $7, $7, CASE WHEN $4 NOT IN ('working', 'paused') THEN now() + interval '1 hour' END
		FROM tickets WHERE id = $1`, ticketID, id, agentID, state, model, computerID, stretches[0].began)
	for i, one := range stretches {
		exec(`INSERT INTO run_stretches (workspace_id, run_id, number, claim, taken_at, ended_at, reported, cost, cost_known)
			SELECT workspace_id, id, $2, gen_random_uuid(), $3::timestamptz, CASE WHEN $4::integer > 0 THEN $3::timestamptz + make_interval(mins => $4::integer) END,
				$5::double precision IS NOT NULL, coalesce($5, 0), $5 IS NOT NULL
			FROM runs WHERE id = $1`, id, i+1, one.began, one.minutes, one.cost)
		if t := one.tokens; t != nil {
			exec("UPDATE run_stretches SET tokens_in = $3, tokens_cached = $4, tokens_out = $5 WHERE run_id = $1 AND number = $2", id, i+1, t[0], t[1], t[2])
		}
	}
}

func TestWhatAgentsUsed(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcme(t)
	laptop := bo.connected(acme)
	claude, helper := bo.newAgent(acme, "Claude", laptop.id), bo.newAgent(acme, "Helper", laptop.id)
	project := acme + "/projects/" + ana.createProject(acme, "APP", strings.TrimPrefix(general, acme+"/channels/"))
	ticket := func(person *browser) string {
		return person.createTicket(project, `{"id":"`+newID()+`","title":"Secret plan"}`).Id
	}
	const layout = "2006-01"
	// The default month can change during a request. Check it against both ends.
	current := func() api.AgentUse {
		t.Helper()
		start := time.Now().UTC().Format(layout)
		use := ana.agentUse(acme, "")
		if use.Month != start && use.Month != time.Now().UTC().Format(layout) {
			t.Fatalf("unexpected default month %s", use.Month)
		}
		return use
	}
	empty := current()
	if len(empty.Months) != 1 || empty.Months[0] != empty.Month || empty.Total.Runs != 0 || empty.People == nil || len(*empty.People) != 0 {
		t.Fatalf("at the start: %+v", empty)
	}
	month, err := time.Parse(layout, empty.Month)
	if err != nil {
		t.Fatal(err)
	}
	before := month.AddDate(0, -1, 0).Format(layout)
	hers, his := ticket(ana), ticket(bo)
	// It waited for an answer, over the end of a month. Each part counts where it began, also if that is a second before.
	ana.oldRun(hers, claude.Id, laptop.id, "finished", "opus-5", stretch{month.Add(-time.Second), 10, 0.5, []int64{7, 0, 7}}, stretch{month, 20, 1.25, []int64{1000, 800, 50}})
	ana.oldRun(hers, helper.Id, laptop.id, "interrupted", "", stretch{month, 5, nil, nil})
	bo.oldRun(his, claude.Id, laptop.id, "failed", "opus-5", stretch{month, 1, 0.1, []int64{200, 0, 10}}, stretch{month, 1, nil, nil})
	bo.oldRun(ticket(bo), claude.Id, laptop.id, "working", "", stretch{month, 0, nil, nil}) // isn't over
	bo.waitingRun(ticket(bo), claude.Id)

	all := current()
	months := []string{empty.Month, before}
	if all.Month != empty.Month {
		// Midnight passed while the runs were being added. Ask for their month by name.
		months = append([]string{all.Month}, months...)
		all = ana.agentUse(acme, "?month="+empty.Month)
	}
	if all.Month != empty.Month || !slices.Equal(all.Months, months) {
		t.Errorf("month %s, months %v", all.Month, all.Months)
	}
	if want := (api.AgentUseLine{Runs: 3, UnknownCost: 2, Seconds: 27 * 60, Cost: 1_350_000_000, UnknownTokens: 2, Input: 1200, Cached: 800, Output: 60}); all.Total != want {
		t.Errorf("total: %+v", all.Total)
	}
	lines := func(list []api.AgentUseLine) string {
		text, _ := json.Marshal(list)
		return string(text)
	}
	for _, one := range []struct{ got, want string }{
		{lines(*all.People), `[{"cached":800,"cost":1250000000,"input":1000,"name":"Ana","output":50,"runs":2,"seconds":1500,"unknownCost":1,"unknownTokens":1},{"cached":0,"cost":100000000,"input":200,"name":"Bo","output":10,"runs":1,"seconds":120,"unknownCost":1,"unknownTokens":1}]`},
		{lines(all.Agents), `[{"cached":800,"cost":1350000000,"input":1200,"name":"Claude","output":60,"owner":"Bo","runs":2,"seconds":1320,"unknownCost":1,"unknownTokens":1},{"cached":0,"cost":0,"input":0,"name":"Helper","output":0,"owner":"Bo","runs":1,"seconds":300,"unknownCost":1,"unknownTokens":1}]`},
		{lines(all.Tools), `[{"cached":800,"cost":1350000000,"input":1200,"name":"claude","output":60,"runs":3,"seconds":1620,"unknownCost":2,"unknownTokens":2}]`},
		{lines(all.Models), `[{"cached":800,"cost":1350000000,"input":1200,"name":"opus-5","output":60,"runs":2,"seconds":1320,"unknownCost":1,"unknownTokens":1},{"cached":0,"cost":0,"input":0,"name":"","output":0,"runs":1,"seconds":300,"unknownCost":1,"unknownTokens":1}]`},
	} {
		if one.got != one.want {
			t.Errorf("got  %s\nwant %s", one.got, one.want)
		}
	}
	if old := ana.agentUse(acme, "?month="+before); old.Total != (api.AgentUseLine{Runs: 1, Seconds: 600, Cost: 500_000_000, Input: 7, Output: 7}) {
		t.Errorf("the month before: %+v", old.Total)
	}
	ana.expect("GET", acme+"/agent-use?month=12-2026", "", 400, "must look like 2026-12")
}

func TestWhoSeesWhatAgentsUsed(t *testing.T) {
	t.Parallel()
	ana, bo, acme, _ := twoInAcme(t)
	people := ana.members(acme)
	laptop := bo.connected(acme)
	claude := bo.newAgent(acme, "Claude", laptop.id)
	// Bo's private project. Ana owns the workspace, but can't open it.
	private := bo.newChannel(acme, `{"name":"hush","private":true}`).Id
	project := acme + "/projects/" + bo.createProject(acme, "HUSH", private)
	ticket := bo.createTicket(project, `{"id":"`+newID()+`","title":"Secret plan"}`).Id
	ana.expect("GET", acme+"/tickets/"+ticket, "", 404, "")
	// Use a completed month. The current month is always listed as well.
	today := time.Now().UTC()
	now := time.Date(today.Year(), today.Month()-1, 15, 12, 0, 0, 0, time.UTC)
	month := "?month=" + now.Format("2006-01")
	bo.oldRun(ticket, claude.Id, laptop.id, "finished", "opus-5", stretch{now, 10, 2, []int64{300, 200, 30}})

	// She sees that he used something, and nothing about for what.
	reply := ana.read("GET", acme+"/agent-use"+month, "")
	if !strings.Contains(reply, `"cost":2000000000,"input":300,"name":"Bo"`) {
		t.Error(reply)
	}
	for _, secret := range []string{"hush", "HUSH", "Secret", ticket, private, strings.TrimPrefix(project, acme+"/projects/")} {
		if strings.Contains(reply, secret) {
			t.Errorf("%q is in %s", secret, reply)
		}
	}

	// A member sees only their own, also of their own agent, and not who else there is.
	cy := ana.another()
	cy.expect("POST", "/api/v1/accounts", `{"name":"Cy","email":"cy@example.com","password":"correct horse battery","invitation":"`+ana.invite(acme).Code+`"}`, 201, "")
	general := ana.createChannel(acme, "open")
	open := acme + "/projects/" + ana.createProject(acme, "OPEN", general)
	hers := ana.createTicket(open, `{"id":"`+newID()+`","title":"Hers"}`).Id
	ana.oldRun(hers, claude.Id, laptop.id, "finished", "opus-5", stretch{now.AddDate(0, -2, 0), 1, 1, nil}, stretch{now, 1, 1, []int64{5, 0, 1}})
	seen := func(person *browser) (runs int64, months int, people bool) {
		use := person.agentUse(acme, month)
		return use.Total.Runs, len(use.Months), use.People != nil
	}
	check := func(who string, person *browser, runs int64, months int, people bool) {
		t.Helper()
		if input := map[int64]int64{0: 0, 1: 300, 2: 305}[runs]; person.agentUse(acme, month).Total.Input != input {
			t.Errorf("%s doesn't see %d tokens", who, input)
		}
		if gotRuns, gotMonths, gotPeople := seen(person); gotRuns != runs || gotMonths != months || gotPeople != people {
			t.Errorf("%s sees %d runs, %d months, people %v", who, gotRuns, gotMonths, gotPeople)
		}
	}
	// All at once, so nobody gets the answer of someone else.
	var together sync.WaitGroup
	for range 10 {
		together.Go(func() { check("Ana", ana, 2, 3, true) })
		together.Go(func() { check("Bo", bo, 1, 2, false) })
		together.Go(func() { check("Cy", cy, 0, 1, false) })
	}
	together.Wait()

	// The role counts at the moment of the question.
	bo.exec("UPDATE members SET role = 'owner' WHERE user_id = '" + people["Bo"].Id + "'")
	check("Bo as an owner", bo, 2, 3, true)
	bo.exec("UPDATE members SET role = 'member' WHERE user_id = '" + people["Bo"].Id + "'")
	check("Bo as a member again", bo, 1, 2, false)

	// Nobody else sees anything: someone in another workspace, someone signed out, someone removed.
	other := "/api/v1/workspaces/" + ana.createWorkspace("Other")
	dee := ana.another()
	dee.expect("GET", acme+"/agent-use", "", 401, "")
	dee.expect("POST", "/api/v1/accounts", `{"name":"Dee","email":"dee@example.com","password":"correct horse battery","invitation":"`+ana.invite(other).Code+`"}`, 201, "")
	dee.expect("GET", acme+"/agent-use", "", 404, "")
	if use := ana.agentUse(other, ""); use.Total.Runs != 0 || len(use.Months) != 1 || len(*use.People) != 0 || len(use.Agents) != 0 {
		t.Errorf("another workspace: %+v", use)
	}
	ana.expect("DELETE", acme+"/members/"+people["Bo"].Id, "", 204, "")
	bo.expect("GET", acme+"/agent-use", "", 404, "")
	left := ana.agentUse(acme, month)
	for _, line := range append(*left.People, left.Agents...) {
		if gone := line.Gone != nil && *line.Gone; gone != (line.Name != "Ana") {
			t.Errorf("after Bo left: %+v", line)
		}
	}
	if left.Total.Runs != 2 {
		t.Errorf("after Bo left: %+v", left.Total)
	}
}
