package messages_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"workbench/internal/files"
	"workbench/internal/messages"
)

// finds returns the texts that a person finds, newest first.
func (s setup) finds(t *testing.T, person string, search messages.Search) string {
	t.Helper()
	page, err := s.Search(t.Context(), s.acme, person, search)
	must(t, err)
	var all []string
	for _, one := range page.Results {
		if one.ChannelID == "" {
			t.Errorf("%+v has no channel", one)
		}
		all = append(all, one.Message.Text)
	}
	return strings.Join(all, "|")
}

func (s setup) wantFound(t *testing.T, person, words, want string) {
	t.Helper()
	if got := s.finds(t, person, messages.Search{Words: words}); got != want {
		t.Errorf("%q finds %q, want %q", words, got, want)
	}
}

func TestSearchFindsWords(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	bo := "<@person:" + s.bo + ">"
	for n, text := range []string{
		"The **Login** fails", "login works again", "Über den Wolken", "see https://example.com/some-page and/or a@example.org",
		"APP-12 isn't done", bo + " look", "<@channel> look", "<b>bold</b> snake_case", "日本語の文章", "がきとかき",
	} {
		s.send(t, s.ana, n+1, text)
	}
	for words, want := range map[string]string{
		"login":           "login works again|The **Login** fails", // newest first, in any case
		"LOG":             "login works again|The **Login** fails", // the beginning of a word
		"ogin":            "",
		"login fails":     "The **Login** fails", // all of them
		"fails, (login)!": "The **Login** fails",
		"über wolk":       "Über den Wolken",
		"uber":            "Über den Wolken", // without the accent
		"lögin":           "login works again|The **Login** fails",
		"がき":              "がきとかき", // other scripts keep their signs
		"かき":              "",
		"some-page":       "see https://example.com/some-page and/or a@example.org",
		"page":            "see https://example.com/some-page and/or a@example.org",
		"or":              "see https://example.com/some-page and/or a@example.org",
		"a@example.org":   "see https://example.com/some-page and/or a@example.org",
		"app-12":          "APP-12 isn't done",
		"12":              "APP-12 isn't done",
		"isn't":           "APP-12 isn't done",
		"look":            "<@channel> look|" + bo + " look",
		"person":          "", // the page shows a name there
		"channel":         "",
		s.bo[:8]:          "",
		"bold":            "<b>bold</b> snake_case",
		"case":            "<b>bold</b> snake_case",
		"日本":              "日本語の文章",
		"login | works":   "login works again", // no language for searching, only words
		"login:* & !x":    "",
		"' \\ ":           "",
		"!!!":             "",
		"\x00login\xff":   "login works again|The **Login** fails",
	} {
		s.wantFound(t, s.bo, words, want)
	}
	if _, err := s.Search(t.Context(), s.acme, s.bo, messages.Search{Words: strings.Repeat("ä", 201)}); !errors.Is(err, messages.ErrLongSearch) {
		t.Error(err)
	}
}

// People remember what a file is called, and often wrote nothing beside it.
func TestSearchFindsTheNamesOfFiles(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	folder, err := files.OpenFolder(t.TempDir())
	must(t, err)
	uploads := files.New(s.pool, folder, 1000)
	upload := func(name string) string {
		t.Helper()
		file, err := uploads.Upload(t.Context(), s.acme, s.bo, name, 6, strings.NewReader("hidden"))
		must(t, err)
		return file.ID
	}
	secret, err := s.channels.CreatePrivate(t.Context(), s.acme, s.bo, "secret")
	must(t, err)
	send := func(channel string, n int, text string, ids ...string) {
		t.Helper()
		_, err := s.Send(t.Context(), s.acme, channel, s.bo, id(n), text, ids...)
		must(t, err)
	}
	send(s.general, 1, "prices, first try", upload("Preise 2027 – U\u0308bersicht.csv"), upload("prices_old.csv"))
	send(s.general, 2, "prices without a file")
	send(secret.ID, 3, "only for us", upload("prices secret.csv"))
	upload("prices never sent.csv")

	for words, want := range map[string]string{
		"übersicht":    "prices, first try", // a Mac wrote the ü as two signs
		"ubersicht":    "prices, first try",
		"preise 2027":  "prices, first try",
		"csv":          "only for us|prices, first try", // once, although two files fit
		"prices":       "only for us|prices without a file|prices, first try",
		"never":        "",
		"hidden":       "", // what is in a file isn't searched
		"preise first": "", // half in the name and half in the text
	} {
		s.wantFound(t, s.bo, words, want)
	}
	s.wantFound(t, s.ana, "secret", "") // she isn't in the channel
	s.wantFound(t, s.ana, "csv", "prices, first try")
	s.wantFound(t, s.cy, "csv", "prices, first try") // a stranger, see below

	page, err := s.Search(t.Context(), s.acme, s.bo, messages.Search{Words: "csv", Scope: &messages.Scope{PrivateID: secret.ID}})
	if err != nil || len(page.Results) != 0 {
		t.Errorf("an agent finds %+v, %v", page, err)
	}
	must(t, s.Delete(t.Context(), s.acme, s.general, id(1), s.bo))
	s.wantFound(t, s.bo, "preise", "")
}

