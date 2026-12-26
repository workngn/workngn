package tool

// Tokens is how much a model read and wrote. The coding tool or our relay counts it, and we never do. Where one
// is missing, nobody knows it, which isn't the same as nothing.
type Tokens struct {
	Input  int64 // all that went to the model, also what the service still had
	Cached int64 // the part of it that the service still had from an earlier request
	Output int64 // with what the model thinks
}

// mostTokens is more than any run can use. The server takes no more either.
const mostTokens = 10_000_000_000

func (t Tokens) good() bool {
	return min(t.Input, t.Cached, t.Output) >= 0 && max(t.Input, t.Output) <= mostTokens && t.Cached <= t.Input
}

// Add puts the tokens of one more request to the others.
func (t *Tokens) Add(more Tokens) {
	t.Input, t.Cached, t.Output = t.Input+more.Input, t.Cached+more.Cached, t.Output+more.Output
}

// Since takes off what earlier runs of a session used. If that is missing, or more than there is now, nobody knows
// what is left.
func (t Tokens) Since(before *Tokens) *Tokens {
	if before == nil {
		return nil
	}
	left := Tokens{t.Input - before.Input, t.Cached - before.Cached, t.Output - before.Output}
	if !left.good() {
		return nil
	}
	return &left
}
