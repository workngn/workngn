package workspaces

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/accounts"
	"workbench/internal/events"
)

// goodbye deletes an account like the page does, with the workspaces that the person sees just now.
func goodbye(t *testing.T, service *Service, pool *pgxpool.Pool, userID string) error {
	t.Helper()
	_, err := pool.Exec(t.Context(), "INSERT INTO sessions (code_hash, user_id) VALUES (sha256(convert_to($1, 'UTF8')), $2)", "of "+userID, userID)
	if err != nil {
		return err
	}
	saw, err := service.Leaving(t.Context(), userID)
	if err != nil {
		return err
	}
	var alone []string
	for _, one := range saw.Alone {
		alone = append(alone, one.ID)
	}
	return service.DeletePerson(t.Context(), alone, func(tx pgx.Tx) (accounts.Leaver, error) {
		return accounts.StartDeleting(t.Context(), tx, "of "+userID, "", true)
	})
}

// Bo is gone before a deleted workspace comes back. He must not come back with it.
func TestADeletedPersonDoesNotComeBack(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana, bo := addUser(t, pool, "Ana"), addUser(t, pool, "Bo")
	acme, shop := create(t, service, ana, "Acme"), create(t, service, bo, "Shop")
	addMember(t, pool, acme.ID, bo)
	addMember(t, pool, shop.ID, ana)
	if err := service.Delete(t.Context(), acme, ana, "Acme"); err != nil {
		t.Fatal(err)
	}
	if err := service.Delete(t.Context(), shop, bo, "Shop"); err != nil {
		t.Fatal(err)
	}
	if err := goodbye(t, service, pool, bo); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Restore(t.Context(), acme.ID, ana); err != nil {
		t.Fatal(err)
	}
	if got := roles(t, service, acme); got != "Ana:owner" {
		t.Error(got)
	}
	// Only he could have brought this one back.
	if list, err := service.ListDeleted(t.Context(), ana); err != nil || len(list) != 0 {
		t.Errorf("%+v %v", list, err)
	}
}