func TestSearchKnowsOnlyTheNewestText(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "an apple")
	s.send(t, s.ana, 2, "a pear")
	s.reply(t, s.bo, 2, 3, "a plum in the thread")
	s.edit(t, s.ana, 1, "an orange")
	s.wantFound(t, s.bo, "apple", "")
	s.wantFound(t, s.bo, "orange", "an orange")
	s.wantFound(t, s.bo, "plum", "a plum in the thread")
	s.remove(t, 2) // its line stays, because of the reply
	s.wantFound(t, s.bo, "pear", "")
	if got := s.finds(t, s.bo, messages.Search{PersonID: s.ana}); got != "an orange" {
		t.Errorf("found %q", got)
	}
	var words string
	must(t, s.pool.QueryRow(t.Context(), "SELECT words::text FROM messages WHERE id = $1", id(2)).Scan(&words))
	if words != "" {
		t.Errorf("the database still knows %q", words)
	}
	must(t, s.notice(t, s.ana, s.general, "", "Ana created a kiwi"))
	s.wantFound(t, s.bo, "kiwi", "")
}

func TestSearchByPersonChannelAndDate(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	app := s.channel(t, "app")
	s.send(t, s.ana, 1, "plan one")
	s.send(t, s.bo, 2, "plan two")
	_, err := s.Send(t.Context(), s.acme, app, s.ana, id(3), "plan three")
	must(t, err)
	day := func(d int) time.Time { return time.Date(2026, 5, d, 0, 0, 0, 0, time.UTC) }
	for n := 1; n <= 3; n++ {
		_, err := s.pool.Exec(t.Context(), "UPDATE messages SET sent_at = $1 WHERE id = $2", day(n), id(n))
		must(t, err)
	}
	for want, search := range map[string]messages.Search{
		"plan three|plan one": {Words: "plan", PersonID: s.ana},
		"plan three":          {ChannelID: app},
		"plan two":            {Words: "plan", ChannelID: s.general, PersonID: s.bo},
		"plan three|plan two": {From: day(2)},
		"plan one":            {Until: day(2)}, // the end itself doesn't count
		"":                    {},              // asks for nothing
	} {
		if got := s.finds(t, s.bo, search); got != want {
			t.Errorf("%+v finds %q, want %q", search, got, want)
		}
	}
	for _, bad := range []messages.Search{{PersonID: "ana"}, {ChannelID: "app"}, {Words: "plan", Before: -1}} {
		if _, err := s.Search(t.Context(), s.acme, s.bo, bad); !errors.Is(err, messages.ErrInvalidID) && !errors.Is(err, messages.ErrInvalidNumber) {
			t.Errorf("%+v: %v", bad, err)
		}
	}
}

func TestSearchComesInPages(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	for n := 1; n <= 120; n++ {
		s.send(t, s.ana, n, fmt.Sprintf("note %d", n))
	}
	search, next := messages.Search{Words: "note"}, 120
	for _, want := range []int{50, 50, 20} {
		page, err := s.Search(t.Context(), s.acme, s.bo, search)
		must(t, err)
		if len(page.Results) != want || page.Earlier != (want == 50) {
			t.Fatalf("%d results, earlier: %v", len(page.Results), page.Earlier)
		}
		for _, one := range page.Results {
			if one.Message.Text != fmt.Sprintf("note %d", next) {
				t.Fatalf("%q instead of %d", one.Message.Text, next)
			}
			search.Before = one.Message.Number
			next--
		}
	}
}

