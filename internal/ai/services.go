// Package ai asks AI services with a workspace's own key. No text leaves the server in another way.
package ai

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"workbench/internal/events"
	"workbench/internal/inbox"
	"workbench/internal/members"
	"workbench/internal/messages"
	"workbench/internal/places"
	"workbench/internal/prices"
	"workbench/internal/secrets"
	"workbench/internal/workspaces"
)

var (
	ErrInvalidCompany = errors.New("this company isn't one we know")
	ErrInvalidKey     = errors.New("this can't be a key")
	ErrInvalidModel   = errors.New("this can't be the name of a model")
	ErrNotPaid        = errors.New("a Google key must belong to a paid account")
	ErrConnected      = errors.New("this service is already connected")
	ErrNotFound       = errors.New("this service isn't connected")
	ErrKeyChanged     = errors.New("someone replaced the key during the test")
	ErrStopping       = errors.New("the server is stopping")
	ErrOneAtATime     = errors.New("this person already has a test running")
	ErrTooManyTests   = errors.New("too many tests are running")
	ErrTestsHere      = errors.New("too many tests are running in this workspace")
	ErrNoPrice        = errors.New("nobody knows what this model costs")
	ErrInvalidPrice   = errors.New("this can't be a price")
	ErrInvalidLimit   = errors.New("this can't be a limit")
	ErrCostNotSaved   = errors.New("the cost of an AI request couldn't be stored")
)

// MostTests may run at once on the whole server. Each one can hold memory for 2 minutes. One
// workspace can't take all the places, because its own service could keep them for long.
const (
	MostTests     = 4
	MostTestsEach = 2 // in one workspace
)

// Service is a connected AI service, without its key.
type Service struct {
	ID       string
	Company  Company
	Address  string // only for a compatible service
	AddedBy  string // the name of who entered the key
	AddedAt  time.Time
	Readable bool // whether SECRETS_KEY opens the key
	Test     *Test
}

// Name is what people call the service.
func (s Service) Name() string { return Name(s.Company, s.Address) }

// Test is what happened when the key was last tried.
type Test struct {
	At      time.Time
	Model   string // empty if the list of models already failed
	Problem Problem
}

// Settings are what the administrator decides.
type Settings struct {
	Secrets *secrets.Box
	Local   []netip.AddrPort   // services in a private network that may be connected
	Bases   map[Company]string // where the companies answer. Only tests set it, to never ask a real one

	// Only tests set these. Without them, it's our own list, the real time and the numbers of places.
	Prices func(company Company, model string, at time.Time) (Price, bool)
	Now    func() time.Time
	Tests  int // for the server and also for each workspace
}

// Services connects workspaces to AI services. Create it with New.
type Services struct {
	db       *pgxpool.Pool
	log      *events.Log
	settings Settings
	client   client
	running  context.Context // ends when the server stops
	stop     context.CancelFunc

	tests, answers places.Places
}

func New(db *pgxpool.Pool, log *events.Log, settings Settings) *Services {
	if settings.Bases == nil {
		settings.Bases = realBases
	}
	if settings.Prices == nil {
		settings.Prices = prices.Listed
	}
	if settings.Now == nil {
		settings.Now = time.Now
	}
	tests, testsEach := MostTests, MostTestsEach
	if settings.Tests != 0 {
		tests, testsEach = settings.Tests, settings.Tests
	}
	running, stop := context.WithCancel(context.Background())
	return &Services{
		db: db, log: log, settings: settings, client: client{local: settings.Local, limit: askLimit, pause: failPause},
		running: running, stop: stop,
		tests:   places.Places{Most: tests, Each: testsEach, Alone: ErrOneAtATime, Crowded: ErrTestsHere, Full: ErrTooManyTests},
		answers: places.Places{Most: MostAnswers, Each: MostAnswersEach, Alone: ErrAnswerRunning, Crowded: ErrAnswersHere, Full: ErrTooManyAnswers},
	}
}

// Stop ends every question that waits for an answer, because the server is stopping.
func (s *Services) Stop() { s.stop() }

