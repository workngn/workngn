package tickets_test

import (
	"slices"
	"testing"

	"workbench/internal/messages"
	"workbench/internal/tickets"
)

// Check the same sentence through both searches. A change in either direction
// deserves a look, including when we start finding words inside other words.
func TestSearchLanguages(t *testing.T) {
	s := setUp(t)
	for _, row := range []struct{ kind, sentence, found, missed string }{
		{"Arabic", "المدرسة قريبة من هنا.", "الْمَدْرَسَة", "مدرسة"},
		{"Arabic", "كتاب جديد على الطاولة.", "كِتَاب", "تاب"},
		{"Arabic", "نفتح الباب صباحا.", "نـفتح", "باب"},
		{"Arabic", "المكتبة مفتوحة اليوم.", "مفتوحة", "مكتبة"},
		{"Arabic", "وصل القطار مبكرا.", "وَصَلَ", "قطار"},

		{"Hebrew", "שלום לכולם בכיתה.", "שָׁלוֹם", "כולם"},
		{"Hebrew", "הספר נמצא כאן.", "נִמְצָא", "ספר"},
		{"Hebrew", "גשם יורד בחוץ.", "גֶּשֶׁם", "חוץ"},
		{"Hebrew", "החלון פתוח היום.", "פתוח", "חלון"},
		{"Hebrew", "ניפגש בבוקר ליד הבית.", "ניפגש", "בית"},

		{"Japanese", "明日は晴れです。", "明日", "晴れ"},
		{"Japanese", "電車が駅に着きます。", "電車", "着き"},
		{"Japanese", "図書館で本を読みます。", "図書館", "読み"},
		{"Japanese", "がま口を買いました。", "がま", "かま"},
		{"Japanese", "昼食は公園で食べます。", "昼食", "公園"},

		{"Chinese", "今天我们去公园。", "今天", "公园"},
		{"Chinese", "明天早上开会。", "明天", "开会"},
		{"Chinese", "火车准时到了。", "火车", "准时"},
		{"Chinese", "孩子们正在画画。", "孩子", "画画"},
		{"Chinese", "请把书放在桌上。", "请把", "桌上"},

		{"Thai", "เราจะไปตลาด", "เรา", "ตลาด"},
		{"Thai", "แมวนอนบนโซฟา", "แมว", "โซฟา"},
		{"Thai", "ฝนตกตอนเย็น", "ฝน", "ตอน"},
		{"Thai", "รถไฟมาถึงแล้ว", "รถไฟ", "มา"},
		{"Thai", "นกบินบนฟ้า", "นก", "บน"},

		{"Korean", "오늘은 날씨가 좋아요.", "날씨", "씨가"},
		{"Korean", "기차가 도착했어요.", "기차", "차가"},
		{"Korean", "도서관에서 만나요.", "도서관", "서관"},
		{"Korean", "점심에 김밥을 먹어요.", "김밥", "밥을"},
		{"Korean", "회의는 내일 열려요.", "내일", "의는"},

		{"Turkish", "İzmir bugün güneşli.", "izmir", "zmir"},
		{"Turkish", "Bu ışık çok parlak.", "IŞIK", "şık"},
		{"Turkish", "Kapı şimdi kapalı.", "KAPI", "apı"},
		{"Turkish", "KAPI açık kaldı.", "kapı", "apı"},
		{"Turkish", "Yeni kitap burada.", "KİTAP", "kitpa"},

		{"German", "Der Fahrplan hängt draußen.", "fahr", "plan"},
		{"German", "Die Haustür ist offen.", "haustur", "tür"},
		{"German", "Das Fahrrad steht bereit.", "FAHRRAD", "rad"},
		{"German", "Die Übersicht ist fertig.", "ubersicht", "sicht"},
		{"German", "Der Apfelbaum blüht.", "apfel", "baum"},

		{"Greek", "Το τρένο έφτασε.", "ΤΡΕΝΟ", "ρένο"},
		{"Greek", "Η πόρτα είναι ανοιχτή.", "πορτα", "όρτα"},
		{"Greek", "Το βιβλίο είναι εδώ.", "βιβλ", "λίο"},
		{"Greek", "Αύριο θα βρέξει.", "αυριο", "ύριο"},
		{"Greek", "Η γάτα κοιμάται.", "ΓΑΤΑ", "άτα"},

		{"Russian", "Поезд уже прибыл.", "ПОЕЗД", "езд"},
		{"Russian", "Завтра будет тепло.", "зав", "втра"},
		{"Russian", "Книга лежит на столе.", "книг", "нига"},
		{"Russian", "Дверь открыта.", "ДВЕРЬ", "верь"},
		{"Russian", "Встреча начнётся скоро.", "встр", "реча"},

		{"Code", "Call cache.clear() after saving.", "cache。clear", "ache"},
		{"Code", "The user_id field is required.", "user＿id", "userid"},
		{"Code", "Please run build-tools today.", "build–tools", "uild"},
		{"Code", "Use readFile for small files.", "readFile", "readFiel"},
		{"Code", "Set max_retries to 12.", "retries １２", "retrise"},

		{"URL", "Open https://example.com/help today.", "example．com／help", "xample"},
		{"URL", "See https://example.com/docs/start-here for details.", "start‑here", "tart"},
		{"URL", "Visit https://example.com/news/42 for updates.", "news ４２", "ews"},
		{"URL", "Read https://example.com/guide_v2 before lunch.", "guide v2", "uide"},
		{"URL", "Try https://example.com/shop?item=75 again.", "item＝７５", "tem"},
	} {
		t.Run(row.kind, func(t *testing.T) {
			message := s.say(t, s.app, s.ana, row.sentence)
			ticket := s.create(t, s.ana, row.sentence)
			for words, want := range map[string]bool{row.found: true, row.missed: false} {
				search := messages.Search{Words: words}
				m, err := s.messages.Search(t.Context(), s.acme, s.bo, search)
				if err != nil {
					t.Fatal(err)
				}
				p, err := s.Search(t.Context(), s.acme, s.bo, search, "")
				if err != nil {
					t.Fatal(err)
				}
				inMessages := slices.ContainsFunc(m.Results, func(r messages.Result) bool { return r.Message.ID == message.MessageID })
				inTickets := slices.ContainsFunc(p.Tickets, func(r tickets.Ticket) bool { return r.ID == ticket.ID })
				if inMessages != want || inTickets != want {
					t.Errorf("%q in %q: messages %t, tickets %t, want %t", words, row.sentence, inMessages, inTickets, want)
				}
			}
		})
	}
}

func TestSearchWideTicketNumber(t *testing.T) {
	s := setUp(t)
	s.create(t, s.ana, "Check the invoice")
	s.create(t, s.ana, "See WEB-1")
	s.create(t, s.ana, "See WEB-２")
	if got := s.finds(t, s.bo, messages.Search{Words: "ＷＥＢ‑１"}); got != "Check the invoice|See WEB-1" {
		t.Errorf("wide ticket number finds %q", got)
	}
	if got := s.finds(t, s.bo, messages.Search{Words: "WEB-2"}); got != "See WEB-1|See WEB-２" {
		t.Errorf("ordinary ticket number finds %q", got)
	}
}
