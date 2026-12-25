package ai

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"workbench/internal/prices"
	"workbench/internal/secrets"
	"workbench/internal/workspaces"
)

// This file counts what AI help costs, and keeps it under the monthly limit. Before a request goes
// out, reserve stores it with its highest possible cost. Afterwards, settle replaces that with the
// real one. If nobody ever says what it cost, the highest cost counts, because the company may
// still charge for it. It also counts if a service says that it used more than was possible. So a
// wrong number can never take more of the month than what was reserved.

const (
	mostLimit = 1_000_000 * Dollar

	// longestInput is in tokens. For a longer text, some models cost more than our list says.
	longestInput = prices.LongestInput

	// lostAfter is how long a request can wait for its real cost. Later, the server must have stopped.
	lostAfter = askLimit + time.Minute
)

// ErrTooLong means that a request is too long to know its price.
var ErrTooLong = errors.New("the text is too long for an AI service")

// LimitError means that a request could go over the monthly limit, so it wasn't sent.
type LimitError struct {
	Highest Money // what it could cost
	Left    Money // what is left of the limit
	Limit   Money
}

func (e *LimitError) Error() string {
	return fmt.Sprintf("it could cost %s, and %s of %s is left", e.Highest.Up(), e.Left.Down(), e.Limit.Down())
}

