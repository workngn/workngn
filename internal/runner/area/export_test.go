package area

// LightRules are the rules of the light area as the runner at this place writes them.
func (l Local) LightRules(home, running string) (string, error) { return l.light(home, running) }
