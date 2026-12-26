package workspaces

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestInvitationsLetPeopleJoin(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana, bo, cy := addUser(t, pool, "ana"), addUser(t, pool, "bo"), addUser(t, pool, "cy")
	acme := create(t, service, ana, "Acme")
	link, code := invite(t, service, acme, ana)

	if days := time.Until(link.ExpiresAt).Hours() / 24; link.CreatedBy != "ana" || days < 6.99 || days > 7.01 {
		t.Errorf("%+v, want ana's link for 7 days", link)
	}
	var stored int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM invitations WHERE code_hash = $1", []byte(code)).Scan(&stored); err != nil || stored != 0 {
		t.Errorf("the secret code itself is stored: %d %v", stored, err)
	}
	if to, err := service.LookUp(t.Context(), code); err != nil || to != (InvitedTo{"Acme", "ana", ""}) {
		t.Errorf("%+v %v", to, err)
	}
	for _, person := range []string{bo, cy, bo} { // one link works for many, and twice changes nothing
		if got, err := service.Join(t.Context(), code, person); err != nil || got != (Workspace{ID: acme.ID, Name: "Acme", Role: Member}) {
			t.Fatalf("%+v %v", got, err)
		}
		if _, err := service.Access(t.Context(), acme.ID, person); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := service.Join(t.Context(), code, ana); err != nil || got.Role != Owner {
		t.Errorf("an owner who opens their own link became %+v %v", got, err)
	}
}

// A removal ends the links, but one that was made at the same moment can stay. It doesn't name the person any more.
func TestALinkNamesOnlySomeoneWhoIsStillThere(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana := addUser(t, pool, "ana")
	acme, other := create(t, service, ana, "Acme"), create(t, service, ana, "Other")
	_, code := invite(t, service, acme, ana)
	_, elsewhere := invite(t, service, other, ana)
	if _, err := pool.Exec(t.Context(), "UPDATE members SET removed_at = now() WHERE workspace_id = $1 AND user_id = $2", acme.ID, ana); err != nil {
		t.Fatal(err)
	}
	if to, err := service.LookUp(t.Context(), code); err != nil || to != (InvitedTo{"Acme", "", ""}) {
		t.Errorf("%+v %v", to, err)
	}
	if to, err := service.LookUp(t.Context(), elsewhere); err != nil || to != (InvitedTo{"Other", "ana", ""}) {
		t.Errorf("in the other workspace: %+v %v", to, err)
	}
}