// monthOf returns the first day of a month. Months change at midnight in UTC.
func monthOf(at time.Time) time.Time {
	at = at.UTC()
	return time.Date(at.Year(), at.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// lockLimit returns the monthly limit, and makes everyone else who counts or changes it wait. It
// comes after the member, and before the services and the workspace's counter.
func lockLimit(ctx context.Context, tx pgx.Tx, workspaceID string) (limit Money, err error) {
	if _, err := tx.Exec(ctx, "INSERT INTO ai_limits (workspace_id) VALUES ($1) ON CONFLICT DO NOTHING", workspaceID); err != nil {
		return 0, err
	}
	err = tx.QueryRow(ctx, "SELECT monthly FROM ai_limits WHERE workspace_id = $1 FOR UPDATE", workspaceID).Scan(&limit)
	return limit, err
}

// reservation is a request that was stored before it goes out.
type reservation struct {
	id    string
	model string
	price Price
	cost  Money // the highest possible one
}

// reserve stores a request with its highest possible cost, or returns a LimitError. limit comes
// from lockLimit in the same transaction. So nobody else can add to the month before this is saved.
func (s *Services) reserve(ctx context.Context, tx pgx.Tx, workspaceID, userID string, service Service, model string, most tokens, limit Money) (held reservation, err error) {
	if most.Input > longestInput {
		return held, ErrTooLong
	}
	now := s.settings.Now()
	held.model = model
	held.price, err = s.priceOf(ctx, tx, service, model, now)
	if err != nil {
		return held, err
	}
	var used Money
	if err := tx.QueryRow(ctx, "SELECT coalesce(sum(cost), 0)::bigint FROM ai_requests WHERE workspace_id = $1 AND month = $2",
		workspaceID, monthOf(now)).Scan(&used); err != nil {
		return held, err
	}
	held.cost = held.price.Cost(most)
	if held.cost > 0 && used+held.cost > limit { // what costs nothing always fits
		return held, &LimitError{Highest: held.cost, Left: max(limit-used, 0), Limit: limit}
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO ai_requests (workspace_id, user_id, month, asked_at, company, address, model, input_price, output_price, cost)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING id::text`,
		workspaceID, userID, monthOf(now), now, service.Company, service.Address, model, held.price.Input, held.price.Output, held.cost).Scan(&held.id)
	return held, err
}

// settle replaces the highest possible cost with the real one, at the price from before. If nobody
// knows the real one, the highest stays. Open pages are told in both cases, because reserve doesn't
// tell them. It asks nobody for permission: the money is gone, also if the person or the service is.
func (s *Services) settle(ctx context.Context, workspaceID string, held reservation, real spent) error {
	if held.id == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second) // the page may be closed
	defer cancel()
	cost := held.price.Cost(real.tokens)
	overcounted := cost > held.cost
	if overcounted {
		cost, real.tokens = held.cost, tokens{} // nobody knows how many there were
	}
	err := s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		if !real.known {
			return record(ctx, tx, workspaceID)
		}
		if _, err := tx.Exec(ctx, "UPDATE ai_requests SET input_tokens = $1, output_tokens = $2, cost = $3, settled = true, overcounted = $4 WHERE id = $5",
			real.Input, real.Output, cost, overcounted, held.id); err != nil {
			return err
		}
		return record(ctx, tx, workspaceID)
	})
	if err != nil {
		return fmt.Errorf("%w: %w", ErrCostNotSaved, err)
	}
	return nil
}

// LimitChangedError protects a limit that the person hasn't seen yet.
type LimitChangedError struct{ Now Money }

func (e *LimitChangedError) Error() string { return "someone changed the AI limit in the meantime" }

// PriceChangedError does the same for a price.
type PriceChangedError struct{ Now Model }

func (e *PriceChangedError) Error() string { return "someone changed the AI price in the meantime" }

// SetLimit changes the monthly limit. Requests that already went out may still end above it. saw is
// the limit that the person had before their eyes. Without it, nothing is compared.
func (s *Services) SetLimit(ctx context.Context, workspace workspaces.Workspace, userID string, monthly Money, saw *Money) error {
	if monthly < 0 || monthly > mostLimit {
		return ErrInvalidLimit
	}
	err := s.log.Save(ctx, workspace.ID, func(tx pgx.Tx) error {
		if err := lockOwner(ctx, tx, workspace.ID, userID); err != nil {
			return err
		}
		now, err := lockLimit(ctx, tx, workspace.ID)
		if err != nil {
			return err
		}
		if saw != nil && *saw != now && monthly != now { // the same again is fine, because an answer can get lost
			return &LimitChangedError{Now: now}
		}
		if _, err := tx.Exec(ctx, "UPDATE ai_limits SET monthly = $1 WHERE workspace_id = $2", monthly, workspace.ID); err != nil {
			return err
		}
		return record(ctx, tx, workspace.ID)
	})
	if err != nil {
		return fmt.Errorf("set the AI limit: %w", err)
	}
	return nil
}

// Model is one that a service offers.
type Model struct {
	Name  string
	Price *Price // nil if nobody knows it. Then the model can't be used
	Own   bool   // whether an owner entered the price
}

// priceOf returns what a model costs now, or ErrNoPrice.
func (s *Services) priceOf(ctx context.Context, tx pgx.Tx, service Service, model string, now time.Time) (price Price, err error) {
	err = tx.QueryRow(ctx, "SELECT input_price, output_price FROM ai_prices WHERE service_id = $1 AND model = $2",
		service.ID, model).Scan(&price.Input, &price.Output)
	if !errors.Is(err, pgx.ErrNoRows) {
		return price, err
	}
	price, known := s.settings.Prices(service.Company, model, now)
	if !known {
		return price, ErrNoPrice
	}
	return price, nil
}

// querier is the database, or a transaction in it.
type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// withPrices adds the prices to the names of models.
func (s *Services) withPrices(ctx context.Context, db querier, service Service, names []string) ([]Model, error) {
	own := map[string]Price{}
	rows, _ := db.Query(ctx, "SELECT model, input_price, output_price FROM ai_prices WHERE service_id = $1", service.ID) // ForEachRow reports the error
	var name string
	var price Price
	if _, err := pgx.ForEachRow(rows, []any{&name, &price.Input, &price.Output}, func() error {
		own[name] = price
		return nil
	}); err != nil {
		return nil, err
	}
	now := s.settings.Now()
	models := make([]Model, len(names))
	for i, name := range names {
		price, entered := own[name]
		known := entered
		if !entered {
			price, known = s.settings.Prices(service.Company, name, now)
		}
		models[i] = Model{Name: name, Own: entered}
		if known {
			models[i].Price = &price
		}
	}
	return models, nil
}

// SeenPrice is the price that a person had before their eyes, or nil if nobody knew it.
type SeenPrice struct{ Price *Price }

// SetPrice stores what a model costs from now on. Without a price, our own list counts again. Without
// saw, nothing is compared.
func (s *Services) SetPrice(ctx context.Context, workspace workspaces.Workspace, userID, serviceID, model string, price *Price, saw *SeenPrice) (Model, error) {
	if !modelName.MatchString(model) {
		return Model{}, ErrInvalidModel
	}
	if price != nil && (min(price.Input, price.Output) < 0 || max(price.Input, price.Output) > mostPrice) {
		return Model{}, ErrInvalidPrice
	}
	service, err := s.change(ctx, workspace.ID, userID, func(tx pgx.Tx) (string, error) {
		found, err := s.find(ctx, tx, workspace.ID, serviceID)
		if err != nil {
			return "", err
		}
		var key secrets.Text
		if key, err = s.settings.Secrets.Open(placeOf(workspace.ID, found.Service), found.sealed); err != nil {
			return "", err
		}
		if repeatsKey(key, secretPiece)(model) { // it would be stored and shown
			return "", ErrInvalidModel
		}
		if saw != nil {
			now, err := s.withPrices(ctx, tx, found.Service, []string{model}) // change locked the service
			if err != nil {
				return "", err
			}
			if !samePrice(saw.Price, now[0].Price) && !now[0].is(price) {
				return "", &PriceChangedError{Now: now[0]}
			}
		}
		if price == nil {
			_, err = tx.Exec(ctx, "DELETE FROM ai_prices WHERE service_id = $1 AND model = $2", found.ID, model)
			return found.ID, err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO ai_prices (service_id, model, input_price, output_price) VALUES ($1, $2, $3, $4)
			ON CONFLICT (service_id, model) DO UPDATE SET input_price = $3, output_price = $4`,
			found.ID, model, price.Input, price.Output)
		return found.ID, err
	})
	if err != nil {
		return Model{}, fmt.Errorf("set an AI price: %w", err)
	}
	models, err := s.withPrices(ctx, s.db, service, []string{model})
	if err != nil {
		return Model{}, fmt.Errorf("read AI prices: %w", err)
	}
	return models[0], nil
}

