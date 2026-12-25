package accounts

import (
	"errors"
	"strings"
	"testing"
)

func TestTheFirstPersonNeedsTheSetupCode(t *testing.T) {
	t.Parallel()
	service, _ := newService(t, false)
	code, err := service.RequireSetupCode(t.Context())
	if err != nil || len(code) < 20 {
		t.Fatalf("code of %d characters, err=%v", len(code), err)
	}
	if err := service.CheckAnyAccount(t.Context()); !errors.Is(err, ErrSetupCodeNeeded) {
		t.Fatalf("an empty server says %v", err)
	}
	try := func(email, code string) error {
		_, _, err := service.SignUpFirst(t.Context(), "Ana", email, goodPassword, code)
		return err
	}
	for _, wrong := range []string{"", " ", "nope", code[1:], code + "A"} {
		if err := try("ana@example.com", wrong); !errors.Is(err, ErrWrongSetupCode) {
			t.Errorf("%d characters: err=%v", len(wrong), err)
		}
	}
	if _, _, err := service.SignUp(t.Context(), "Ana", "ana@example.com", goodPassword); !errors.Is(err, ErrWrongSetupCode) {
		t.Errorf("without a code: err=%v", err)
	}
	// People copy it with a space, or type it in small letters.
	if err := try("ana@example.com", " "+strings.ToLower(code)+"\n"); err != nil {
		t.Fatal(err)
	}
	if err := try("bo@example.com", code); !errors.Is(err, ErrSignUpClosed) {
		t.Errorf("the code works again: err=%v", err)
	}
	if err := service.CheckAnyAccount(t.Context()); err != nil {
		t.Error(err)
	}
}

// Two people know the code and use it at the same moment.
func TestTheSetupCodeMakesOneAccount(t *testing.T) {
	t.Parallel()
	service, _ := newService(t, false)
	code, err := service.RequireSetupCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	for _, email := range []string{"ana@example.com", "bo@example.com"} {
		go func() {
			_, _, err := service.SignUpFirst(t.Context(), "Someone", email, goodPassword, code)
			results <- err
		}()
	}
	first, second := <-results, <-results
	if first != nil {
		first, second = second, first
	}
	if first != nil || !errors.Is(second, ErrSignUpClosed) {
		t.Fatalf("%v and %v, want one account", first, second)
	}
}

func TestNoSetupCodeWithoutNeed(t *testing.T) {
	t.Parallel()
	open, _ := newService(t, true)
	if code, err := open.RequireSetupCode(t.Context()); code != "" || err != nil {
		t.Errorf("open sign-up: a code of %d characters, err=%v", len(code), err)
	}
	signUp(t, open)
	used, _ := newService(t, false)
	signUp(t, used)
	if code, err := used.RequireSetupCode(t.Context()); code != "" || err != nil {
		t.Errorf("with an account: a code of %d characters, err=%v", len(code), err)
	}
	if _, _, err := used.SignUpFirst(t.Context(), "Bo", "bo@example.com", goodPassword, ""); !errors.Is(err, ErrSignUpClosed) {
		t.Errorf("err=%v", err)
	}
}
