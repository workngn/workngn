package tickets

import (
	"math/rand/v2"
	"slices"
	"testing"
)

func TestBetween(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ above, below, want string }{
		{"", "", "nnnnnnnn"},
		{"", "nnnnnnnn", "nnnnnnnm"},                 // at the top
		{"", "nnnnnnaa", "nnnnnmzz"},                 //
		{"", "nnnnnnnnc", "nnnnnnnm"},                //
		{"nnnnnnnn", "", "nnnnnnno"},                 // at the bottom
		{"nnnnnnzz", "", "nnnnnoaa"},                 //
		{"nnnnnnna", "nnnnnnnk", "nnnnnnnf"},         // there is a letter between them
		{"nnnnnnnm", "nnnnnnnn", "nnnnnnnmn"},        // there is none, so it gets longer
		{"nnnnnnnm", "nnnnnnnmn", "nnnnnnnmg"},       //
		{"nnnnnnnm", "nnnnnnnmb", "nnnnnnnman"},      //
		{"nnnnnnnmz", "nnnnnnnn", "nnnnnnnmzn"},      //
		{"nnnnnnnmzz", "nnnnnnnnaab", "nnnnnnnmzzn"}, //
		{"nnnnnnnm", "nnnnnnnmaab", "nnnnnnnmaaan"},  //
		{"nnnnnnnmc", "nnnnnnnmcab", "nnnnnnnmcaan"}, //
	} {
		if got := between(tt.above, tt.below); got != tt.want {
			t.Errorf("between %q and %q: %q, want %q", tt.above, tt.below, got, tt.want)
		}
	}
}

// Wherever a card goes, and however often, there must be room for the next one.
func TestThereIsAlwaysRoom(t *testing.T) {
	t.Parallel()
	random := rand.New(rand.NewPCG(1, 2))
	for name, choose := range map[string]func(count int) int{
		"anywhere":     func(count int) int { return random.IntN(count + 1) },
		"at the top":   func(int) int { return 0 },
		"at the end":   func(count int) int { return count },
		"below first":  func(count int) int { return min(1, count) },
		"above last":   func(count int) int { return max(0, count-1) },
		"in one place": func(count int) int { return count / 2 },
	} {
		var column []string
		longest := 0
		for range 2000 {
			at := choose(len(column))
			above, below := "", ""
			if at > 0 {
				above = column[at-1]
			}
			if at < len(column) {
				below = column[at]
			}
			place := between(above, below)
			if place <= above || below != "" && place >= below {
				t.Fatalf("%s: %q isn't between %q and %q", name, place, above, below)
			}
			column = slices.Insert(column, at, place)
			longest = max(longest, len(place))
		}
		if limit := map[bool]int{true: 8, false: 2000}[name == "at the top" || name == "at the end"]; longest > limit {
			t.Errorf("%s: a place has %d letters", name, longest)
		}
	}
}
