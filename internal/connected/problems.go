package connected

// Problem says why a tool didn't give us its actions. We never store, show or log what it said itself,
// because it can repeat a part of the key.
type Problem string

const (
	Works        Problem = "" // no problem
	KeyRefused   Problem = "key_refused"
	NotPermitted Problem = "not_permitted"
	Busy         Problem = "busy"
	Failing      Problem = "failing"
	Moved        Problem = "moved"
	Unreachable  Problem = "unreachable"
	TooSlow      Problem = "too_slow"
	TooMuch      Problem = "too_much"
	NoActions    Problem = "no_actions"
	RepeatsKey   Problem = "repeats_key"
	Unclear      Problem = "unclear"
)

// Words explains a problem to an owner: what happened, then what to do. name is what they call the tool.
func (p Problem) Words(name string) string {
	switch p {
	case Works:
		return ""
	case KeyRefused:
		return name + " refused the key, or wants one. Check that you copied all of it, or make a new one there. Tools that only offer a sign-in in the browser don't work here yet."
	case NotPermitted:
		return name + " doesn't allow this key to see its actions. Check there what the key may do."
	case Busy:
		return name + " is busy. Try again in a few minutes."
	case Failing:
		return name + " has a problem of its own. Try again later."
	case Moved:
		return name + " sent us on to another address. We don't follow that, because the key would go along. Remove the tool, then add it with its new address."
	case Unreachable:
		// The same for every reason. "It leads inside our network" would tell which names exist there.
		return name + " can't be reached safely. Check the address, then try again. If the tool is in your own network, the server's administrator must allow it with TOOLS_LOCAL_ADDRESSES."
	case TooSlow:
		return name + " didn't answer in time. Try again later."
	case TooMuch:
		return name + " sent a list of actions that is too long for us."
	case NoActions:
		return name + " answered, but it has no actions for this key."
	case RepeatsKey:
		return name + " sent the key back in its list of actions. We stored nothing of that, because others would see the key. Make a new key there, and ask whoever runs the tool."
	default:
		return name + " answered in a way we don't understand. Check that this is its address for MCP. It often ends in /mcp."
	}
}
