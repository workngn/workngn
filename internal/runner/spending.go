package runner

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

// keptDays is how long we remember a run, so that a server can't hand it out again.
const keptDays = 90

// errCounted says that a run has started here before. Nobody pays for the same run twice.
var errCounted = errors.New("this run has started on this computer before")

// spending counts what the runs of a day may cost. We count here and not on the server, so that the limit also
// holds if someone took the server over. A run counts with the most that any run may cost (limits.Cost) from before it starts, and with its real cost once we know that. So after a crash, or without
// a known cost, the whole amount stays. What the server names as the limit doesn't matter for that. A run
// belongs to the day on which it started, by this computer's clock.
//
// The file stays when the computer is disconnected. Otherwise connecting again would start from zero.
type spending struct {
	path string
	now  func() time.Time
	mu   sync.Mutex
}

// days holds US$ for each run's ID, for each day such as "2026-12-24".
type days map[string]map[string]float64

// from adds up a day and all later ones. There are later ones only if the clock was set back.
func (d days) from(day string) (sum float64) {
	for one, runs := range d {
		if one >= day {
			for _, cost := range runs {
				sum += cost
			}
		}
	}
	return sum
}

// create makes the file. Call it only on a computer that never counted. Later, a missing file is a problem.
func (s *spending) create() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := os.Lstat(s.path); !errors.Is(err, fs.ErrNotExist) {
		return err // it's there already
	}
	return s.save(days{})
}

// load returns all runs that we remember. Call it with the lock.
func (s *spending) load() (days, error) {
	text, err := os.ReadFile(s.path)
	if err != nil {
		return nil, s.unknown(err)
	}
	var d days
	if err := json.Unmarshal(text, &d); err != nil {
		return nil, s.unknown(err)
	}
	if d == nil {
		return nil, s.unknown(errors.New("it says nothing"))
	}
	for day, runs := range d {
		if _, err := time.Parse(time.DateOnly, day); err != nil {
			return nil, s.unknown(err)
		}
		for _, cost := range runs {
			if cost < 0 {
				return nil, s.unknown(errors.New("a cost is below zero"))
			}
		}
	}
	oldest := s.now().AddDate(0, 0, -keptDays).Format(time.DateOnly)
	maps.DeleteFunc(d, func(day string, _ map[string]float64) bool { return day < oldest })
	return d, nil
}

func (s *spending) unknown(err error) error {
	return fmt.Errorf("the file %s can't be read, so nobody knows what agents have cost today: %w. To count from zero again, write only {} into it", s.path, err)
}

func (s *spending) today() string { return s.now().Format(time.DateOnly) }

func (s *spending) save(d days) error {
	text, err := json.Marshal(d)
	if err != nil {
		return err
	}
	return replaceFile(s.path, text)
}

// reserve counts the most that a run may cost, and says if it still fits. Only then may the run start. It
// returns errCounted for a run that it knows already.
func (s *spending) reserve(run string, most float64) (fits bool, err error) {
	return s.reserveIf(run, most, func(days) bool { return true })
}

// mostAnswersADay is the part of the day's limit that answers in channels may use, so that they can't use up the
// money of the tickets.
const mostAnswersADay = 10.0

// answerKey is an answer's name in the file. It begins differently from a run's, to tell them apart.
func answerKey(id string) string { return "answer:" + id }

// reserveAnswer does the same for an answer in a channel.
func (s *spending) reserveAnswer(id string) (fits bool, err error) {
	return s.reserveIf(answerKey(id), answerCost, func(d days) bool {
		only := days{}
		for day, runs := range d {
			only[day] = maps.Clone(runs)
			maps.DeleteFunc(only[day], func(name string, _ float64) bool { return !strings.HasPrefix(name, answerKey("")) })
		}
		return only.from(s.today())+answerCost <= mostAnswersADay
	})
}

func (s *spending) reserveIf(run string, most float64, also func(days) bool) (fits bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now, err := s.limits() // as they are at this moment
	if err != nil {
		return false, err
	}
	d, err := s.load()
	if err != nil {
		return false, err
	}
	for _, runs := range d {
		if _, counted := runs[run]; counted {
			return false, errCounted
		}
	}
	today := s.today()
	if d.from(today)+most > float64(now.Day) || !also(d) {
		return false, nil
	}
	if d[today] == nil {
		d[today] = map[string]float64{}
	}
	d[today][run] = most
	if err := s.save(d); err != nil {
		return false, err
	}
	return true, nil
}

// settle replaces what we counted for a run with its real cost, on the day on which it started.
func (s *spending) settle(run string, cost float64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, err := s.load()
	if err != nil || !(cost >= 0) {
		return err
	}
	for _, runs := range d {
		if _, counted := runs[run]; counted {
			runs[run] = cost
			return s.save(d)
		}
	}
	return nil
}

// before returns what the stretches of a run before this one count. The server says it too, but the owner's limit also
// holds if the server is wrong.
func (s *spending) before(run string, stretch int) (sum float64, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, err := s.load()
	if err != nil {
		return 0, err
	}
	for _, runs := range d {
		for name, cost := range runs {
			if of, number, ok := runOf(name); ok && of == run && number < stretch {
				sum += cost
			}
		}
	}
	return sum, nil
}

// until returns the limits of now, and says when the next run can start: at the first midnight that makes enough
// room. The time is nil if one fits now.
func (s *spending) until() (limits, *time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	chosen, err := s.limits()
	if err != nil {
		return limits{}, nil, err
	}
	most, day := float64(chosen.Cost), float64(chosen.Day)
	d, err := s.load()
	if err != nil || d.from(s.today())+most <= day {
		return chosen, nil, err
	}
	now := s.now()
	maps.DeleteFunc(d, func(day string, _ map[string]float64) bool { return day < s.today() })
	full := slices.SortedFunc(maps.Keys(d), strings.Compare)
	if len(full) == 0 || full[0] != s.today() {
		full = append([]string{s.today()}, full...)
	}
	var next time.Time
	for _, one := range full {
		date, _ := time.Parse(time.DateOnly, one) // load has checked it
		next = time.Date(date.Year(), date.Month(), date.Day()+1, 0, 0, 0, 0, now.Location())
		if d.from(next.Format(time.DateOnly))+most <= day {
			break
		}
	}
	return chosen, &next, nil
}