func samePrice(a, b *Price) bool {
	return a == b || a != nil && b != nil && *a == *b
}

// is says whether SetPrice with this price would change nothing.
func (m Model) is(price *Price) bool {
	if price == nil {
		return !m.Own
	}
	return m.Own && samePrice(m.Price, price)
}

// Use is what AI help cost in one month, as far as one person may see it.
type Use struct {
	Month                    time.Time
	Months                   []time.Time // this month, and all others with something to see, the newest first
	Limit                    *Money      // only for owners, like People
	Total                    Line
	People, Models, Services []Line // the most expensive one is first
}

// Line adds up some requests.
type Line struct {
	Name          string // of the person, the model or the service
	Service       string // only for a model
	Removed       bool   // whether the person left the workspace
	Requests      int64
	Unsettled     int64 // how many of them count with their highest possible cost, because nobody knows the real one
	Overcounted   int64 // the same, because the service said more than was possible
	Input, Output int64 // tokens, as far as known
	Cost          Money
}

func (l *Line) add(more Line) {
	l.Requests += more.Requests
	l.Unsettled += more.Unsettled
	l.Overcounted += more.Overcounted
	l.Input += more.Input
	l.Output += more.Output
	l.Cost += more.Cost
}

// Use returns one month. An empty one means now. Owners see everyone's use, and members only their own.
func (s *Services) Use(ctx context.Context, workspace workspaces.Workspace, userID string, month time.Time) (use Use, err error) {
	thisMonth := monthOf(s.settings.Now())
	if month.IsZero() {
		month = thisMonth
	}
	use.Month = month
	all := workspace.Role == workspaces.Owner
	if all {
		limit, err := s.limit(ctx, workspace.ID)
		if err != nil {
			return Use{}, fmt.Errorf("read the AI limit: %w", err)
		}
		use.Limit = &limit
	}
	const visible = " FROM ai_requests AS r WHERE r.workspace_id = $1 AND ($2 OR r.user_id = $3)"
	rows, _ := s.db.Query(ctx, "SELECT DISTINCT r.month"+visible, workspace.ID, all, userID) // CollectRows reports the error
	if use.Months, err = pgx.CollectRows(rows, pgx.RowTo[time.Time]); err != nil {
		return Use{}, fmt.Errorf("list the months of AI use: %w", err)
	}
	if !slices.ContainsFunc(use.Months, thisMonth.Equal) {
		use.Months = append(use.Months, thisMonth)
	}
	slices.SortFunc(use.Months, func(a, b time.Time) int { return b.Compare(a) })

	rows, _ = s.db.Query(ctx, `
		SELECT added.*, u.name, m.removed_at IS NOT NULL
		FROM (
			SELECT r.user_id, r.company, r.address, r.model, count(*), count(*) FILTER (WHERE NOT r.settled), count(*) FILTER (WHERE r.overcounted),
				sum(r.input_tokens)::bigint, sum(r.output_tokens)::bigint, sum(r.cost)::bigint`+visible+` AND r.month = $4
			GROUP BY r.user_id, r.company, r.address, r.model
		) AS added
		JOIN members AS m ON m.workspace_id = $1 AND m.user_id = added.user_id
		JOIN users AS u ON u.id = m.user_id`, workspace.ID, all, userID, month) // ForEachRow reports the error
	type model struct {
		company       Company
		address, name string
	}
	people, models, services := map[string]*Line{}, map[model]*Line{}, map[model]*Line{}
	var person, name string
	var removed bool
	var of model
	var line Line
	_, err = pgx.ForEachRow(rows, []any{&person, &of.company, &of.address, &of.name, &line.Requests, &line.Unsettled, &line.Overcounted, &line.Input, &line.Output, &line.Cost, &name, &removed}, func() error {
		service := Name(of.company, of.address)
		use.Total.add(line)
		addTo(people, person, Line{Name: name, Removed: removed}, line)
		addTo(models, of, Line{Name: of.name, Service: service}, line)
		addTo(services, model{company: of.company, address: of.address}, Line{Name: service}, line)
		return nil
	})
	if err != nil {
		return Use{}, fmt.Errorf("read AI use: %w", err)
	}
	if all {
		use.People = sorted(people)
	}
	use.Models, use.Services = sorted(models), sorted(services)
	return use, nil
}

