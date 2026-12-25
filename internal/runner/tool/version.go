package tool

import (
	"slices"
	"strconv"
	"strings"
)

// Older compares versions such as 2.1.358. What isn't a version counts as older.
func Older(version, than string) bool {
	numbers := func(text string) (all []int) {
		text, _, _ = strings.Cut(text, "-")
		for part := range strings.SplitSeq(text, ".") {
			n, err := strconv.Atoi(part)
			if err != nil {
				return nil
			}
			all = append(all, n)
		}
		return all
	}
	return slices.Compare(numbers(version), numbers(than)) < 0
}
