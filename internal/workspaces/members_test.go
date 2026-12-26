package workspaces

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/events"
)

func TestMembersAreListed(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana, bo, cy, dee := addUser(t, pool, "ana"), addUser(t, pool, "Bo"), addUser(t, pool, "cy"), addUser(t, pool, "dee")
	acme := create(t, service, ana, "Acme")
	create(t, service, dee, "Other")
	addMember(t, pool, acme.ID, cy)
	addMember(t, pool, acme.ID, bo)

	list, err := service.Members(t.Context(), acme.ID)
	if err != nil || len(list) != 3 {
		t.Fatalf("%+v %v", list, err)
	}
	for i, want := range []Person{{ID: ana, Name: "ana", Role: Owner}, {ID: bo, Name: "Bo", Role: Member}, {ID: cy, Name: "cy", Role: Member}} {
		if age := time.Since(list[i].JoinedAt); age < -time.Minute || age > time.Minute {
			t.Errorf("%s joined %v ago", list[i].Name, age)
		}
		want.JoinedAt = list[i].JoinedAt
		if list[i] != want {
			t.Errorf("%d: %+v, want %+v", i, list[i], want)
		}
	}
	if err := service.Remove(t.Context(), acme, ana, bo); err != nil {
		t.Fatal(err)
	}
	if got := roles(t, service, acme); got != "ana:owner cy:member" {
		t.Errorf("after removing Bo: %s", got)
	}
}

func TestOwnersChangeRoles(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana, bo := addUser(t, pool, "ana"), addUser(t, pool, "bo")
	acme := create(t, service, ana, "Acme")
	addMember(t, pool, acme.ID, bo)

	for _, role := range []Role{Owner, Member} {
		got, err := service.ChangeRole(t.Context(), acme, ana, bo, role)
		if err != nil || got.ID != bo || got.Name != "bo" || got.Role != role || got.JoinedAt.IsZero() {
			t.Errorf("%+v %v, want %s", got, err, role)
		}
		if seen, err := service.Access(t.Context(), acme.ID, bo); err != nil || seen.Role != role {
			t.Errorf("Bo's own role: %+v %v, want %s", seen, err, role)
		}
	}
	for _, role := range []Role{"", "admin", "Owner"} {
		if _, err := service.ChangeRole(t.Context(), acme, ana, bo, role); !errors.Is(err, ErrInvalidRole) {
			t.Errorf("role %q: err=%v", role, err)
		}
	}
	for _, id := range []string{nobody, "not an ID", ""} {
		if _, err := service.ChangeRole(t.Context(), acme, ana, id, Owner); !errors.Is(err, ErrNoSuchMember) {
			t.Errorf("person %q: err=%v", id, err)
		}
	}
	if got := roles(t, service, acme); got != "ana:owner bo:member" {
		t.Errorf("a refused change did something: %s", got)
	}
}

// The same ID can be written in capitals. Removing must not say "done" without doing it.
func TestIDsInCapitals(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana, bo := addUser(t, pool, "ana"), addUser(t, pool, "bo")
	acme := create(t, service, ana, "Acme")
	addMember(t, pool, acme.ID, bo)
	if _, err := service.ChangeRole(t.Context(), acme, ana, strings.ToUpper(bo), Owner); err != nil {
		t.Error(err)
	}
	if err := service.Remove(t.Context(), acme, ana, strings.ToUpper(bo)); err != nil {
		t.Error(err)
	}
	if got := roles(t, service, acme); got != "ana:owner" {
		t.Error(got)
	}
}