// Bo's joining isn't saved yet when he deletes his account in another tab.
func TestSomeoneWhoIsJoiningWhileTheyDeleteTheirAccount(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana, bo := addUser(t, pool, "Ana"), addUser(t, pool, "Bo")
	acme, shop := create(t, service, ana, "Acme"), create(t, service, ana, "Shop")
	_, code := invite(t, service, acme, ana)
	finished := make(chan error, 1)
	err := service.JoinDuring(code, func(join JoinFunc) error {
		return pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
			if err := join(t.Context(), tx, bo); err != nil {
				return err
			}
			go func() { finished <- goodbye(t, service, pool, bo) }()
			waitForLock(t, pool, finished)
			return nil
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-finished; err != nil {
		t.Fatal(err)
	}
	if got := roles(t, service, acme); got != "Ana:owner" {
		t.Error(got)
	}
	_, code = invite(t, service, shop, ana)
	if _, err := service.Join(t.Context(), code, bo); !errors.Is(err, accounts.ErrNotSignedIn) { // a late request
		t.Error(err)
	}
	if _, err := service.Create(t.Context(), bo, "New"); !errors.Is(err, accounts.ErrNotSignedIn) {
		t.Error(err)
	}
	log := events.New(pool)
	if _, err := accounts.New(pool, false).ChangeName(t.Context(), accounts.Account{ID: bo}, "Bo", log); !errors.Is(err, accounts.ErrNotSignedIn) {
		t.Errorf("the name is back: %v", err)
	}
}

// Two people have the same name. The lines about the other one stay.
func TestOnlyTheirOwnNameGoes(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	ana, bo, other := addUser(t, pool, "Ana"), addUser(t, pool, "Bo"), addUser(t, pool, "Bo2")
	if _, err := pool.Exec(t.Context(), "UPDATE users SET name = 'Bo' WHERE id = $1", other); err != nil {
		t.Fatal(err)
	}
	acme := create(t, service, ana, "Acme")
	for _, person := range []string{bo, other} {
		_, code := invite(t, service, acme, ana)
		if _, err := service.Join(t.Context(), code, person); err != nil {
			t.Fatal(err)
		}
	}
	lines := func() (all string) {
		t.Helper()
		if err := pool.QueryRow(t.Context(), "SELECT string_agg(text, ', ' ORDER BY number) FROM messages WHERE notice").Scan(&all); err != nil {
			t.Fatal(err)
		}
		return all
	}
	if err := goodbye(t, service, pool, bo); err != nil {
		t.Fatal(err)
	}
	if got := lines(); got != "Deleted person joined, Bo joined" {
		t.Error(got)
	}
	if err := goodbye(t, service, pool, other); err != nil {
		t.Fatal(err)
	}
	if got := lines(); got != "Deleted person joined, Deleted person joined" {
		t.Error(got)
	}
}

// Two owners share several workspaces and delete their accounts at the same moment, while others change things
// there. Exactly one of them goes, because the other one is the only owner then.
func TestTwoOwnersDeleteTheirAccounts(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	cem := addUser(t, pool, "Cem")
	for start := time.Now(); time.Since(start) < 8*time.Second; {
		ana, bo := addUser(t, pool, "Ana"+time.Now().String()), addUser(t, pool, "Bo"+time.Now().String())
		var shared []Workspace
		for _, owner := range []string{bo, ana, bo} {
			one := create(t, service, owner, "Shared")
			for _, person := range []string{ana, bo, cem} {
				if person != owner {
					addMember(t, pool, one.ID, person)
				}
			}
			if _, err := service.ChangeRole(t.Context(), one, owner, map[string]string{ana: bo, bo: ana}[owner], Owner); err != nil {
				t.Fatal(err)
			}
			shared = append(shared, one)
		}
		errs := make([]error, 2)
		var all sync.WaitGroup
		for i, person := range []string{ana, bo} {
			all.Go(func() { errs[i] = goodbye(t, service, pool, person) })
		}
		all.Go(func() {
			if err := service.Remove(t.Context(), shared[1], cem, cem); err != nil {
				t.Error(err)
			}
		})
		all.Go(func() {
			if _, _, err := service.Invite(t.Context(), shared[2], ana, ""); err != nil && !errors.Is(err, ErrNotFound) {
				t.Error(err)
			}
		})
		all.Wait()
		stays := errs[0]
		if stays == nil {
			stays = errs[1]
		}
		var only OnlyOwnerError
		if (errs[0] == nil) == (errs[1] == nil) || !errors.As(stays, &only) && !errors.Is(stays, ErrOthersNow) {
			t.Fatalf("%v, %v", errs[0], errs[1])
		}
		for _, one := range shared {
			var owners int
			if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM members WHERE workspace_id = $1 AND removed_at IS NULL AND role = 'owner'", one.ID).Scan(&owners); err != nil || owners != 1 {
				t.Fatalf("%d owners (%v)", owners, err)
			}
		}
	}
}

// Ana was called Ana Lopez before. Ana Maria is somebody else, and Bo has a name that Ana had for a while.
func TestLongerNamesOfOthersStay(t *testing.T) {
	t.Parallel()
	service, pool := newService(t)
	people, log := accounts.New(pool, false), events.New(pool)
	rename := func(id, name string) {
		t.Helper()
		if _, err := people.ChangeName(t.Context(), accounts.Account{ID: id}, name, log); err != nil {
			t.Fatal(err)
		}
	}
	eve := addUser(t, pool, "Eve")
	ana, maria, bo := addUser(t, pool, "Ana Lopez"), addUser(t, pool, "Ana Maria"), addUser(t, pool, "Bo")
	acme := create(t, service, eve, "Acme")
	for _, id := range []string{ana, maria, bo} {
		_, code := invite(t, service, acme, eve)
		if _, err := service.Join(t.Context(), code, id); err != nil {
			t.Fatal(err)
		}
	}
	rename(ana, "Bo") // for a while, like the other one
	rename(ana, "Ana")
	for _, text := range []string{"Ana Lopez assigned APP-1 to you", "Ana Maria assigned APP-2 to you", "Ana assigned APP-3 to you", "Bo assigned APP-4 to you"} {
		if _, err := pool.Exec(t.Context(), "INSERT INTO inbox_items (workspace_id, user_id, kind, text) VALUES ($1, $2, 'ticket_assigned', $3)", acme.ID, eve, text); err != nil {
			t.Fatal(err)
		}
	}
	if err := goodbye(t, service, pool, ana); err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string]string{
		"SELECT string_agg(text, ', ' ORDER BY number) FROM messages WHERE notice": "Deleted person joined, Ana Maria joined, Bo joined",
		"SELECT string_agg(text, ', ' ORDER BY id) FROM inbox_items":               "Deleted person assigned APP-1 to you, Ana Maria assigned APP-2 to you, Deleted person assigned APP-3 to you, Bo assigned APP-4 to you",
	} {
		var got string
		if err := pool.QueryRow(t.Context(), query).Scan(&got); err != nil || got != want {
			t.Errorf("%s, not %s: %v", got, want, err)
		}
	}
}

func TestOnlyTheNewestNamesAreKept(t *testing.T) {
	t.Parallel()
	_, pool := newService(t)
	people, log := accounts.New(pool, false), events.New(pool)
	id := addUser(t, pool, "Name 0")
	for number := range 26 { // the first one changes nothing
		if _, err := people.ChangeName(t.Context(), accounts.Account{ID: id}, fmt.Sprint("Name ", number), log); err != nil {
			t.Fatal(err)
		}
	}
	var names []string
	if err := pool.QueryRow(t.Context(), "SELECT former_names FROM users WHERE id = $1", id).Scan(&names); err != nil {
		t.Fatal(err)
	}
	if len(names) != 20 || names[0] != "Name 5" || names[19] != "Name 24" {
		t.Error(names)
	}
}
