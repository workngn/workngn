package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"

	"workbench/internal/accounts"
)

// Every session has a cookie with a name of its own: this, and a part that belongs to the session. An answer to
// an old page can arrive after someone else signed in. With one name for all, it would remove or replace the
// new person's cookie. Like this it can only touch the cookie of its own session, which has ended by then.
// Browsers that signed in before that have a cookie with only the first part. It works until they sign in again.
const sessionCookie = "workbench_session"

// cookieName tells nothing about the code, because nobody can work backwards from a hash.
func cookieName(code string) string {
	hash := sha256.Sum256([]byte("cookie " + code))
	return sessionCookie + "_" + hex.EncodeToString(hash[:8])
}

type sessionKey struct{}

// chooseSession finds the session of a request, before anything else looks for it. A late answer can leave
// the cookie of an ended session behind, so there can be several. Then the one that still works counts, and
// if two people signed in at the same moment, the last one.
func (s server) chooseSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var code string
		if codes := codesOf(r); len(codes) == 1 {
			code = codes[0]
		} else if len(codes) > 1 {
			var err error
			if code, err = s.accounts.LastSession(r.Context(), codes); err != nil {
				writeProblem(w, err)
				return
			}
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), sessionKey{}, code)))
	})
}

// sessionCode returns the secret code of the session that chooseSession found, or "" without one.
func sessionCode(r *http.Request) string {
	code, _ := r.Context().Value(sessionKey{}).(string)
	return code
}

func sessionCookies(r *http.Request) (found []*http.Cookie) {
	for _, cookie := range r.Cookies() {
		if cookie.Name == sessionCookie || strings.HasPrefix(cookie.Name, sessionCookie+"_") {
			found = append(found, cookie)
		}
	}
	return found
}

func codesOf(r *http.Request) (codes []string) {
	for _, cookie := range sessionCookies(r) {
		codes = append(codes, cookie.Value)
	}
	return codes
}

// startSession gives the browser a session that was just made, and ends the one it had before. So call it
// only after signing in succeeded. If it fails, it answers the request itself.
func (s server) startSession(w http.ResponseWriter, r *http.Request, code string) bool {
	if !s.endSessions(w, r) {
		return false
	}
	keepSession(w, r, code)
	return true
}

// endSessions signs the browser out, on the server and in the browser. Open pages hear it at once.
// If it fails, it answers the request itself.
func (s server) endSessions(w http.ResponseWriter, r *http.Request) bool {
	cookies := sessionCookies(r)
	if len(cookies) == 0 {
		return true
	}
	ended, err := s.accounts.SignOut(r.Context(), codesOf(r)...)
	if err != nil {
		writeProblem(w, err)
		return false
	}
	if ended { // otherwise a stranger with made-up cookies could keep every open page busy
		s.events.CheckAll()
	}
	for _, cookie := range cookies {
		setCookie(w, r, cookie.Name, "", -1)
	}
	return true
}

// keepSession stores the code in the browser, for as long as the session lives without being used.
func keepSession(w http.ResponseWriter, r *http.Request, code string) {
	setCookie(w, r, cookieName(code), code, int(accounts.SessionLength.Seconds()))
}

// setCookie removes the cookie if the age is negative.
func setCookie(w http.ResponseWriter, r *http.Request, name, value string, age int) {
	setCookieAt(w, r, "/", name, value, age)
}

func setCookieAt(w http.ResponseWriter, r *http.Request, path, name, value string, age int) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     path,
		MaxAge:   age,
		HttpOnly: true,                 // the page's scripts can't read it
		SameSite: http.SameSiteLaxMode, // other websites can't send it with their requests
		Secure:   r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
	})
}