// addTo adds to the line of one key, and starts it if it's new.
func addTo[K comparable](lines map[K]*Line, key K, start, more Line) {
	if lines[key] == nil {
		lines[key] = &start
	}
	lines[key].add(more)
}

func sorted[K comparable](lines map[K]*Line) []Line {
	list := make([]Line, 0, len(lines))
	for _, line := range lines {
		list = append(list, *line)
	}
	slices.SortFunc(list, func(a, b Line) int {
		return cmp.Or(cmp.Compare(b.Cost, a.Cost), cmp.Compare(a.Name, b.Name), cmp.Compare(a.Service, b.Service))
	})
	return list
}

// limit reads the monthly limit without locking it. A workspace that never needed one has the usual one.
func (s *Services) limit(ctx context.Context, workspaceID string) (limit Money, err error) {
	err = s.db.QueryRow(ctx, "SELECT monthly FROM ai_limits WHERE workspace_id = $1", workspaceID).Scan(&limit)
	if errors.Is(err, pgx.ErrNoRows) {
		return 50 * Dollar, nil // the same as in the database
	}
	return limit, err
}

// Notice tells an owner that 80% of the monthly limit is used.
type Notice struct {
	Show        bool
	Stopped     bool // what is left is too little for any request
	Month       time.Time
	Used, Limit Money
}

