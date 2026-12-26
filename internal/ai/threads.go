package ai

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"workbench/internal/channels"
	"workbench/internal/inbox"
	"workbench/internal/members"
	"workbench/internal/messages"
	"workbench/internal/secrets"
)

// This file sends a thread, or what is new in a channel, to an AI service. Every kind of help goes through it, so the same rules
// hold for all of them.

// MostAnswers may be on their way at once on the whole server, of every kind of help together. One
// workspace can't take all the places, because its own service could keep them for long.
const (
	MostAnswers     = 20
	MostAnswersEach = 5 // in one workspace
)

var (
	ErrOtherService   = errors.New("this kind of help uses another service than the person agreed to")
	ErrPrivate        = errors.New("this kind of AI help is off in the private channel")
	ErrNothing        = errors.New("there is nothing to send")
	ErrMessageGone    = errors.New("a message was deleted while the AI service read it")
	ErrThreadChanged  = errors.New("what the AI would get was changed before anything was sent")
	ErrAnswerRunning  = errors.New("this person already waits for an answer")
	ErrTooManyAnswers = errors.New("too many answers are on their way")
	ErrAnswersHere    = errors.New("too many answers are on their way in this workspace")
)

// WastedError means that a service was asked and can charge for it, but the person gets nothing.
type WastedError struct{ Err error }

func (e *WastedError) Error() string { return "it may have cost money: " + e.Err.Error() }
func (e *WastedError) Unwrap() error { return e.Err }

// Agreed is what the person saw when they agreed to send something. The ID alone isn't enough,
// because an owner can give a service another address. Neither is the name.
type Agreed struct{ ServiceID, Name string }

// NoAnswer means that a service was asked, but there is no summary or draft.
type NoAnswer struct {
	Kind    Kind
	Problem Problem
	Service string // its name
	Cost    bool   // whether it may have cost money anyway
}

func (e *NoAnswer) Error() string { return "no AI answer: " + string(e.Problem) }

// Words explains it to the person who asked. Only an owner can change the service.
func (e *NoAnswer) Words(isOwner bool) string {
	ask := func(member, owner string) string {
		if isOwner {
			return owner
		}
		return member
	}
	thing := e.Kind.One()
	// Some models never answer in the form that we ask for, and each try can cost money.
	another := ask("Try again, or ask an owner to choose another model.", "Try again, or choose another model on the AI help page.")
	happened, next := "gave an answer that we can't use", another
	switch e.Problem {
	case KeyRefused, NotPermitted:
		happened, next = "refused the workspace's key", ask("Ask an owner to look at it.", "Replace it on the AI help page.")
	case NoModel:
		happened, next = "doesn't offer the chosen model", ask("Ask an owner to choose another one.", "Choose another one on the AI help page.")
	case NoMoney:
		happened, next = "says that the workspace's account has no money left or reached a limit", ask("Ask an owner to check it.", "Check the account there.")
	case Busy:
		happened, next = "is overloaded", "Try again in a few minutes."
	case Failing:
		happened, next = "has a problem of its own", "Try again later."
	case NotAccepted:
		happened, next = "didn't accept the question", ask("Ask an owner to check the account there, or to choose another model.", "Check whether your account there has reached a limit. If it hasn't, choose another model on the AI help page.")
	case Unreachable:
		happened, next = "can't be reached", "Try again later."
	case TooSlow:
		happened, next = "didn't answer in time", "Try again."
	case BrokenOff:
		happened, next = "broke off in the middle of its answer", "Try again."
	case CutOff:
		happened, next = "reached our length limit before the "+thing+" was complete", another
	}
	words := e.Service + " " + happened + ". There is no " + thing + ". "
	if e.Cost {
		words += "It may still have cost money. "
	}
	return words + next
}

// errand is a text that goes to a service, and what comes back.
type errand struct {
	kind                           Kind
	workspaceID, userID, channelID string
	firstID                        string // of the thread. Without it, it's about the channel itself
	after                          int64  // for a channel: the number of the last message that isn't sent
	agreed                         Agreed

	orders  string
	replies bool // whether there must be some

	// above returns what goes before the thread. It also refuses what the person may not do. It runs
	// again right before the text goes out, and then nothing may be different. It may be nil.
	above func(ctx context.Context, tx pgx.Tx) (string, error)
	// use takes what it needs out of the answer. It returns false if that is nothing.
	use func(answer string, thread messages.ThreadText, key secrets.Text) bool
}

// text reads the messages that go to the service, as long as they fit.
func (ask errand) text(ctx context.Context, tx pgx.Tx, fits func(messages.ThreadLine) bool) (messages.ThreadText, error) {
	if ask.firstID == "" {
		return messages.ReadChannel(ctx, tx, ask.workspaceID, ask.channelID, ask.userID, ask.after, fits)
	}
	return messages.ReadThread(ctx, tx, ask.workspaceID, ask.channelID, ask.userID, ask.firstID, fits)
}

