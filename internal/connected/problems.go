package connected

import "slices"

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

	// About a sign-in in the browser.
	SignInNeeded  Problem = "sign_in_needed" // the tool offers one, and got no key
	SignInEnded   Problem = "sign_in_ended"  // it doesn't take the one that we have
	NoSignIn      Problem = "no_sign_in"
	NotKnownThere Problem = "not_known_there" // no person reads it: they get a form instead
)

// NeedOwner are the problems that stay until an owner of the workspace does something. The others can pass by themselves.
var NeedOwner = []Problem{KeyRefused, NotPermitted, Moved, RepeatsKey, SignInNeeded, SignInEnded, NoSignIn}

// NeedsOwner is what others than owners may hear about a problem.
func (p Problem) NeedsOwner() bool { return slices.Contains(NeedOwner, p) }

// needsOwner is what everybody hears then: in the inbox, and in other words that begin the same on the page of an
// agent, in the question before a start and in the log of a run. It never has anything that the tool said.
func needsOwner(name string) string {
	return name + " doesn't work until an owner of the workspace puts it right under Connected tools. Agents work without it."
}

// Words explains a problem to an owner: what happened, then what to do. name is what they call the tool.
func (p Problem) Words(name string) string {
	switch p {
	case Works:
		return ""
	case KeyRefused:
		return name + " refused the key, or wants one. Check that you copied all of it, or make a new one there. If it offers a sign-in in the browser, take the key away and check the tool again."
	case NotPermitted:
		return name + " doesn't allow this key or account to see its actions. Check there what it may do."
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
	case SignInNeeded:
		return name + " wants you to sign in there, or a key."
	case SignInEnded:
		return name + " doesn't accept the sign-in any more. Sign in again. Until then, agents can't use it."
	case NoSignIn:
		return name + " doesn't offer a sign-in that Workngn can use. If it has keys, use one of those."
	default:
		return name + " answered in a way we don't understand. Check that this is its address for MCP. It often ends in /mcp."
	}
}
