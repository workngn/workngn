package httpapi

import (
	"strings"
	"testing"
	"time"

	"workbench/internal/api"
)

func TestChangeOwnName(t *testing.T) {
	t.Parallel()
	ana, bo, acme, general := twoInAcmeWith(t, time.Hour)
	const path = "/api/v1/me/name"
	const change = `{"name":"  Beau  "}`
	ana.another().expect("PUT", path, change, 401, "not_signed_in")
	bo.expect("PUT", path, `{"name":"Beau","id":"`+ana.members(acme)["Ana"].Id+`"}`, 400, "invalid_request")
	for _, name := range []string{"", "  ", "\u200b", "A\\nB", strings.Repeat("é", 81)} {
		bo.expect("PUT", path, `{"name":"`+name+`"}`, 400, "The name needs a visible character, and at most 80 in all.")
	}
	bo.expect("POST", general+"/messages", newMessage(1, "Hi"), 201, "")
	other := "/api/v1/workspaces/" + bo.createWorkspace("Other")
	first, second := ana.watch(acme, ""), bo.watch(other, "")
	first.next()
	second.next()
	bo.expect("PUT", path, change, 200, `"name":"Beau"`)
	if first.next().Kind != api.MembersChanged || second.next().Kind != api.MembersChanged {
		t.Fatal("both workspaces should hear about the name")
	}
	bo.expect("PUT", path, change, 200, `"name":"Beau"`)
	ana.expect("GET", "/api/v1/me", "", 200, `"name":"Ana"`)
	ana.expect("GET", general+"/messages", "", 200, `"name":"Beau"`)
	bo.expect("GET", other+"/members", "", 200, `"name":"Beau"`)
}

func TestChangeNameOfAnAccountWithOnlyAName(t *testing.T) {
	t.Parallel()
	app := startedByTheApp(t)
	app.openInApp("Ana")
	const path = "/api/v1/me/name"
	app.expect("PUT", path, `{"name":""}`, 400, "The name needs a visible character, and at most 80 in all.")
	app.expect("PUT", path, `{"name":"Anna"}`, 200, `"name":"Anna"`)
	app.expect("GET", "/api/v1/me", "", 200, `"email":""`)
	app.openInApp("Ana") // the app still opens the same account, and it keeps its new name
	app.expect("GET", "/api/v1/me", "", 200, `"name":"Anna"`)
}