// Notice says whether this owner should see it. With a very small limit, no request may fit any more long
// before 80%, because each must fit with its highest possible cost. So that counts too. A running request
// doesn't count here, because it will probably cost much less than what is reserved for it, and then the
// notice would go away again.
func (s *Services) Notice(ctx context.Context, workspace workspaces.Workspace, userID string) (Notice, error) {
	if workspace.Role != workspaces.Owner {
		return Notice{}, workspaces.ErrOwnersOnly
	}
	limit, err := s.limit(ctx, workspace.ID)
	if err != nil {
		return Notice{}, fmt.Errorf("read the AI limit: %w", err)
	}
	now := s.settings.Now()
	notice := Notice{Month: monthOf(now), Limit: limit}
	var closed bool
	if err := s.db.QueryRow(ctx, `
		SELECT coalesce(sum(cost) FILTER (WHERE settled OR asked_at < $3), 0)::bigint,
			EXISTS (SELECT FROM ai_notices WHERE workspace_id = $1 AND user_id = $4 AND month = $2)
		FROM ai_requests WHERE workspace_id = $1 AND month = $2`,
		workspace.ID, notice.Month, now.Add(-lostAfter), userID).Scan(&notice.Used, &closed); err != nil {
		return Notice{}, fmt.Errorf("read AI use: %w", err)
	}
	least, err := s.leastCost(ctx, workspace.ID)
	if err != nil {
		return Notice{}, fmt.Errorf("read what AI help costs: %w", err)
	}
	notice.Stopped = least > 0 && notice.Used+least > limit
	notice.Show = !closed && limit > 0 && (notice.Used*5 >= limit*4 || notice.Stopped)
	return notice, nil
}

// leastCost returns the highest possible cost of the smallest request, for the cheapest kind of help that is
// on. Below that, nothing goes out. It's 0 if nothing is on, or if one costs nothing or has no price.
func (s *Services) leastCost(ctx context.Context, workspaceID string) (least Money, err error) {
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		for i, orders := range []string{threadOrders, draftOrders} {
			service, model, err := s.chosen(ctx, tx, workspaceID, []Kind{Summaries, Drafts}[i])
			if errors.Is(err, ErrOff) {
				continue
			}
			if err != nil {
				return err
			}
			price, err := s.priceOf(ctx, tx, service.Service, model, s.settings.Now())
			if errors.Is(err, ErrNoPrice) {
				least = 0
				return nil // that is another problem, and the page says so elsewhere
			}
			if err != nil {
				return err
			}
			_, body, err := connected{company: service.Company, base: service.Address}.question(model, orders, "", answerLength)
			if err != nil {
				return err
			}
			cost := price.Cost(highest(service.Company, body, answerLength))
			if cost == 0 {
				least = 0
				return nil
			}
			if least == 0 || cost < least {
				least = cost
			}
		}
		return nil
	})
	return least, err
}

// CloseNotice keeps the notice away from this owner until next month.
func (s *Services) CloseNotice(ctx context.Context, workspace workspaces.Workspace, userID string) error {
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if err := lockOwner(ctx, tx, workspace.ID, userID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO ai_notices (workspace_id, user_id, month) VALUES ($1, $2, $3)
			ON CONFLICT (workspace_id, user_id) DO UPDATE SET month = $3`, workspace.ID, userID, monthOf(s.settings.Now()))
		return err
	})
	if err != nil {
		return fmt.Errorf("close the AI notice: %w", err)
	}
	return nil
}