// SecretsProblem returns secrets.ErrNoKey, secrets.ErrBrokenKey, or nil if keys can be stored.
func (s *Services) SecretsProblem() error { return s.settings.Secrets.Problem() }

// NewKey is what an owner enters to connect a service, or to replace its key.
type NewKey struct {
	Address string // only for a compatible service
	Key     secrets.Text
	Paid    bool // the owner says that the key belongs to a paid account. Only Google needs that
}

const selectServices = `
	SELECT s.id::text, s.company, s.address, u.name, s.added_at, s.sealed_key, s.key_id::text, s.tested_at, s.test_model, s.test_problem
	FROM ai_services AS s JOIN users AS u ON u.id = s.added_by
	WHERE s.workspace_id = $1`

// stored is one line of the table.
type stored struct {
	Service
	sealed []byte
	keyID  string
}

// List returns the connected services, oldest first.
func (s *Services) List(ctx context.Context, workspace workspaces.Workspace) ([]Service, error) {
	if workspace.Role != workspaces.Owner {
		return nil, workspaces.ErrOwnersOnly
	}
	rows, _ := s.db.Query(ctx, selectServices+" ORDER BY s.id", workspace.ID) // CollectRows reports the error
	list, err := pgx.CollectRows(rows, s.scan(workspace.ID))
	if err != nil {
		return nil, fmt.Errorf("list AI services: %w", err)
	}
	services := make([]Service, len(list))
	for i, one := range list {
		services[i] = one.Service
	}
	return services, nil
}

func (s *Services) scan(workspaceID string) pgx.RowToFunc[stored] {
	return func(row pgx.CollectableRow) (one stored, err error) {
		var testedAt *time.Time
		var test Test
		err = row.Scan(&one.ID, &one.Company, &one.Address, &one.AddedBy, &one.AddedAt, &one.sealed, &one.keyID, &testedAt, &test.Model, &test.Problem)
		if testedAt != nil {
			test.At = *testedAt
			one.Test = &test
		}
		_, opening := s.settings.Secrets.Open(placeOf(workspaceID, one.Service), one.sealed)
		one.Readable = opening == nil
		return one, err
	}
}

// placeOf ties a key to its line, and also to where it is sent. So nobody who can only change the
// database can move it to another workspace, or have it sent to another address.
func placeOf(workspaceID string, service Service) secrets.Place {
	return secrets.At("ai service key", workspaceID, service.ID, string(service.Company), service.Address)
}

