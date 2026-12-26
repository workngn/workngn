package mail

import (
	"errors"
	"net/textproto"
	"strings"
	"testing"
)

func TestRefusalDetails(t *testing.T) {
	for _, code := range []int{421, 550, 552} {
		raw := &textproto.Error{Code: code, Msg: "MARK@example.com MARKlink"}
		err := deliveryError("the text", raw, explain(raw))
		refused, ok := errors.AsType[*Refusal](err)
		if !ok || refused.Code() != code || refused.Part() != "the text" || strings.Contains(err.Error(), "MARK") || errors.Is(err, ErrTemporary) != (code == 421) {
			t.Error("lost refusal details, exposed private text or changed retry behavior")
		}
	}
}