func TestALinkCanHaveASentence(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana := addUser(t, pool, "ana")
	acme := create(t, service, ana, "Acme")

	_, code, err := service.Invite(t.Context(), acme, ana, "  We plan the shop here. ")
	if err != nil {
		t.Fatal(err)
	}
	if to, err := service.LookUp(t.Context(), code); err != nil || to != (InvitedTo{"Acme", "ana", "We plan the shop here."}) {
		t.Errorf("%+v %v", to, err)
	}
	if _, _, err := service.Invite(t.Context(), acme, ana, strings.Repeat("é", 200)); err != nil {
		t.Errorf("200 characters: %v", err)
	}
	for _, bad := range []string{strings.Repeat("a", 201), "two\nlines", "\u200b"} {
		if _, _, err := service.Invite(t.Context(), acme, ana, bad); !errors.Is(err, ErrInvalidWelcome) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	// Nobody who left goes on speaking to new people.
	if _, err := pool.Exec(t.Context(), "UPDATE members SET removed_at = now() WHERE user_id = $1", ana); err != nil {
		t.Fatal(err)
	}
	if to, err := service.LookUp(t.Context(), code); err != nil || to != (InvitedTo{"Acme", "", ""}) {
		t.Errorf("after ana left: %+v %v", to, err)
	}
}

func TestInvitationsThatDontWork(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana, bo := addUser(t, pool, "ana"), addUser(t, pool, "bo")
	acme := create(t, service, ana, "Acme")

	_, expired := invite(t, service, acme, ana)
	if _, err := pool.Exec(t.Context(), "UPDATE invitations SET expires_at = now()"); err != nil {
		t.Fatal(err)
	}
	link, cancelled := invite(t, service, acme, ana)
	for range 2 { // the second time there is nothing left to cancel
		if err := service.CancelInvitation(t.Context(), acme, ana, link.ID); err != nil {
			t.Fatal(err)
		}
	}
	if list, err := service.Invitations(t.Context(), acme); err != nil || len(list) != 0 {
		t.Errorf("the list shows links that don't work: %+v %v", list, err)
	}
	for name, code := range map[string]string{"expired": expired, "cancelled": cancelled, "made up": "nope", "empty": ""} {
		if _, err := service.LookUp(t.Context(), code); !errors.Is(err, ErrInvitationEnded) {
			t.Errorf("look up, %s: err=%v", name, err)
		}
		if _, err := service.Join(t.Context(), code, bo); !errors.Is(err, ErrInvitationEnded) {
			t.Errorf("join, %s: err=%v", name, err)
		}
	}
	if list, _ := service.List(t.Context(), bo); len(list) != 0 {
		t.Errorf("Bo got in: %+v", list)
	}
}

func TestOnlyOwnersHandleInvitations(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana, bo := addUser(t, pool, "ana"), addUser(t, pool, "bo")
	acme, studio := create(t, service, ana, "Acme"), create(t, service, bo, "Studio")
	link, code := invite(t, service, acme, ana)

	addMember(t, pool, acme.ID, bo)
	asMember := acme
	asMember.Role = Member
	if _, _, err := service.Invite(t.Context(), asMember, bo, ""); !errors.Is(err, ErrOwnersOnly) {
		t.Errorf("invite: err=%v", err)
	}
	if _, err := service.Invitations(t.Context(), asMember); !errors.Is(err, ErrOwnersOnly) {
		t.Errorf("list: err=%v", err)
	}
	if err := service.CancelInvitation(t.Context(), asMember, bo, link.ID); !errors.Is(err, ErrOwnersOnly) {
		t.Errorf("cancel: err=%v", err)
	}

	// The owner of another workspace can't see or cancel this link either.
	if list, err := service.Invitations(t.Context(), studio); err != nil || len(list) != 0 {
		t.Errorf("%+v %v", list, err)
	}
	for _, id := range []string{link.ID, "not an ID"} {
		if err := service.CancelInvitation(t.Context(), studio, bo, id); err != nil {
			t.Error(err)
		}
	}
	if _, err := service.LookUp(t.Context(), code); err != nil {
		t.Errorf("another workspace's owner cancelled the link: %v", err)
	}
}

func TestRemovedPeopleNeedANewLink(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana, bo := addUser(t, pool, "ana"), addUser(t, pool, "bo")
	acme := create(t, service, ana, "Acme")
	_, old := invite(t, service, acme, ana)
	if _, err := service.Join(t.Context(), old, bo); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), "UPDATE members SET removed_at = now(), role = 'owner' WHERE user_id = $1", bo); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Join(t.Context(), old, bo); !errors.Is(err, ErrInvitationEnded) {
		t.Errorf("the old link let a removed person back in: err=%v", err)
	}
	if _, err := service.Access(t.Context(), acme.ID, bo); !errors.Is(err, ErrNotFound) {
		t.Errorf("err=%v, want ErrNotFound", err)
	}
	_, fresh := invite(t, service, acme, ana)
	if got, err := service.Join(t.Context(), fresh, bo); err != nil || got.Role != Member {
		t.Errorf("%+v %v, want a plain member", got, err)
	}
}

// Someone is halfway through joining when the link is cancelled. Cancelling must wait,
// so that afterwards nobody can still slip in.
func TestCancellingWaitsForSomeoneWhoIsJoining(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana, bo := addUser(t, pool, "ana"), addUser(t, pool, "bo")
	acme := create(t, service, ana, "Acme")
	link, code := invite(t, service, acme, ana)

	joining, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer joining.Rollback(t.Context())
	if _, err := joinIn(t.Context(), joining, code, bo); err != nil {
		t.Fatal(err)
	}
	cancelled := make(chan error, 1)
	go func() { cancelled <- service.CancelInvitation(t.Context(), acme, ana, link.ID) }()
	waitForLock(t, pool, cancelled)
	// It waits for the link, so it must not hold Ana yet. If Ana were the one joining, the two
	// would wait for each other.
	if _, err := pool.Exec(t.Context(), "SELECT 1 FROM members WHERE user_id = $1 FOR UPDATE NOWAIT", ana); err != nil {
		t.Errorf("Ana was locked before the link: %v", err)
	}
	if err := joining.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-cancelled; err != nil {
		t.Fatal(err)
	}
	if _, err := service.Access(t.Context(), acme.ID, bo); err != nil {
		t.Errorf("Bo joined first, but: %v", err)
	}
}

func TestInvitationsAreListedAndCleanedUp(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana := addUser(t, pool, "ana")
	acme := create(t, service, ana, "Acme")
	first, _ := invite(t, service, acme, ana)
	if _, err := pool.Exec(t.Context(), "UPDATE invitations SET expires_at = now() - interval '1 second'"); err != nil {
		t.Fatal(err)
	}
	second, _ := invite(t, service, acme, ana)
	third, _ := invite(t, service, acme, ana)
	list, err := service.Invitations(t.Context(), acme)
	if err != nil || len(list) != 2 || list[0].ID != third.ID || list[1].ID != second.ID || list[0].CreatedBy != "ana" {
		t.Fatalf("%+v %v, want the newest first, without %s", list, err, first.ID)
	}
	if err := service.CleanUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM invitations").Scan(&left); err != nil || left != 2 {
		t.Errorf("%d links left, want 2 (%v)", left, err)
	}
}