// The most important test here: nobody finds what they can't see, whatever they ask for.
func TestSearchShowsOnlyWhatThePersonMaySee(t *testing.T) {
	t.Parallel()
	s := setUp(t) // Ana is the owner
	dee := s.person(t, "dee")
	secret, err := s.channels.CreatePrivate(t.Context(), s.acme, s.bo, "secret")
	must(t, err)
	inSecret, talk := s, s.direct(t, s.bo, dee)
	inSecret.general = secret.ID
	s.send(t, s.bo, 1, "treasure for all")
	inSecret.send(t, s.bo, 2, "treasure in the channel")
	inSecret.reply(t, s.bo, 2, 3, "treasure in a thread")
	talk.send(t, s.bo, 4, "treasure in the conversation")
	_, err = s.Send(t.Context(), s.other, s.otherGeneral, s.cy, id(5), "treasure elsewhere")
	must(t, err)

	want := func(person, all string) {
		t.Helper()
		s.wantFound(t, person, "treasure", all)
		if got := s.finds(t, person, messages.Search{PersonID: s.bo}); got != all {
			t.Errorf("everything from Bo: %q, want %q", got, all)
		}
		// Asking for a hidden place gives the same as one that doesn't exist.
		for place, text := range map[string]string{secret.ID: "treasure in the channel", talk.general: "treasure in the conversation"} {
			for _, search := range []messages.Search{{ChannelID: place}, {ChannelID: place, Words: "treasure"}} {
				page, err := s.Search(t.Context(), s.acme, person, search)
				if err != nil || (len(page.Results) > 0) != strings.Contains(all, text) || page.Earlier {
					t.Errorf("%s: %+v %v", text, page, err)
				}
			}
		}
	}
	want(s.bo, "treasure in the conversation|treasure in a thread|treasure in the channel|treasure for all")
	want(dee, "treasure in the conversation|treasure for all")
	want(s.ana, "treasure for all") // owners get no exception
	want(s.cy, "treasure for all")  // a stranger. Only the check for the workspace keeps them out of what is public
	if got := s.finds(t, s.bo, messages.Search{ChannelID: s.otherGeneral}); got != "" {
		t.Errorf("from another workspace: %q", got)
	}

	s.goAway(t, dee)
	want(dee, "treasure for all")
	s.goAway(t, s.bo)
	want(s.bo, "treasure for all")
	s.comeBack(t, s.bo)
	want(s.bo, "treasure in the conversation|treasure for all") // not in the channel any more
}

func TestSearchFindsArchivedMessages(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	channel := s.channel(t, "plans")
	_, err := s.Send(t.Context(), s.acme, channel, s.ana, id(1), "summer plans")
	must(t, err)
	_, err = s.channels.Archive(t.Context(), s.acme, channel, s.ana)
	must(t, err)
	s.wantFound(t, s.bo, "summer", "summer plans")
}

// The page shows a mention as a name, so people look for the name. The text only has an ID.
func TestSearchFindsMentionsByName(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	rename := func(person, name string) {
		t.Helper()
		_, err := s.pool.Exec(t.Context(), "UPDATE users SET name = $2 WHERE id = $1", person, name)
		must(t, err)
	}
	rename(s.ana, "Ána Lopez")
	rename(s.bo, "Bo Lopez")
	rename(s.cy, "Cyrus") // of another workspace
	calls := func(person string) string { return "<@person:" + person + ">" }
	ana, both, stranger := "ask "+calls(s.ana)+" about refunds", calls(s.bo)+" and "+calls(s.ana), "ask "+calls(s.cy)+" about refunds"
	s.send(t, s.bo, 1, ana)
	s.send(t, s.bo, 2, both)
	s.send(t, s.bo, 3, stranger)
	s.send(t, s.bo, 4, "Ana wrote about refunds")

	want := func(all map[string]string) {
		t.Helper()
		for words, found := range all {
			s.wantFound(t, s.bo, words, found)
		}
	}
	want(map[string]string{
		"Ana refunds":   "Ana wrote about refunds|" + ana, // as a mention or as a word
		"ÁNA":           "Ana wrote about refunds|" + both + "|" + ana,
		"an":            "Ana wrote about refunds|" + both + "|" + ana,
		"lop":           both + "|" + ana,
		"bo ana":        both,
		"bo refunds":    "",
		"opez":          "",
		"cyrus":         "", // the page only says "someone", so the search doesn't tell either
		"cyrus refunds": "",
		s.ana[:8]:       "",
	})

	var agent string
	must(t, s.pool.QueryRow(t.Context(), `
		WITH c AS (INSERT INTO computers (workspace_id, user_id, name, system, version, key_hash) VALUES ($1, $2, 'Mac', 'macOS', '1', 'x') RETURNING id)
		INSERT INTO agents (id, workspace_id, owner_id, computer_id, name, instructions) SELECT gen_random_uuid(), $1, $2, id, 'Rex', '' FROM c RETURNING id::text`,
		s.acme, s.bo).Scan(&agent))
	s.send(t, s.bo, 5, "<@agent:"+agent+"> did it")
	want(map[string]string{"rex did": "<@agent:" + agent + "> did it", "agent": "", agent[:8]: ""})

	rename(s.ana, "Eva Lopez")
	want(map[string]string{"eva": both + "|" + ana, "ana": "Ana wrote about refunds"})
	s.goAway(t, s.bo)
	s.wantFound(t, s.ana, "bo", both) // the page still shows the name
	s.comeBack(t, s.bo)

	_, err := s.Edit(t.Context(), s.acme, s.general, id(1), s.bo, "ask nobody")
	must(t, err)
	want(map[string]string{"eva": both})
	must(t, s.Delete(t.Context(), s.acme, s.general, id(2), s.bo))
	want(map[string]string{"eva": ""})
}