func TestOnlyOwnersChangeMembers(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana, bo, cy, dee := addUser(t, pool, "ana"), addUser(t, pool, "bo"), addUser(t, pool, "cy"), addUser(t, pool, "dee")
	acme, other := create(t, service, ana, "Acme"), create(t, service, dee, "Other")
	addMember(t, pool, acme.ID, bo)
	addMember(t, pool, acme.ID, cy)

	// acme says "owner", as if the person lost that role just after the access check.
	for name, try := range map[string]struct {
		who  string
		want error
	}{"a member": {bo, ErrOwnersOnly}, "an outsider": {dee, ErrNotFound}} {
		for _, target := range []string{ana, cy, try.who} {
			if _, err := service.ChangeRole(t.Context(), acme, try.who, target, Owner); !errors.Is(err, try.want) {
				t.Errorf("%s changes a role: err=%v", name, err)
			}
			if target == try.who {
				continue // leaving is up to everyone, see TestMembersLeave
			}
			if err := service.Remove(t.Context(), acme, try.who, target); !errors.Is(err, try.want) {
				t.Errorf("%s removes someone: err=%v", name, err)
			}
		}
	}
	// The owner of another workspace reaches only their own.
	if _, err := service.ChangeRole(t.Context(), other, dee, bo, Owner); !errors.Is(err, ErrNoSuchMember) {
		t.Errorf("err=%v", err)
	}
	if err := service.Remove(t.Context(), other, dee, bo); err != nil {
		t.Errorf("err=%v", err)
	}
	if got := roles(t, service, acme); got != "ana:owner bo:member cy:member" {
		t.Errorf("something changed: %s", got)
	}
}

// Bo belongs to two workspaces. What happens to him in one must not touch the other.
func TestOtherWorkspacesStayTheSame(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana, bo := addUser(t, pool, "ana"), addUser(t, pool, "bo")
	acme, other := create(t, service, ana, "Acme"), create(t, service, ana, "Other")
	for _, workspace := range []Workspace{acme, other} {
		_, code := invite(t, service, workspace, ana)
		if _, err := service.Join(t.Context(), code, bo); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := service.ChangeRole(t.Context(), acme, ana, bo, Owner); err != nil {
		t.Fatal(err)
	}
	if got := roles(t, service, other); got != "ana:owner bo:member" {
		t.Errorf("after a new role in Acme: %s", got)
	}
	if err := service.Remove(t.Context(), acme, ana, bo); err != nil {
		t.Fatal(err)
	}
	if got := roles(t, service, other); got != "ana:owner bo:member" {
		t.Errorf("after a removal from Acme: %s", got)
	}
	if got := joinedChannels(t, pool, bo); !slices.Equal(got, []string{"general"}) {
		t.Errorf("Bo is in %v, want only general of the other workspace", got)
	}
}

// Leaving is the same as being removed. So it also ends the links, because the person may have one.
func TestMembersLeave(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana, bo, dee := addUser(t, pool, "ana"), addUser(t, pool, "bo"), addUser(t, pool, "dee")
	acme := create(t, service, ana, "Acme")
	_, old := invite(t, service, acme, ana)
	if _, err := service.Join(t.Context(), old, bo); err != nil {
		t.Fatal(err)
	}
	if err := service.Remove(t.Context(), acme, dee, dee); !errors.Is(err, ErrNotFound) {
		t.Errorf("an outsider leaves: err=%v", err)
	}
	// The ID in the address can be in capitals. It's still the same person.
	if err := service.Remove(t.Context(), acme, bo, strings.ToUpper(bo)); err != nil {
		t.Fatal(err)
	}
	if got := roles(t, service, acme); got != "ana:owner" {
		t.Error(got)
	}
	if got := joinedChannels(t, pool, bo); len(got) != 0 {
		t.Errorf("Bo is still in %v", got)
	}
	if err := service.Remove(t.Context(), acme, bo, bo); !errors.Is(err, ErrNotFound) {
		t.Errorf("Bo leaves again: err=%v", err)
	}
	if _, err := service.Join(t.Context(), old, bo); !errors.Is(err, ErrInvitationEnded) {
		t.Errorf("Bo comes back with the old link: err=%v", err)
	}
	_, code := invite(t, service, acme, ana)
	if _, err := service.Join(t.Context(), code, bo); err != nil {
		t.Errorf("Bo comes back with a new link: %v", err)
	}
}

// Bo leaves while Ana does something with him. Whoever is first, he is gone and Ana still owns Acme.
func TestLeavingAtTheSameMoment(t *testing.T) {
	t.Parallel()
	for name, try := range map[string]struct {
		other   func(ctx context.Context, s *Service, acme Workspace, ana, bo string) error
		refusal error // what Ana may hear
	}{
		"she makes him an owner": {func(ctx context.Context, s *Service, acme Workspace, ana, bo string) error {
			_, err := s.ChangeRole(ctx, acme, ana, bo, Owner)
			return err
		}, ErrNoSuchMember},
		"she removes him": {func(ctx context.Context, s *Service, acme Workspace, ana, bo string) error {
			return s.Remove(ctx, acme, ana, bo)
		}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			service, pool := newService(t)
			ana, bo := addUser(t, pool, "ana"), addUser(t, pool, "bo")
			acme := create(t, service, ana, "Acme")
			addMember(t, pool, acme.ID, bo)

			gate, err := pool.Begin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer gate.Rollback(context.Background())
			if _, err := gate.Exec(t.Context(), "SELECT 1 FROM members FOR UPDATE"); err != nil {
				t.Fatal(err)
			}
			left, others := make(chan error, 1), make(chan error, 1)
			go func() { left <- service.Remove(t.Context(), acme, bo, bo) }()
			go func() { others <- try.other(t.Context(), service, acme, ana, bo) }()
			waitForLocks(t, pool, 2)
			if err := gate.Commit(t.Context()); err != nil {
				t.Fatal(err)
			}
			if err := <-left; err != nil && !errors.Is(err, ErrNotFound) { // she was first
				t.Errorf("Bo leaves: %v", err)
			}
			if err := <-others; err != nil && !errors.Is(err, try.refusal) {
				t.Errorf("Ana: %v", err)
			}
			if got := roles(t, service, acme); got != "ana:owner" {
				t.Error(got)
			}
		})
	}
}