// compare says what happened since text returned these messages.
func (ask errand) compare(ctx context.Context, tx pgx.Tx, sent []messages.ThreadLine) (messages.Changes, error) {
	if ask.firstID == "" {
		return messages.CompareChannel(ctx, tx, ask.workspaceID, ask.channelID, sent)
	}
	return messages.CompareThread(ctx, tx, ask.workspaceID, ask.firstID, sent)
}

// checkChannel makes sure that the person can see the channel, and that it's public or its people turned
// this kind of help on.
func (ask errand) checkChannel(ctx context.Context, tx pgx.Tx, lock channels.Lock) (channel channels.Channel, err error) {
	channel, err = channels.Find(ctx, tx, ask.workspaceID, ask.channelID, ask.userID, lock)
	if err != nil || !channel.Private {
		return channel, err
	}
	on, err := isOnIn(ctx, tx, ask.workspaceID, channel.ID, ask.kind)
	if err == nil && !on {
		err = ErrPrivate
	}
	return channel, err
}

// delivery says what was sent.
type delivery struct {
	model    string
	thread   messages.ThreadText
	outdated bool // whether the thread changed while the AI read it
}

// send sends a text to the service that the owners chose. Only the text of a channel that this person
// can see ever goes out, and only to the service that they agreed to. A private channel must have this
// kind of help turned on. No transaction stays open meanwhile, so it checks everything again right
// before the text goes out, and once more before the person gets the answer.
func (s *Services) send(ctx context.Context, ask errand) (sent delivery, err error) {
	workspaceID, userID := ask.workspaceID, ask.userID
	done, err := s.answers.Take(workspaceID, userID)
	if err != nil {
		return delivery{}, err
	}
	defer done()
	var ready question
	var thread messages.ThreadText
	var above string
	var held reservation
	var most tokens
	var used stored // the service as it was when we asked
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := members.Lock(ctx, tx, workspaceID, userID); err != nil {
			return err
		}
		// First the channel, so that someone who can't see it learns nothing else.
		if _, err := ask.checkChannel(ctx, tx, channels.NoLock); err != nil {
			return err
		}
		if ask.above != nil { // it may lock two channels, so it comes before the lock of this one
			if above, err = ask.above(ctx, tx); err != nil {
				return err
			}
		}
		channel, err := ask.checkChannel(ctx, tx, channels.KeepOpen)
		if err != nil {
			return err
		}
		limit, err := lockLimit(ctx, tx, workspaceID) // before reading the service, because this can wait
		if err != nil {
			return err
		}
		service, model, err := s.chosen(ctx, tx, workspaceID, ask.kind)
		if err != nil {
			return err
		}
		if ask.agreed != (Agreed{service.ID, service.Name()}) {
			return ErrOtherService
		}
		used = service
		if ready.service, err = s.open(workspaceID, service); err != nil {
			return err
		}
		if thread, ready.address, ready.body, err = ask.read(ctx, tx, channel, above, ready.service, model); err != nil {
			return err
		}
		most = highest(service.Company, ready.body, answerLength)
		held, err = s.reserve(ctx, tx, workspaceID, userID, service.Service, model, most, limit)
		return err
	})
	if err != nil {
		return delivery{}, err
	}

	asking, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(s.running, cancel)()
	client := s.client
	var changed error // why nothing was sent. Only set if the problem is withheld
	client.last = func(ctx context.Context) error {
		changed = s.mayStillGo(ctx, ask, above, thread.Messages)
		return changed
	}
	text, problem, real := client.ask(asking, ready.service, ready.address, ready.body)
	if real.known {
		most = real.tokens
	}
	cost := held.price.Cost(most) > 0
	lost := func(err error) error {
		if cost {
			return &WastedError{err}
		}
		return err
	}
	if err := s.settle(ctx, workspaceID, held, real); err != nil {
		return delivery{}, lost(err)
	}
	if s.running.Err() != nil {
		return delivery{}, lost(ErrStopping)
	}
	if problem == withheld {
		return delivery{}, changed
	}
	if err := ctx.Err(); err != nil {
		return delivery{}, err // the page is gone
	}
	if problem == Works || problem == CutOff {
		if ask.use(text, thread, ready.service.key) {
			problem = Works // also if only words after the answer were cut off
		} else if problem == Works {
			problem = Unclear
		}
	}
	if err := s.remember(ctx, workspaceID, used, held.model, problem); err != nil {
		slog.Error("the state of an AI service was not saved", "error", err) // the answer matters more
	}
	if problem != Works {
		return delivery{}, &NoAnswer{Kind: ask.kind, Problem: problem, Service: ask.agreed.Name, Cost: cost}
	}
	sent = delivery{model: held.model, thread: thread}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := members.Lock(ctx, tx, workspaceID, userID); err != nil {
			return err
		}
		if _, err := channels.Find(ctx, tx, workspaceID, ask.channelID, userID, channels.KeepOpen); err != nil {
			return err
		}
		now, err := ask.compare(ctx, tx, thread.Messages)
		if err == nil && now.Gone {
			return lost(ErrMessageGone) // the answer could contain it
		}
		sent.outdated = now.Edited || now.Newer
		return err
	})
	if err != nil {
		return delivery{}, err
	}
	return sent, nil
}