func create(t *testing.T, service *Service, user, name string) Workspace {
	t.Helper()
	workspace, err := service.Create(t.Context(), user, name)
	if err != nil {
		t.Fatal(err)
	}
	return workspace
}

func invite(t *testing.T, service *Service, workspace Workspace, user string) (Invitation, string) {
	t.Helper()
	link, code, err := service.Invite(t.Context(), workspace, user, "")
	if err != nil || len(code) < 26 {
		t.Fatalf("code %q, %v", code, err)
	}
	return link, code
}

// waitForLock returns once something in this test's database is waiting for its turn.
func waitForLock(t *testing.T, pool *pgxpool.Pool, finished <-chan error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	for waiting := false; !waiting; time.Sleep(10 * time.Millisecond) {
		select {
		case err := <-finished:
			t.Fatalf("it didn't wait: %v", err)
		default:
		}
		err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("couldn't see whether something waits for a lock: %v", err)
		}
	}
}

// Whoever is removed may still have a link, and could use it for a new account.
func TestARemovalEndsAllLinksOfTheWorkspace(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana, bo, stranger := addUser(t, pool, "ana"), addUser(t, pool, "bo"), addUser(t, pool, "stranger")
	acme, other := create(t, service, ana, "Acme"), create(t, service, ana, "Other")
	addMember(t, pool, acme.ID, bo)
	_, first := invite(t, service, acme, ana)
	_, second := invite(t, service, acme, ana)
	_, elsewhere := invite(t, service, other, ana)

	// A removal that is refused changes nothing.
	if err := service.Remove(t.Context(), acme, bo, ana); !errors.Is(err, ErrOwnersOnly) {
		t.Fatalf("err=%v, want ErrOwnersOnly", err)
	}
	if err := service.Remove(t.Context(), acme, ana, ana); !errors.Is(err, ErrLastOwner) {
		t.Fatalf("err=%v, want ErrLastOwner", err)
	}
	if to, err := service.LookUp(t.Context(), first); err != nil || to.WorkspaceName != "Acme" {
		t.Errorf("after refused removals: %+v %v", to, err)
	}

	if err := service.Remove(t.Context(), acme, ana, bo); err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{first, second} {
		if _, err := service.LookUp(t.Context(), code); !errors.Is(err, ErrInvitationEnded) {
			t.Errorf("look up: err=%v, want ErrInvitationEnded", err)
		}
		if _, err := service.Join(t.Context(), code, stranger); !errors.Is(err, ErrInvitationEnded) {
			t.Errorf("join: err=%v, want ErrInvitationEnded", err)
		}
	}
	if list, err := service.Invitations(t.Context(), acme); err != nil || len(list) != 0 {
		t.Errorf("the list still has %+v (%v)", list, err)
	}
	if _, err := service.Join(t.Context(), elsewhere, stranger); err != nil {
		t.Errorf("another workspace's link: %v", err)
	}

	// Removing someone who is already gone leaves a new link alone.
	_, fresh := invite(t, service, acme, ana)
	if err := service.Remove(t.Context(), acme, ana, bo); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Join(t.Context(), fresh, stranger); err != nil {
		t.Errorf("a new link: %v", err)
	}
}

// Someone is halfway through joining when somebody else is removed. The removal waits for them, and neither fails.
func TestARemovalWaitsForSomeoneWhoIsJoining(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana, bo, cy := addUser(t, pool, "ana"), addUser(t, pool, "bo"), addUser(t, pool, "cy")
	acme := create(t, service, ana, "Acme")
	addMember(t, pool, acme.ID, bo)
	_, code := invite(t, service, acme, ana)
	joining, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer joining.Rollback(t.Context())
	if _, err := joinIn(t.Context(), joining, code, cy); err != nil {
		t.Fatal(err)
	}
	removed := make(chan error, 1)
	go func() { removed <- service.Remove(t.Context(), acme, ana, bo) }()
	waitForLock(t, pool, removed)
	if err := joining.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-removed; err != nil {
		t.Fatal(err)
	}
	if _, err := service.Access(t.Context(), acme.ID, cy); err != nil {
		t.Errorf("Cy joined before the removal: %v", err)
	}
	if _, err := service.LookUp(t.Context(), code); !errors.Is(err, ErrInvitationEnded) {
		t.Errorf("err=%v, want ErrInvitationEnded", err)
	}
}