func TestTheLastOwnerStays(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana, bo := addUser(t, pool, "ana"), addUser(t, pool, "bo")
	acme := create(t, service, ana, "Acme")
	addMember(t, pool, acme.ID, bo)

	if _, err := service.ChangeRole(t.Context(), acme, ana, ana, Member); !errors.Is(err, ErrLastOwner) {
		t.Errorf("step down: err=%v", err)
	}
	if err := service.Remove(t.Context(), acme, ana, ana); !errors.Is(err, ErrLastOwner) {
		t.Errorf("leave: err=%v", err)
	}
	if _, err := service.ChangeRole(t.Context(), acme, ana, ana, Owner); err != nil {
		t.Errorf("staying an owner is fine: %v", err)
	}
	if got := roles(t, service, acme); got != "ana:owner bo:member" {
		t.Fatal(got)
	}
	if _, err := service.ChangeRole(t.Context(), acme, ana, bo, Owner); err != nil {
		t.Fatal(err)
	}
	if err := service.Remove(t.Context(), acme, ana, ana); err != nil {
		t.Errorf("Bo is an owner too, so Ana may leave: %v", err)
	}
	// Ana was an owner once. That must not count now.
	if err := service.Remove(t.Context(), acme, bo, bo); !errors.Is(err, ErrLastOwner) {
		t.Errorf("err=%v", err)
	}
	if got := roles(t, service, acme); got != "bo:owner" {
		t.Error(got)
	}
}