// Connect stores a new service. userID is the owner who asks for it.
func (s *Services) Connect(ctx context.Context, workspace workspaces.Workspace, userID string, company Company, entered NewKey) (Service, error) {
	if workspace.Role != workspaces.Owner {
		return Service{}, workspaces.ErrOwnersOnly
	}
	service := Service{Company: company}
	if err := s.check(&service, &entered); err != nil {
		return Service{}, err
	}
	saved, err := s.change(ctx, workspace.ID, userID, func(tx pgx.Tx) (string, error) {
		if err := tx.QueryRow(ctx, "SELECT uuidv7()::text").Scan(&service.ID); err != nil {
			return "", err
		}
		sealed, err := s.settings.Secrets.Seal(placeOf(workspace.ID, service), entered.Key)
		if err != nil {
			return "", err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO ai_services (id, workspace_id, company, address, sealed_key, added_by) VALUES ($1, $2, $3, $4, $5, $6)`,
			service.ID, workspace.ID, service.Company, service.Address, sealed, userID)
		return service.ID, err
	})
	if err != nil {
		return Service{}, fmt.Errorf("connect AI service: %w", err)
	}
	return saved, nil
}

// Replace stores a new key. The address of a compatible service can only change together with
// its key. Otherwise an owner could have a colleague's key sent to a server of their own.
func (s *Services) Replace(ctx context.Context, workspace workspaces.Workspace, userID, serviceID string, entered NewKey) (Service, error) {
	saved, err := s.change(ctx, workspace.ID, userID, func(tx pgx.Tx) (string, error) {
		old, err := s.find(ctx, tx, workspace.ID, serviceID)
		if err != nil {
			return "", err
		}
		service := old.Service
		if err := s.check(&service, &entered); err != nil {
			return "", err
		}
		sealed, err := s.settings.Secrets.Seal(placeOf(workspace.ID, service), entered.Key)
		if err != nil {
			return "", err
		}
		_, err = tx.Exec(ctx, `
			UPDATE ai_services SET address = $1, sealed_key = $2, key_id = uuidv7(), added_by = $3, added_at = now(),
				tested_at = NULL, test_model = '', test_problem = ''
			WHERE id = $4`, service.Address, sealed, userID, service.ID)
		if err == nil && service.Address != old.Address { // someone else may run it, at other prices
			_, err = tx.Exec(ctx, "DELETE FROM ai_prices WHERE service_id = $1", service.ID)
			var ended []Kind
			if err == nil { // an owner must turn it on again
				ended, err = endUses(ctx, tx, service.ID)
			}
			var general messages.Place
			if err == nil {
				general, err = generalPlace(ctx, tx, workspace.ID, userID)
			}
			if err == nil {
				err = endInChannels(ctx, tx, workspace.ID, userID, ending{serviceID: service.ID}, func(person, help string) string {
					return person + " gave the AI service another address. So " + help + " are off in this private channel."
				})
			}
			if err == nil {
				err = sayOff(ctx, tx, general, userID, "gave the AI service another address.", ended)
			}
		}
		return service.ID, err
	})
	if err != nil {
		return Service{}, fmt.Errorf("replace AI key: %w", err)
	}
	return saved, nil
}

// Remove deletes a service and its key. It also succeeds if the service was already gone.
func (s *Services) Remove(ctx context.Context, workspace workspaces.Workspace, userID, serviceID string) error {
	err := s.log.Save(ctx, workspace.ID, func(tx pgx.Tx) error {
		if err := lock(ctx, tx, workspace.ID, userID); err != nil {
			return err
		}
		service, err := s.find(ctx, tx, workspace.ID, serviceID)
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		ended, err := endUses(ctx, tx, service.ID)
		if err != nil {
			return err
		}
		general, err := generalPlace(ctx, tx, workspace.ID, userID)
		if err != nil {
			return err
		}
		if err := endInChannels(ctx, tx, workspace.ID, userID, ending{serviceID: service.ID}, func(person, help string) string {
			return person + " removed the AI service " + service.Name() + ". So " + help + " are off in this private channel."
		}); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "DELETE FROM ai_services WHERE id = $1", service.ID); err != nil {
			return err
		}
		if err := sayOff(ctx, tx, general, userID, "removed the AI service "+service.Name()+".", ended); err != nil {
			return err
		}
		return endProblem(ctx, tx, workspace.ID, service.ID)
	})
	if err != nil {
		return fmt.Errorf("remove AI service: %w", err)
	}
	return nil
}

// Models asks a service which models its key may use. This costs nothing. A failure is stored as
// the last test, and then there are no models.
func (s *Services) Models(ctx context.Context, workspace workspaces.Workspace, userID, serviceID string) ([]Model, Service, error) {
	var names []string
	service, err := s.try(ctx, workspace.ID, userID, serviceID, "", func(ctx context.Context, service connected, _ string, _ []byte) (problem Problem, _ spent) {
		names, problem = s.client.models(ctx, service)
		return problem, spent{}
	})
	if err != nil {
		return nil, Service{}, fmt.Errorf("list AI models: %w", err)
	}
	models, err := s.withPrices(ctx, s.db, service, names)
	if err != nil {
		return nil, Service{}, fmt.Errorf("read AI prices: %w", err)
	}
	return models, service, nil
}

// Try asks a model one tiny question, and stores whether it answered. It counts for the monthly limit.
func (s *Services) Try(ctx context.Context, workspace workspaces.Workspace, userID, serviceID, model string) (Service, error) {
	if !modelName.MatchString(model) {
		return Service{}, ErrInvalidModel
	}
	service, err := s.try(ctx, workspace.ID, userID, serviceID, model, s.client.test)
	if err != nil {
		return Service{}, fmt.Errorf("test AI service: %w", err)
	}
	return service, nil
}

// try opens the key, asks the service, and stores the result. The database waits for nobody
// meanwhile. So the person may have been removed or the key replaced, and it checks both again.
// Without a model, it only asks for the list of models, which costs nothing.
func (s *Services) try(ctx context.Context, workspaceID, userID, serviceID, model string,
	ask func(ctx context.Context, service connected, address string, body []byte) (Problem, spent)) (Service, error) {
	done, err := s.tests.Take(workspaceID, userID)
	if err != nil {
		return Service{}, err
	}
	defer done()
	var before stored
	var service connected
	var address string
	var body []byte
	var held reservation
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) (err error) {
		if err := lockOwner(ctx, tx, workspaceID, userID); err != nil {
			return err
		}
		var limit Money
		if model != "" { // before reading the service, because this can wait
			if limit, err = lockLimit(ctx, tx, workspaceID); err != nil {
				return err
			}
		}
		if before, err = s.find(ctx, tx, workspaceID, serviceID); err != nil {
			return err
		}
		if service, err = s.open(workspaceID, before); err != nil {
			return err
		}
		if repeatsKey(service.key, secretPiece)(model) { // it would be stored and shown
			return ErrInvalidModel
		}
		if model == "" {
			return nil
		}
		if address, body, err = service.question(model, "", testQuestion, testLength); err != nil {
			return err
		}
		held, err = s.reserve(ctx, tx, workspaceID, userID, before.Service, model, highest(before.Company, body, testLength), limit)
		return err
	})
	if err != nil {
		return Service{}, err
	}
	asking, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(s.running, cancel)()
	problem, used := ask(asking, service, address, body)
	if err := s.settle(ctx, workspaceID, held, used); err != nil {
		return Service{}, err
	}
	if s.running.Err() != nil {
		return Service{}, ErrStopping
	}
	if err := ctx.Err(); err != nil {
		return Service{}, err // the page is gone, so the service isn't to blame
	}

	return s.change(ctx, workspaceID, userID, func(tx pgx.Tx) (string, error) {
		now, err := s.find(ctx, tx, workspaceID, before.ID)
		if err != nil {
			return "", err
		}
		if now.keyID != before.keyID {
			return "", ErrKeyChanged
		}
		if model == "" && problem == Works {
			// The list of models came, but no model was asked. This only ends a problem with the list.
			if now.Test == nil || now.Test.Model != "" {
				return now.ID, errNothingNew
			}
			_, err = tx.Exec(ctx, "UPDATE ai_services SET tested_at = NULL, test_problem = '' WHERE id = $1", now.ID)
			return now.ID, err
		}
		_, err = tx.Exec(ctx, "UPDATE ai_services SET tested_at = now(), test_model = $1, test_problem = $2 WHERE id = $3",
			model, problem, now.ID)
		return now.ID, err
	})
}

// open returns a service with everything needed to ask it.
func (s *Services) open(workspaceID string, service stored) (connected, error) {
	key, err := s.settings.Secrets.Open(placeOf(workspaceID, service.Service), service.sealed)
	if err != nil {
		return connected{}, err
	}
	base := service.Address
	if service.Company != Compatible {
		base = s.settings.Bases[service.Company]
	}
	return connected{service.Company, base, key}, nil
}

// errNothingNew ends a change that changed nothing, so nobody hears about it.
var errNothingNew = errors.New("nothing new")

// change runs a change by an owner, tells the open pages about it, and returns the service as it is now.
func (s *Services) change(ctx context.Context, workspaceID, userID string, do func(tx pgx.Tx) (serviceID string, err error)) (Service, error) {
	var saved stored
	err := s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		if err := lock(ctx, tx, workspaceID, userID); err != nil {
			return err
		}
		id, err := do(tx)
		nothingNew := errors.Is(err, errNothingNew)
		if err != nil && !nothingNew {
			return err
		}
		if saved, err = s.find(ctx, tx, workspaceID, id); err != nil || nothingNew {
			return err
		}
		if saved.Test == nil || saved.Test.Problem == Works {
			return endProblem(ctx, tx, workspaceID, id)
		}
		return record(ctx, tx, workspaceID)
	})
	var refused *pgconn.PgError
	if errors.As(err, &refused) && refused.ConstraintName == "ai_services_workspace_id_company_address_key" {
		return Service{}, ErrConnected
	}
	return saved.Service, err
}

// find returns a service of this workspace.
func (s *Services) find(ctx context.Context, tx pgx.Tx, workspaceID, serviceID string) (stored, error) {
	var id pgtype.UUID
	if id.Scan(serviceID) != nil {
		return stored{}, ErrNotFound // it isn't even an ID
	}
	rows, _ := tx.Query(ctx, selectServices+" AND s.id = $2", workspaceID, id) // CollectExactlyOneRow reports the error
	one, err := pgx.CollectExactlyOneRow(rows, s.scan(workspaceID))
	if errors.Is(err, pgx.ErrNoRows) {
		return stored{}, ErrNotFound
	}
	return one, err
}

// lockOwner makes sure that the person is an owner now, and stays one until the change is saved.
func lockOwner(ctx context.Context, tx pgx.Tx, workspaceID, userID string) error {
	role, err := members.Lock(ctx, tx, workspaceID, userID)
	if err != nil {
		return err
	}
	if role != members.Owner {
		return workspaces.ErrOwnersOnly
	}
	return nil
}

// lock also takes the services of the workspace, in the order of their IDs. Two owners who give each
// other's address to two services would otherwise wait for each other. Each address exists once, so
// a change of one service can wait for another. The whole order is: the member, the monthly limit
// (lockLimit), the services, and last the workspace's counter (record). Nothing here needs all four.
func lock(ctx context.Context, tx pgx.Tx, workspaceID, userID string) error {
	if err := lockOwner(ctx, tx, workspaceID, userID); err != nil {
		return err
	}
	return lockServices(ctx, tx, workspaceID)
}

// lockServices also keeps apart everyone who changes which kinds are on, and in which private channels.
func lockServices(ctx context.Context, tx pgx.Tx, workspaceID string) error {
	_, err := tx.Exec(ctx, "SELECT FROM ai_services WHERE workspace_id = $1 ORDER BY id FOR UPDATE", workspaceID)
	return err
}

// endProblem tells open pages about the change before taking the inbox locks.
func endProblem(ctx context.Context, tx pgx.Tx, workspaceID, serviceID string) error {
	if err := record(ctx, tx, workspaceID); err != nil {
		return err
	}
	return inbox.EndForAll(ctx, tx, workspaceID, inbox.AINeedsOwner, serviceID)
}

func record(ctx context.Context, tx pgx.Tx, workspaceID string) error {
	_, err := events.Record(ctx, tx, workspaceID, events.Event{Kind: events.AIChanged})
	return err
}

// check looks at what an owner entered, and writes it the way it's stored.
func (s *Services) check(service *Service, entered *NewKey) (err error) {
	if err := s.SecretsProblem(); err != nil {
		return err
	}
	address := strings.TrimSpace(entered.Address)
	switch service.Company {
	case Anthropic, OpenAI, Google:
		if address != "" {
			return ErrInvalidAddress
		}
	case Compatible:
		if address != "" || service.Address == "" { // without a new one, the old one stays
			if service.Address, err = cleanAddress(address, s.settings.Local); err != nil {
				return err
			}
		}
	default:
		return ErrInvalidCompany
	}
	if service.Company == Google && !entered.Paid {
		return ErrNotPaid
	}
	key := strings.TrimSpace(entered.Key.Reveal())
	if key == "" && service.Company != Compatible { // some services in your own network need none
		return ErrInvalidKey
	}
	if len(key) > 500 || strings.ContainsFunc(key, func(letter rune) bool { return letter <= ' ' || letter > '~' }) {
		return ErrInvalidKey
	}
	entered.Key = secrets.NewText(key)
	return nil
}
