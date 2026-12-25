package ai

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
)

// Problem says why a service didn't help. We never store, show or log what a service itself
// said, because it can repeat part of the key.
type Problem string

const (
	Works        Problem = "" // no problem
	KeyRefused   Problem = "key_refused"
	NotPermitted Problem = "not_permitted"
	NoModel      Problem = "no_model"
	NoMoney      Problem = "no_money"
	Busy         Problem = "busy"
	Failing      Problem = "failing"
	NotAccepted  Problem = "not_accepted"
	Unreachable  Problem = "unreachable"
	TooSlow      Problem = "too_slow"
	BrokenOff    Problem = "broken_off" // the connection ended in the middle of the answer
	Unclear      Problem = "unclear"
	CutOff       Problem = "cut_off" // the answer reached the length that we allow. Never for a test
)

// Words explains a problem to an owner: what happened, then what to do. name is the service's name.
func (p Problem) Words(name string) string {
	switch p {
	case Works:
		return ""
	case KeyRefused:
		return name + " refused the key. Check that you copied all of it, or make a new one there."
	case NotPermitted:
		return name + " doesn't allow this key to do that. Check there what the key may do."
	case NoModel:
		return name + " doesn't offer this model to your key. Choose another model."
	case NoMoney:
		return name + " says that the money is used up or a limit is reached. Check your account there."
	case Busy:
		return name + " is busy, or your account there sent too much at once. Try again in a few minutes."
	case Failing:
		return name + " has a problem of its own. Try again later."
	case NotAccepted:
		return name + " didn't accept the question. Your account there may have reached a limit, so check that first. If it hasn't, choose another model, because this one may not answer with text."
	case Unreachable:
		// The same for every reason. "It leads inside our network" would tell which names exist there.
		return name + " can't be reached safely. Check the address, then try again. If the service is in your own network, the server's administrator must allow it with AI_LOCAL_SERVICES."
	case BrokenOff:
		return name + " broke off in the middle of its answer. Try again."
	case TooSlow:
		return name + " didn't answer in time. Try again, or choose another model."
	default:
		return name + " answered in a way we don't understand. Check that the address is the one for its OpenAI format. It often ends in /v1."
	}
}

// UnsafeAddressWords is only for an address of numbers, which says nothing about the network.
const UnsafeAddressWords = "The server may not connect to this address. Use a public address that starts with https://, or ask the server's administrator to allow it with AI_LOCAL_SERVICES."

// moneyCodes mean that the account can't pay, whatever the status of the answer is.
var moneyCodes = []string{"credit_balance_exhausted", "insufficient_quota", "billing_error"}

func problemFromStatus(status int, answer []byte) Problem {
	codes := codesIn(answer)
	switch {
	case status == http.StatusPaymentRequired, slices.ContainsFunc(codes, func(code string) bool {
		return slices.Contains(moneyCodes, code) || strings.Contains(code, "spend_limit")
	}):
		return NoMoney
	case status == http.StatusUnauthorized, slices.Contains(codes, "API_KEY_INVALID"): // Google sends that with 400
		return KeyRefused
	case status == http.StatusForbidden:
		return NotPermitted
	case status == http.StatusNotFound && slices.ContainsFunc(codes, func(code string) bool {
		return code == "model_not_found" || code == "not_found_error" || code == "NOT_FOUND"
	}):
		return NoModel
	case status == http.StatusTooManyRequests, status == http.StatusServiceUnavailable, status == 529: // Anthropic: overloaded
		return Busy
	case status == http.StatusGatewayTimeout, slices.Contains(codes, "timeout_error"): // Anthropic also sends that with 500
		return TooSlow
	case status >= 500:
		return Failing
	case status == http.StatusBadRequest, status == http.StatusUnprocessableEntity:
		return NotAccepted
	default: // also a redirect
		return Unclear
	}
}

// codesIn collects the short codes in an error, wherever the company puts them. They are only
// compared with codes we know.
func codesIn(answer []byte) (codes []string) {
	var all any
	if json.Unmarshal(answer, &all) != nil {
		return nil
	}
	var look func(value any)
	look = func(value any) {
		switch value := value.(type) {
		case []any:
			for _, inner := range value {
				look(inner)
			}
		case map[string]any:
			for name, inner := range value {
				if code, isText := inner.(string); isText && slices.Contains([]string{"type", "code", "status", "reason", "error_code"}, name) {
					codes = append(codes, code)
				}
				look(inner)
			}
		}
	}
	look(all)
	return codes
}