// Two owners press a button at the same moment. Whatever they do, exactly one succeeds
// and an owner is left.
func TestTwoOwnersAtTheSameMoment(t *testing.T) {
	t.Parallel()
	demote := func(ctx context.Context, s *Service, acme Workspace, who, target string) error {
		_, err := s.ChangeRole(ctx, acme, who, target, Member)
		return err
	}
	remove := func(ctx context.Context, s *Service, acme Workspace, who, target string) error {
		return s.Remove(ctx, acme, who, target)
	}
	type action = func(ctx context.Context, s *Service, acme Workspace, who, target string) error
	for name, try := range map[string]struct {
		first, second action
		themselves    bool
		refusals      []error
	}{
		"both step down":              {demote, demote, true, []error{ErrLastOwner}},
		"both leave":                  {remove, remove, true, []error{ErrLastOwner}},
		"one steps down, one leaves":  {demote, remove, true, []error{ErrLastOwner}},
		"they demote each other":      {demote, demote, false, []error{ErrOwnersOnly}},
		"they remove each other":      {remove, remove, false, []error{ErrNotFound}},
		"one demotes and one removes": {demote, remove, false, []error{ErrOwnersOnly, ErrNotFound}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			service, pool := newService(t)
			ana, bo := addUser(t, pool, "ana"), addUser(t, pool, "bo")
			acme := create(t, service, ana, "Acme")
			addMember(t, pool, acme.ID, bo)
			if _, err := service.ChangeRole(t.Context(), acme, ana, bo, Owner); err != nil {
				t.Fatal(err)
			}
			anasTarget, bosTarget := bo, ana
			if try.themselves {
				anasTarget, bosTarget = ana, bo
			}

			// Hold both back until both have started.
			gate, err := pool.Begin(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			defer gate.Rollback(context.Background())
			if _, err := gate.Exec(t.Context(), "SELECT 1 FROM members FOR UPDATE"); err != nil {
				t.Fatal(err)
			}
			results := make(chan error, 2)
			go func() { results <- try.first(t.Context(), service, acme, ana, anasTarget) }()
			go func() { results <- try.second(t.Context(), service, acme, bo, bosTarget) }()
			waitForLocks(t, pool, 2)
			if err := gate.Commit(t.Context()); err != nil {
				t.Fatal(err)
			}

			var refused []error
			for range 2 {
				if err := <-results; err != nil {
					refused = append(refused, err)
				}
			}
			expected := len(refused) == 1 && slices.ContainsFunc(try.refusals, func(want error) bool { return errors.Is(refused[0], want) })
			if !expected {
				t.Errorf("refused: %v, want one of %v", refused, try.refusals)
			}
			var owners int
			if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM members WHERE role = 'owner' AND removed_at IS NULL").Scan(&owners); err != nil || owners != 1 {
				t.Errorf("%d owners left (%v)", owners, err)
			}
		})
	}
}

func TestRemovedPeopleComeBackAsPlainMembers(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana, bo := addUser(t, pool, "ana"), addUser(t, pool, "bo")
	acme := create(t, service, ana, "Acme")
	_, old := invite(t, service, acme, ana)
	if _, err := service.Join(t.Context(), old, bo); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ChangeRole(t.Context(), acme, ana, bo, Owner); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `WITH app AS (INSERT INTO channels (workspace_id, name) VALUES ($1, 'app') RETURNING id)
		INSERT INTO channel_members (workspace_id, channel_id, user_id) SELECT $1, id, $2 FROM app`, acme.ID, bo); err != nil {
		t.Fatal(err)
	}
	for range 2 { // the second time there is nobody left to remove
		if err := service.Remove(t.Context(), acme, ana, bo); err != nil {
			t.Fatal(err)
		}
	}
	if got := joinedChannels(t, pool, bo); len(got) != 0 {
		t.Errorf("a removed person is still in %v", got)
	}
	if _, err := service.Access(t.Context(), acme.ID, bo); !errors.Is(err, ErrNotFound) {
		t.Errorf("err=%v, want ErrNotFound", err)
	}
	if _, err := service.Join(t.Context(), old, bo); !errors.Is(err, ErrInvitationEnded) {
		t.Errorf("the old link let Bo back in: err=%v", err)
	}
	if _, err := pool.Exec(t.Context(), "UPDATE members SET joined_at = now() - interval '1 year'"); err != nil {
		t.Fatal(err)
	}
	_, fresh := invite(t, service, acme, ana)
	if got, err := service.Join(t.Context(), fresh, bo); err != nil || got.Role != Member {
		t.Errorf("%+v %v, want a plain member", got, err)
	}
	if list, err := service.Members(t.Context(), acme.ID); err != nil || len(list) != 2 || time.Since(list[1].JoinedAt) > time.Hour {
		t.Errorf("%+v %v, want a new joining date for Bo", list, err)
	}
	if got := joinedChannels(t, pool, bo); !slices.Equal(got, []string{"general"}) {
		t.Errorf("back in %v, want only general", got)
	}
}