// remember keeps what an answer said about the service, because owners would otherwise read "Works" while
// everyone else gets nothing. Only what an owner has to repair counts as a problem: the others pass. An
// answer ends a problem of its own model, one of the whole account, and one of a model that nothing uses any more:
// choosing another model is how an owner repairs that.
func (s *Services) remember(ctx context.Context, workspaceID string, service stored, model string, problem Problem) error {
	const update = "UPDATE ai_services SET tested_at = now(), test_model = $1, test_problem = $2 WHERE id = $3 AND key_id = $4"
	var change string
	switch problem {
	case KeyRefused, NotPermitted, NoModel, NoMoney:
		change = update
	case Works:
		// Another request may have found a problem while this one was on its way.
		change = update + ` AND test_problem <> '' AND (test_model IN ('', $1) OR test_problem IN ('key_refused', 'no_money')
			OR NOT EXISTS (SELECT FROM ai_uses AS u WHERE u.service_id = ai_services.id AND u.model = ai_services.test_model))`
	default:
		return nil
	}
	err := s.log.Save(ctx, workspaceID, func(tx pgx.Tx) error {
		done, err := tx.Exec(ctx, change, model, problem, service.ID, service.keyID) // not if the key was replaced
		if err != nil || done.RowsAffected() == 0 {
			return err
		}
		if problem == Works {
			return endProblem(ctx, tx, workspaceID, service.ID)
		}
		if err := record(ctx, tx, workspaceID); err != nil {
			return err
		}
		return inbox.AddForOwners(ctx, tx, workspaceID, inbox.AINeedsOwner, service.ID, problem.Words(service.Name()))
	})
	if err != nil {
		return fmt.Errorf("remember a problem of an AI service: %w", err)
	}
	return nil
}

// mayStillGo is the last look before a text goes out. Something can still change between this and
// the first byte, because no lock waits for another company's computer.
func (s *Services) mayStillGo(ctx context.Context, ask errand, above string, sent []messages.ThreadLine) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, err := members.Lock(ctx, tx, ask.workspaceID, ask.userID); err != nil {
			return err
		}
		if _, err := ask.checkChannel(ctx, tx, channels.NoLock); err != nil {
			return err
		}
		if ask.above != nil {
			if now, err := ask.above(ctx, tx); err != nil {
				return err
			} else if now != above {
				return ErrThreadChanged
			}
		}
		channel, err := ask.checkChannel(ctx, tx, channels.KeepOpen)
		if err != nil {
			return err
		}
		if channel.Private { // an owner may be ending it right now, and waited for the first look. Let them go first
			if _, err := tx.Exec(ctx, "SELECT FROM ai_limits WHERE workspace_id = $1 FOR SHARE", ask.workspaceID); err != nil {
				return err
			}
			if on, err := isOnIn(ctx, tx, ask.workspaceID, channel.ID, ask.kind); err != nil {
				return err
			} else if !on {
				return ErrPrivate
			}
		}
		service, _, err := s.chosen(ctx, tx, ask.workspaceID, ask.kind)
		if err != nil {
			return err
		}
		if ask.agreed != (Agreed{service.ID, service.Name()}) {
			return ErrOtherService
		}
		now, err := ask.compare(ctx, tx, sent)
		if err == nil && (now.Gone || now.Edited) {
			return ErrThreadChanged
		}
		return err
	})
}

// question is everything that a request needs.
type question struct {
	service connected
	address string
	body    []byte
}

// read reads as much of a thread as fits into one request, and writes the request. The
// caller already holds the channel from checkChannel, so nothing in the thread changes meanwhile.
func (ask errand) read(ctx context.Context, tx pgx.Tx, channel channels.Channel, above string, service connected, model string) (thread messages.ThreadText, address string, body []byte, err error) {
	_, empty, err := service.question(model, ask.orders, above, answerLength)
	if err != nil {
		return messages.ThreadText{}, "", nil, err
	}
	left := longestInput - len(empty)
	thread, err = ask.text(ctx, tx, func(line messages.ThreadLine) bool {
		// Its real number comes later, and is never longer than this one.
		left -= sizeInBody(questionLine(longestInput, line))
		return left >= 0
	})
	switch {
	case err != nil:
		return messages.ThreadText{}, "", nil, err
	case !thread.Public && !channel.Private: // checked again right where the text comes from
		return messages.ThreadText{}, "", nil, ErrPrivate
	case ask.replies && thread.Replies == 0:
		return messages.ThreadText{}, "", nil, ErrNothing
	case ask.replies && !slices.ContainsFunc(thread.Messages, func(line messages.ThreadLine) bool { return line.Reply }):
		return messages.ThreadText{}, "", nil, ErrTooLong
	case len(thread.Messages) == 0 && left < 0:
		return messages.ThreadText{}, "", nil, ErrTooLong
	case len(thread.Messages) == 0:
		return messages.ThreadText{}, "", nil, ErrNothing
	}
	var text strings.Builder
	for i, line := range thread.Messages {
		text.WriteString(questionLine(i+1, line))
	}
	address, body, err = service.question(model, ask.orders, above+text.String(), answerLength)
	return thread, address, body, err
}