func TestSearchHidesMentionsFromOthers(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	dee := s.person(t, "dee")
	secret, err := s.channels.CreatePrivate(t.Context(), s.acme, s.bo, "secret")
	must(t, err)
	inSecret, talk := s, s.direct(t, s.bo, dee)
	inSecret.general = secret.ID
	text := "<@person:" + s.ana + "> gets it"
	inSecret.send(t, s.bo, 1, text)
	talk.send(t, s.bo, 2, text)
	_, err = s.Send(t.Context(), s.other, s.otherGeneral, s.cy, id(3), text)
	must(t, err)

	s.wantFound(t, s.bo, "ana", text+"|"+text)
	s.wantFound(t, dee, "ana", text)
	s.wantFound(t, s.ana, "ana", "") // not even if it's about her
	s.wantFound(t, s.cy, "ana", "")
	page, err := s.Search(t.Context(), s.other, s.cy, messages.Search{Words: "ana"})
	if err != nil || len(page.Results) != 0 {
		t.Errorf("the other workspace, which doesn't have her: %+v, %v", page, err)
	}
	page, err = s.Search(t.Context(), s.acme, s.bo, messages.Search{Words: "ana", Scope: &messages.Scope{PrivateID: secret.ID}})
	if err != nil || len(page.Results) != 0 {
		t.Errorf("an agent finds %+v, %v", page, err)
	}
}

func TestSearchPunctuationAndQuotes(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	const text = "C++ node.js e-mail it's #shop https://example.com/pay"
	s.send(t, s.ana, 1, text)
	for _, words := range []string{"C++", "node.js", "e-mail", "it's", "#shop", "https://example.com/pay", `"shop node"`, "c"} {
		s.wantFound(t, s.bo, words, text)
	}
	s.wantFound(t, s.bo, `"node missing"`, "")
	s.wantFound(t, s.bo, "   ", "")
}

func TestSearchSharedReplyAfterAuthorLeaves(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	s.send(t, s.ana, 1, "Question")
	_, err := s.SendReply(t.Context(), s.acme, s.general, s.bo, id(1), id(2), "Decision", true)
	must(t, err)
	s.goAway(t, s.bo)
	page, err := s.Search(t.Context(), s.acme, s.ana, messages.Search{Words: "decision"})
	must(t, err)
	if len(page.Results) != 1 || page.Results[0].Message.ThreadID != id(1) || page.Results[0].Message.ID != id(2) {
		t.Errorf("want the reply once in its original thread, got %+v", page.Results)
	}
}

func TestSearchFileWithoutText(t *testing.T) {
	t.Parallel()
	s := setUp(t)
	folder, err := files.OpenFolder(t.TempDir())
	must(t, err)
	file, err := files.New(s.pool, folder, 1000).Upload(t.Context(), s.acme, s.bo, "Budget.csv", 6, strings.NewReader("hidden"))
	must(t, err)
	_, err = s.Send(t.Context(), s.acme, s.general, s.bo, id(1), "", file.ID)
	must(t, err)
	page, err := s.Search(t.Context(), s.acme, s.ana, messages.Search{Words: "budget"})
	must(t, err)
	if len(page.Results) != 1 || page.Results[0].Message.ID != id(1) {
		t.Errorf("want the message with only a file, got %+v", page.Results)
	}
}