// A removal has begun, but waits because someone else is changing Bo's line. An owner makes a
// link in the meantime. It is older than the removal, so it must not let Bo back in.
func TestALinkMadeDuringARemovalIsTooOld(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana, bo, cy := addUser(t, pool, "ana"), addUser(t, pool, "bo"), addUser(t, pool, "cy")
	acme := create(t, service, ana, "Acme")
	addMember(t, pool, acme.ID, bo)
	addMember(t, pool, acme.ID, cy)
	if _, err := service.ChangeRole(t.Context(), acme, ana, cy, Owner); err != nil {
		t.Fatal(err)
	}
	gate := hold(t, pool, "SELECT 1 FROM members WHERE user_id = $1 FOR UPDATE", bo)
	removed := make(chan error, 1)
	go func() { removed <- service.Remove(t.Context(), acme, ana, bo) }()
	waitForLock(t, pool, removed)
	_, code := invite(t, service, acme, cy) // the removal hasn't come to Cy's line yet
	if err := gate.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-removed; err != nil {
		t.Fatal(err)
	}
	for _, person := range []string{bo, addUser(t, pool, "bo-again")} {
		if _, err := service.Join(t.Context(), code, person); !errors.Is(err, ErrInvitationEnded) {
			t.Errorf("err=%v, want ErrInvitationEnded", err)
		}
	}
}

// Bo asks for a link while he is being removed. He must wait, and then get nothing.
func TestARemovedOwnerCannotInviteThemselves(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana, bo := addUser(t, pool, "ana"), addUser(t, pool, "bo")
	acme := create(t, service, ana, "Acme")
	addMember(t, pool, acme.ID, bo)
	if _, err := service.ChangeRole(t.Context(), acme, ana, bo, Owner); err != nil {
		t.Fatal(err)
	}
	// Whoever holds the counter makes the removal wait at its very end.
	gate := hold(t, pool, "SELECT 1 FROM workspaces WHERE id = $1 FOR UPDATE", acme.ID)
	removed, invited := make(chan error, 1), make(chan error, 1)
	go func() { removed <- service.Remove(t.Context(), acme, ana, bo) }()
	waitForLocks(t, pool, 1)
	go func() {
		_, _, err := service.Invite(t.Context(), acme, bo, "")
		invited <- err
	}()
	select {
	case err := <-invited:
		t.Fatalf("Bo didn't wait for the removal: err=%v", err)
	case <-time.After(300 * time.Millisecond):
	}
	if err := gate.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-removed; err != nil {
		t.Fatal(err)
	}
	if err := <-invited; !errors.Is(err, ErrNotFound) {
		t.Errorf("err=%v, want ErrNotFound", err)
	}
}

// A link that an owner makes just after a removal, but asked for during it, must still work.
func TestALinkThatWaitedForARemovalWorks(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana, bo := addUser(t, pool, "ana"), addUser(t, pool, "bo")
	acme := create(t, service, ana, "Acme")
	addMember(t, pool, acme.ID, bo)
	gate := hold(t, pool, "SELECT 1 FROM members WHERE user_id = $1 FOR UPDATE", bo)
	removed, invited := make(chan error, 1), make(chan string, 1)
	go func() { removed <- service.Remove(t.Context(), acme, ana, bo) }()
	waitForLocks(t, pool, 1)
	go func() {
		_, code, _ := service.Invite(t.Context(), acme, ana, "")
		invited <- code
	}()
	waitForLocks(t, pool, 2)
	if err := gate.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-removed; err != nil {
		t.Fatal(err)
	}
	if _, err := service.Join(t.Context(), <-invited, bo); err != nil {
		t.Error(err)
	}
}

