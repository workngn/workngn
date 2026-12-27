package messages_test

import (
	"strings"
	"testing"
	"time"

	"workbench/internal/files"
	"workbench/internal/messages"
)

func TestCleanSearchSpelling(t *testing.T) {
	for input, want := range map[string]string{
		"ＷＥＢ‑１２":    "WEB-12",
		"İZMİR":     "iZMiR",
		"مَدْرَسَة": "مدرسة",
		"שָׁלוֹם":   "שלום",
		"がき":        "がき",
		"node。js":   "node js",
	} {
		got, err := (messages.Search{Words: input}).Clean()
		if err != nil || got.Words != want {
			t.Errorf("%q became %q, want %q (%v)", input, got.Words, want, err)
		}
	}
}

func TestSearchSpellingInFilesAndMentions(t *testing.T) {
	s := setUp(t)
	folder, err := files.OpenFolder(t.TempDir())
	must(t, err)
	uploads := files.New(s.pool, folder, 1000)
	file, err := uploads.Upload(t.Context(), s.acme, s.bo, "plan_１２.pdf", 4, strings.NewReader("text"))
	must(t, err)
	_, err = s.Send(t.Context(), s.acme, s.general, s.bo, id(1), "attached", file.ID)
	must(t, err)
	_, err = s.pool.Exec(t.Context(), "UPDATE users SET name = 'Plan １２' WHERE id = $1", s.ana)
	must(t, err)
	mention := "<@person:" + s.ana + ">"
	s.send(t, s.bo, 2, mention)
	s.send(t, s.bo, 3, "plan 12")
	s.send(t, s.bo, 4, "plan １２")
	s.send(t, s.bo, 5, "plan 13")
	s.send(t, s.bo, 6, "plan")
	s.wantFound(t, s.bo, "plan １２", "plan １２|plan 12|"+mention+"|attached")
	s.wantFound(t, s.bo, "12", "plan １２|plan 12|"+mention+"|attached")
	s.wantFound(t, s.bo, "plan 13", "plan 13")
	s.wantFound(t, s.bo, "plan １４", "")
	s.wantFound(t, s.bo, "plan １２ missing", "")
}

func TestSearchTimeWith100000Messages(t *testing.T) {
	s := setUp(t)
	_, err := s.pool.Exec(t.Context(), `
		INSERT INTO messages (workspace_id,id,channel_id,author_id,number,text)
		SELECT $1, gen_random_uuid(), $2, $3, n,
			CASE WHEN n = 1 THEN 'كتاب 42' ELSE 'The train arrived on time.' END
		FROM generate_series(1, 100000) AS n`, s.acme, s.general, s.ana)
	must(t, err)
	_, err = s.pool.Exec(t.Context(), "ANALYZE messages")
	must(t, err)
	for words, found := range map[string]bool{"كِتاب ４２": true, "TRAIN": true, "missing": false} {
		start := time.Now()
		page, err := s.Search(t.Context(), s.acme, s.bo, messages.Search{Words: words})
		elapsed := time.Since(start)
		must(t, err)
		if (len(page.Results) > 0) != found || elapsed > time.Second {
			t.Errorf("%q: %d results in %s, want found=%t within one second", words, len(page.Results), elapsed, found)
		}
	}
}

func TestSearchOrdinaryDigitsFindWideDigits(t *testing.T) {
	s := setUp(t)
	s.send(t, s.ana, 1, "Room １２ is ready.")
	s.wantFound(t, s.bo, "room 12", "Room １２ is ready.")
}