// Two changes to the members lock everyone, so both must do it in the same order. Bo's ID is
// the lowest, although his line was written last.
func TestMembersAreLockedInOrder(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	bo, ana := addUser(t, pool, "bo"), addUser(t, pool, "ana")
	acme := create(t, service, ana, "Acme")
	addMember(t, pool, acme.ID, bo)
	gate := hold(t, pool, "SELECT 1 FROM members WHERE user_id = $1 FOR UPDATE", bo)
	changed := make(chan error, 1)
	go func() {
		_, err := service.ChangeRole(t.Context(), acme, ana, bo, Owner)
		changed <- err
	}()
	waitForLock(t, pool, changed)
	// It waits for Bo, so it must not hold Ana yet.
	if _, err := pool.Exec(t.Context(), "SELECT 1 FROM members WHERE user_id = $1 FOR UPDATE NOWAIT", ana); err != nil {
		t.Errorf("Ana was locked before Bo: %v", err)
	}
	if err := gate.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-changed; err != nil {
		t.Fatal(err)
	}
}

// Someone's message already has its number when an owner removes them. The message needs the
// person's line, and the removal needs the next number, so with the wrong lock both wait forever.
func TestRemovingSomeoneWhoIsSending(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana, bo := addUser(t, pool, "ana"), addUser(t, pool, "bo")
	acme := create(t, service, ana, "Acme")
	addMember(t, pool, acme.ID, bo)

	sending, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer sending.Rollback(context.Background())
	number, err := events.Record(t.Context(), sending, acme.ID, events.Event{Kind: events.MessageSent})
	if err != nil {
		t.Fatal(err)
	}
	removed := make(chan error, 1)
	go func() { removed <- service.Remove(t.Context(), acme, ana, bo) }()
	waitForLock(t, pool, removed)
	if _, err := sending.Exec(t.Context(), `INSERT INTO messages (workspace_id, id, channel_id, author_id, number, text)
		SELECT $1, uuidv7(), id, $2, $3, 'Hi' FROM channels`, acme.ID, bo, number); err != nil {
		t.Fatalf("the message and the removal wait for each other: %v", err)
	}
	if err := sending.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-removed; err != nil {
		t.Fatal(err)
	}
}

func TestMemberChangesAreAnnounced(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana, bo, cy, dee := addUser(t, pool, "ana"), addUser(t, pool, "bo"), addUser(t, pool, "cy"), addUser(t, pool, "dee")
	acme := create(t, service, ana, "Acme")
	_, code := invite(t, service, acme, ana)
	signals, done := service.log.Subscribe(acme.ID)
	defer done()

	refused := errors.New("refused")
	as := func(user string, end error) func() error {
		return func() error {
			return service.JoinDuring(code, func(join JoinFunc) error {
				err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
					return errors.Join(join(t.Context(), tx, user), end)
				})
				if len(signals) > 0 {
					t.Error("told before the step around it was done")
				}
				return err
			})
		}
	}
	join := func(user string) func() error {
		return func() error { _, err := service.Join(t.Context(), code, user); return err }
	}
	role := func(role Role) func() error {
		return func() error { _, err := service.ChangeRole(t.Context(), acme, ana, bo, role); return err }
	}
	remove := func() error { return service.Remove(t.Context(), acme, ana, bo) }
	for _, step := range []struct {
		name    string
		do      func() error
		changes bool
		err     error
	}{
		{"Bo joins", join(bo), true, nil},
		{"Bo joins again", join(bo), false, nil},
		{"Cy joins with a new account", as(cy, nil), true, nil},
		{"Dee's account isn't saved", as(dee, refused), false, refused},
		{"Bo becomes an owner", role(Owner), true, nil},
		{"Bo stays an owner", role(Owner), false, nil},
		{"Bo is removed", remove, true, nil},
		{"Bo is removed again", remove, false, nil},
	} {
		before, err := service.log.Last(t.Context(), acme.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := step.do(); !errors.Is(err, step.err) {
			t.Fatalf("%s: %v", step.name, err)
		}
		list, err := service.log.After(t.Context(), acme.ID, before)
		if err != nil {
			t.Fatal(err)
		}
		told := len(signals) > 0
		if told {
			<-signals
		}
		if !step.changes {
			if len(list) != 0 {
				t.Errorf("%s: nothing changed, but %+v", step.name, list)
			}
			continue
		}
		if step.name == "Bo is removed" { // the first change is only for him, if he comes back
			if len(list) != 2 || list[0].Kind != events.ChannelsChanged || list[0].PersonID != bo || list[0].ChannelID != "" {
				t.Fatalf("%s: %+v", step.name, list)
			}
			list = list[1:]
		}
		if strings.Contains(step.name, " joins") { // the line in #general that says so
			if len(list) != 2 || list[1].Kind != events.MessageSent {
				t.Fatalf("%s: %+v", step.name, list)
			}
			list = list[:1]
		}
		if len(list) != 1 || list[0].Kind != events.MembersChanged || !told {
			t.Errorf("%s: %+v, told=%v", step.name, list, told)
		}
	}
}

// Bo's computer goes offline while Ana removes him. That first locks the computer and then takes the
// workspace's counter. So the removal must not hold the counter while it waits for the computer, or
// each would wait for the other forever. The same goes for a code that he entered.
func TestRemovingWaitsWithoutTheCounter(t *testing.T) {
	t.Parallel()
	for table, sql := range map[string]string{
		"computers": "INSERT INTO computers (workspace_id, user_id, name, system, version, key_hash) VALUES ($1, $2, 'laptop', '-', '-', 'k')",
		"pairings": `INSERT INTO pairings (workspace_id, user_id, email, code_hash, key_hash, name, system, version, expires_at)
			VALUES ($1, $2, 'bo@example.com', 'c', 'k', 'laptop', '-', '-', now() + interval '1 hour')`,
	} {
		t.Run(table, func(t *testing.T) {
			t.Parallel()
			service, pool := newService(t)
			ana, bo := addUser(t, pool, "ana"), addUser(t, pool, "bo")
			acme, err := service.Create(t.Context(), ana, "Acme")
			if err != nil {
				t.Fatal(err)
			}
			addMember(t, pool, acme.ID, bo)
			if _, err := pool.Exec(t.Context(), sql, acme.ID, bo); err != nil {
				t.Fatal(err)
			}
			busy := hold(t, pool, "SELECT 1 FROM "+table+" WHERE user_id = $1 FOR UPDATE", bo)
			removed := make(chan error, 1)
			go func() { removed <- service.Remove(t.Context(), acme, ana, bo) }()
			waitForLocks(t, pool, 1)
			if _, err := pool.Exec(t.Context(), "SELECT 1 FROM workspaces WHERE id = $1 FOR UPDATE NOWAIT", acme.ID); err != nil {
				t.Errorf("it already holds the counter: %v", err)
			}
			if err := errors.Join(busy.Commit(t.Context()), <-removed); err != nil {
				t.Error(err)
			}
		})
	}
}

// hold keeps something locked until the result is committed.
func hold(t *testing.T, pool *pgxpool.Pool, sql, id string) pgx.Tx {
	t.Helper()
	gate, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { gate.Rollback(context.Background()) })
	if _, err := gate.Exec(t.Context(), sql, id); err != nil {
		t.Fatal(err)
	}
	return gate
}

// roles describes the members, such as "ana:owner bo:member".
func roles(t *testing.T, service *Service, workspace Workspace) (all string) {
	t.Helper()
	list, err := service.Members(t.Context(), workspace.ID)
	if err != nil {
		t.Fatal(err)
	}
	for i, person := range list {
		if i > 0 {
			all += " "
		}
		all += person.Name + ":" + string(person.Role)
	}
	return all
}

func joinedChannels(t *testing.T, pool *pgxpool.Pool, user string) []string {
	t.Helper()
	rows, _ := pool.Query(t.Context(), "SELECT c.name FROM channel_members AS m JOIN channels AS c ON c.id = m.channel_id WHERE m.user_id = $1", user)
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return names
}

// waitForLocks returns once this many things in the test's database wait for their turn.
func waitForLocks(t *testing.T, pool *pgxpool.Pool, want int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	for start := time.Now(); ; time.Sleep(10 * time.Millisecond) {
		var waiting int
		err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting)
		if err != nil {
			t.Fatalf("couldn't see whether something waits for a lock: %v", err)
		}
		if waiting == want {
			return
		}
		if time.Since(start) > 10*time.Second {
			t.Fatalf("%d are waiting, want %d", waiting, want)
		}
	}
}
