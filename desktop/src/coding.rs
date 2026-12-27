//! The window for the coding tools: which AI programs are on this computer, and which of them agents may use. The runner
//! looks, asks and saves, so the app and the terminal can't differ. The page of a server can't open it or say yes.
use crate::{
    channel,
    computer::{self, End, Message, cut},
    service::said,
    shell,
};
use serde::Serialize;
use std::{io::Write, process::ChildStdin, sync::Mutex, thread};
use tauri::{AppHandle, Manager};

/// What the app's own window shows.
#[derive(Serialize, Clone, Default, Debug, PartialEq)]
pub struct Shown {
    /// "looking", "list", "failed", "question" or "working"
    state: &'static str,
    /// How the last change went, or why the list is missing.
    text: String,
    list: Vec<Tool>,
    /// Programs that agents can't use, in the runner's own words.
    others: Vec<String>,
    /// Which question this is, so that an answer can never count for another one.
    number: u32,
    question: Tool,
    risks: Vec<String>,
    action: String,
    ticket: String,
}

#[derive(Serialize, Clone, Default, Debug, PartialEq)]
pub struct Tool {
    tool: String,
    name: String,
    version: String,
    problem: String,
    connected: bool,
    /// Whether the runner would ask about it.
    ready: bool,
    #[serde(rename = "codexApproval")]
    codex_approval: bool,
}

#[derive(Default)]
struct Inside {
    shown: Shown,
    input: Option<ChildStdin>,
    number: u32,
    /// The runner is at work on this right now. There is never a second one.
    busy: bool,
    codex: Codex,
}

/// Only the runner and this process know the challenge. The window gets a question number.
#[derive(Default)]
enum Codex {
    #[default]
    Idle,
    Waiting,
    Asked(String),
    Answered,
    Stopped,
}

fn valid_ticket(ticket: &str) -> bool {
    let Some((prefix, number)) = ticket.split_once('-') else { return false };
    (1..=20).contains(&prefix.len()) && prefix.as_bytes()[0].is_ascii_uppercase()
        && prefix.bytes().all(|c| c.is_ascii_uppercase() || c.is_ascii_digit())
        && (1..=19).contains(&number.len()) && !number.starts_with('0') && number.bytes().all(|c| c.is_ascii_digit())
}

impl Inside {
    fn reserve_codex(&mut self, action: &str, ticket: &str) -> bool {
        let valid = match action {
            "approve" => valid_ticket(ticket),
            "forget" => ticket.is_empty(),
            _ => false,
        };
        let offered = self.shown.list.iter().any(|one| one.tool == "codex" && one.connected && one.codex_approval && (action == "forget" || one.ready));
        if self.busy || self.shown.state != "list" || !valid || !offered {
            return false;
        }
        self.busy = true;
        self.codex = Codex::Waiting;
        self.shown = Shown { action: action.into(), ticket: ticket.into(), ..working() };
        true
    }

    fn ask_codex(&mut self, mut message: Message) -> bool {
        if !matches!(self.codex, Codex::Waiting) || message.kind != "codexQuestion" || message.tool != "codex" || message.name != "Codex"
            || message.action != self.shown.action || message.ticket.as_deref() != Some(&self.shown.ticket)
            || message.challenge.len() != 64 || !message.challenge.bytes().all(|c| c.is_ascii_digit() || (b'a'..=b'f').contains(&c))
        {
            return false;
        }
        let challenge = std::mem::take(&mut message.challenge);
        let Some(shown) = question(message) else { return false };
        self.number += 1;
        self.shown = Shown { number: self.number, action: self.shown.action.clone(), ticket: self.shown.ticket.clone(), ..shown };
        self.codex = Codex::Asked(challenge);
        true
    }

    fn leave(&mut self) {
        if self.shown.state == "question" || !self.shown.action.is_empty() {
            stop(self);
        }
    }

    fn reply(&mut self, number: u32, yes: bool) -> Option<serde_json::Value> {
        if self.shown.state != "question" || self.shown.number != number {
            return None;
        }
        let mut answer = serde_json::json!({ "kind": "answer", "yes": yes });
        if let Codex::Asked(challenge) = &mut self.codex {
            answer["challenge"] = std::mem::take(challenge).into();
            self.codex = Codex::Answered;
        } else if !self.shown.action.is_empty() {
            return None;
        }
        self.shown = Shown { action: self.shown.action.clone(), ticket: self.shown.ticket.clone(), ..working() };
        Some(answer)
    }
}

#[derive(Default)]
pub struct Coding(Mutex<Inside>);

impl Coding {
    fn with<T>(&self, change: impl FnOnce(&mut Inside) -> T) -> T {
        change(&mut self.0.lock().unwrap_or_else(|broken| broken.into_inner()))
    }

    pub fn shown(&self) -> Shown {
        self.with(|i| i.shown.clone())
    }

    pub fn asks(&self) -> bool {
        self.with(|i| i.shown.state == "question")
    }

    /// Reserves the runner, if the list on the screen offers this. Without a tool, it's about all that can be connected.
    fn reserve(&self, tool: Option<&str>, connected: bool) -> bool {
        self.with(|i| {
            let offered = i.shown.state == "list" && i.shown.list.iter().any(|one| one.connected == connected && (connected || one.ready) && tool.is_none_or(|tool| tool == one.tool));
            if i.busy || !offered {
                return false;
            }
            (i.busy, i.shown) = (true, working());
            true
        })
    }
}

fn working() -> Shown {
    Shown { state: "working", ..Default::default() }
}

/// Looks again, in the background. `text` stays above what it finds.
pub fn look(app: &AppHandle, text: String) {
    let busy = app.state::<Coding>().with(|i| {
        if i.busy && !i.shown.action.is_empty() {
            return true;
        }
        i.shown = Shown { state: "looking", text, ..Default::default() };
        std::mem::replace(&mut i.busy, true)
    });
    shell::coding_changed(app);
    if busy {
        return; // whoever is at work shows the list at the end
    }
    let app = app.clone();
    thread::spawn(move || {
        let mut found = None;
        let end = talk(&app, &["coding-tools", "--app"], |message| {
            if message.kind == "codingTools" {
                found = Some(list(message));
            }
        });
        app.state::<Coding>().with(|i| {
            let text = std::mem::take(&mut i.shown.text);
            i.shown = match found {
                Some(found) => Shown { text, ..found },
                None => Shown { state: "failed", text: format!("{text} {}", said(end, "")).trim().into(), ..Default::default() },
            };
            i.busy = false;
        });
        shell::coding_changed(&app);
    });
}

/// Asks about one tool, or about all that can be connected, one after the other. The runner asks, and it saves each yes.
pub fn connect(app: &AppHandle, tool: Option<String>) -> bool {
    if !app.state::<Coding>().reserve(tool.as_deref(), false) {
        return false;
    }
    work(app, move |app| {
        let mut in_full = true;
        let words: Vec<&str> = ["coding-tools", "connect"].into_iter().chain(tool.as_deref()).chain(["--app"]).collect();
        let end = talk(app, &words, |message| in_full &= hear(app, message));
        let text = said(end, "");
        if in_full { text } else { format!("A question couldn't be shown in full, so that tool wasn't connected. {text}").trim().into() }
    });
    true
}

/// Agents can't start with it any more. The page has asked the person before.
pub fn disconnect(app: &AppHandle, tool: String) -> bool {
    if !app.state::<Coding>().reserve(Some(&tool), true) {
        return false;
    }
    work(app, move |app| said(talk(app, &["coding-tools", "disconnect", &tool, "--app"], |_| {}), ""));
    true
}

/// The runner asks one question, then waits for a browser sign-in if necessary.
pub fn codex(app: &AppHandle, action: String, ticket: String) -> bool {
    if !app.state::<Coding>().with(|i| i.reserve_codex(&action, &ticket)) {
        return false;
    }
    work(app, move |app| {
        let words: &[&str] = match action.as_str() {
            "approve" => &["codex-approve", &ticket, "--app"],
            _ => &["codex-forget", "--app"],
        };
        let mut invalid = false;
        let end = talk(app, words, |message| {
            if message.kind == "closed" {
                app.state::<Coding>().with(|i| {
                    if matches!(i.codex, Codex::Asked(_)) {
                        stop(i);
                    }
                });
                return;
            }
            let shown = app.state::<Coding>().with(|i| i.ask_codex(message));
            if !shown || !shell::coding_changed(app) {
                invalid = true;
                app.state::<Coding>().with(stop);
            }
        });
        if invalid { "The Codex question couldn't be shown safely.".into() } else { said(end, "") }
    });
    true
}

fn read(message: Message) -> Tool {
    let text = |text: &str| cut(text, 1000);
    Tool {
        codex_approval: message.tool == "codex" && message.connected && message.codex_approval,
        tool: message.tool,
        name: text(&message.name),
        version: text(&message.version),
        problem: text(&message.problem),
        connected: message.connected,
        ready: message.state == "ready",
    }
}

fn list(message: Message) -> Shown {
    let others = message.others.iter().map(|other| cut(&other.text, 1000)).collect();
    Shown { state: "list", list: message.list.into_iter().map(read).collect(), others, ..Default::default() }
}

/// What to show for a question, or nothing if that can't be done in full. A yes must never count for something hidden.
fn question(message: Message) -> Option<Shown> {
    let whole = |text: &String| cut(text, 1000) == *text;
    let said = |text: &String| !text.trim().is_empty() && whole(text);
    let all = said(&message.name) && whole(&message.version) && whole(&message.problem) && !message.risks.is_empty() && message.risks.iter().all(said);
    let risks = message.risks.clone();
    all.then(|| Shown { state: "question", question: read(message), risks, ..Default::default() })
}

/// Shows what the runner asks. Says no if that can't be shown in full.
fn hear(app: &AppHandle, message: Message) -> bool {
    if message.kind != "codingToolQuestion" {
        return true; // a newer runner may say more
    }
    let shown = app.state::<Coding>().with(|i| {
        let shown = question(message);
        if let Some(shown) = &shown {
            i.number += 1;
            i.shown = Shown { number: i.number, ..shown.clone() };
        }
        shown.is_some()
    });
    // Nobody can answer a question that nobody sees.
    if !shown || !shell::coding_changed(app) {
        app.state::<Coding>().with(stop);
    }
    shown
}

/// An answer counts once, and only for the question on the screen.
pub fn answer(app: &AppHandle, number: u32, yes: bool) {
    if !shell::coding_seen(app) {
        return;
    }
    let counts = app.state::<Coding>().with(|i| {
        let Some(answer) = i.reply(number, yes) else { return false };
        tell(i, &answer.to_string());
        true
    });
    if counts {
        shell::coding_changed(app);
    }
}

/// Closing the window, or showing something else in it, is no yes. What already got one stays connected.
pub fn closed(app: &AppHandle) {
    app.state::<Coding>().with(Inside::leave);
}

fn stop(inside: &mut Inside) {
    if !matches!(inside.codex, Codex::Idle) {
        inside.codex = Codex::Stopped;
    }
    inside.shown = working();
    tell(inside, "{\"kind\":\"stop\"}");
    inside.input = None;
}

/// Does it in the background, and then looks again, with a sentence about how it ended.
fn work(app: &AppHandle, what: impl FnOnce(&AppHandle) -> String + Send + 'static) {
    let app = app.clone();
    thread::spawn(move || {
        let text = what(&app);
        app.state::<Coding>().with(|i| {
            i.busy = false;
            i.codex = Codex::Idle;
        });
        if shell::coding_seen(&app) {
            look(&app, text);
        }
    });
}

fn talk(app: &AppHandle, words: &[&str], hear: impl FnMut(Message)) -> End {
    // The input stays open until the runner has ended, because a closed one means stop.
    let keep = |input: Option<ChildStdin>| app.state::<Coding>().with(|i| {
        // The window may already have closed while the process was starting.
        i.input = input.filter(|_| !matches!(i.codex, Codex::Stopped));
    });
    computer::run(channel::RUNNER, words, keep, hear)
}

fn tell(inside: &mut Inside, line: &str) {
    if let Some(input) = &mut inside.input {
        let _ = input.write_all(format!("{line}\n").as_bytes());
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn message(text: &str) -> Message {
        serde_json::from_str(text).unwrap()
    }

    #[test]
    fn asks_only_what_it_can_show_in_full() {
        let asks = |name: &str, version: &str, problem: &str, risks: &[&str]| {
            question(message(&serde_json::json!({ "kind": "codingToolQuestion", "tool": "codex", "name": name, "version": version, "problem": problem, "risks": risks }).to_string())).is_some()
        };
        assert!(asks("Codex", "0.142.0", "", &["It reads all."]));
        assert!(asks("Codex", "", "There is no key.", &["It reads all."]));
        let long = "x".repeat(1001);
        for (name, version, problem, risks) in [
            ("", "1", "", &["It reads all."][..]),
            ("Co\u{202e}dex", "1", "", &["It reads all."]),
            ("Codex", &long, "", &["It reads all."]),
            ("Codex", "1", &long, &["It reads all."]),
            ("Codex", "1", "", &[]),
            ("Codex", "1", "", &["It reads all.", ""]),
            ("Codex", "1", "", &["It reads all.", &long]),
        ] {
            assert!(!asks(name, version, problem, risks), "{name} {risks:?}");
        }
    }

    #[test]
    fn only_what_the_list_offers_can_change() {
        let shown = list(message(
            r#"{"kind":"codingTools","list":[
                {"tool":"claude","name":"Claude Code","state":"ready","version":"2.1.358","connected":true,"problem":""},
                {"tool":"codex","name":"Codex","state":"ready","version":"0.142.0","connected":false,"problem":""},
                {"tool":"opencode","name":"OpenCode","state":"missing","version":"","connected":false,"problem":"OpenCode wasn't found."}],
                "others":[{"name":"Kimi","text":"Found Kimi, but agents in Workngn can't use it yet."}]}"#,
        ));
        assert_eq!(shown.others, ["Found Kimi, but agents in Workngn can't use it yet."]);
        let can = |tool, connected| {
            let coding = Coding::default();
            coding.with(|i| i.shown = shown.clone());
            coding.reserve(tool, connected) && !coding.reserve(tool, connected) // only once
        };
        assert!(can(Some("codex"), false) && can(None, false) && can(Some("claude"), true));
        for (tool, connected) in [("claude", false), ("opencode", false), ("codex", true), ("kimi", false), ("--app", false), ("", true)] {
            assert!(!can(Some(tool), connected), "{tool}");
        }
        assert!(!Coding::default().reserve(None, false), "there is no list yet");
    }

    fn available() -> Inside {
        let shown = list(message(r#"{"kind":"codingTools","list":[{"tool":"codex","name":"Codex","state":"ready","connected":true,"codexApproval":true}]}"#));
        Inside { shown, ..Default::default() }
    }

    fn approval() -> Message {
        Message {
            kind: "codexQuestion".into(), name: "Codex".into(), tool: "codex".into(), action: "approve".into(),
            ticket: Some("APP-1".into()), risks: vec!["Uses your plan.".into()], challenge: "a".repeat(64), ..Default::default()
        }
    }

    #[test]
    fn codex_requires_a_current_offer_and_exact_ticket() {
        let mut i = available();
        assert_eq!(serde_json::to_value(&i.shown.list[0]).unwrap()["codexApproval"], true);
        for ticket in ["", "APP-0", "APP-01", "APP-1\n", "--app", "X-1 --app", "app-1", "1A-1", "APP-1-2", "APP-١", "A12345678901234567890-1", "X-12345678901234567890"] {
            assert!(!i.reserve_codex("approve", ticket));
        }
        assert!(!i.reserve_codex("forget", "APP-1"));
        assert!(!i.reserve_codex("connect", "APP-1"));
        assert!(i.reserve_codex("approve", "A1234567890123456789-1234567890123456789"));
        assert!(!i.reserve_codex("forget", ""));
        let mut i = available();
        i.shown.list[0] = read(message(r#"{"tool":"codex","connected":true,"state":"ready"}"#));
        assert!(!i.reserve_codex("approve", "X-1"));
        assert!(!i.reserve_codex("forget", ""));
        let mut i = available();
        i.shown.list[0].connected = false;
        assert!(!i.reserve_codex("approve", "X-1"));
        let mut i = available();
        i.shown.list[0].ready = false;
        assert!(!i.reserve_codex("approve", "X-1"));
        assert!(i.reserve_codex("forget", ""));
    }

    #[test]
    fn codex_checks_the_question_and_keeps_the_challenge_private() {
        let mut i = available();
        assert!(i.reserve_codex("approve", "APP-1"));
        assert!(i.ask_codex(approval()));
        let shown = serde_json::to_value(&i.shown).unwrap();
        assert_eq!(shown["action"], "approve");
        assert_eq!(shown["ticket"], "APP-1");
        assert!(!shown.to_string().contains("challenge") && !shown.to_string().contains(&"a".repeat(64)));
        assert!(i.reply(0, true).is_none());
        let number = i.shown.number;
        assert_eq!(i.reply(number, true).unwrap(), serde_json::json!({"kind":"answer","yes":true,"challenge":"a".repeat(64)}));
        assert!(i.reply(number, true).is_none());
        assert_eq!(i.shown.action, "approve");
        assert_eq!(i.shown.ticket, "APP-1");
        assert!(!i.ask_codex(approval()));
        i.leave();
        assert!(matches!(i.codex, Codex::Stopped));
        assert!(!i.ask_codex(approval()));
        let mut i = available();
        assert!(i.reserve_codex("forget", ""));
        assert!(!i.ask_codex(approval()));
        assert!(i.ask_codex(Message { action: "forget".into(), ticket: Some(String::new()), ..approval() }));
        let number = i.shown.number;
        i.leave();
        assert!(i.reply(number, true).is_none());
    }

    #[test]
    fn closing_before_the_question_cancels_and_a_no_uses_the_right_challenge() {
        let mut i = available();
        assert!(i.reserve_codex("approve", "APP-1"));
        i.leave();
        assert!(matches!(i.codex, Codex::Stopped));
        assert!(!i.ask_codex(approval()));
        let mut i = available();
        assert!(i.reserve_codex("approve", "APP-1"));
        assert!(i.ask_codex(approval()));
        let number = i.shown.number;
        assert_eq!(i.reply(number, false).unwrap(), serde_json::json!({"kind":"answer","yes":false,"challenge":"a".repeat(64)}));
        assert!(i.reply(number, true).is_none());
        let mut ordinary = Inside { shown: Shown { state: "question", ..Default::default() }, ..Default::default() };
        assert_eq!(ordinary.reply(0, true).unwrap(), serde_json::json!({"kind":"answer","yes":true}));
    }

    #[test]
    fn codex_refuses_changed_or_incomplete_questions() {
        for question in [
            Message { kind: "codingToolQuestion".into(), ..approval() },
            Message { action: "forget".into(), ..approval() },
            Message { ticket: Some("APP-2".into()), ..approval() },
            Message { ticket: None, ..approval() },
            Message { tool: "claude".into(), ..approval() },
            Message { name: "Claude".into(), ..approval() },
            Message { challenge: "a".repeat(63), ..approval() },
            Message { challenge: "A".repeat(64), ..approval() },
            Message { challenge: "x".repeat(64), ..approval() },
            Message { risks: vec![], ..approval() },
            Message { risks: vec![" ".into()], ..approval() },
            Message { risks: vec!["x".repeat(1001)], ..approval() },
        ] {
            let mut i = available();
            assert!(i.reserve_codex("approve", "APP-1"));
            assert!(!i.ask_codex(question));
            assert!(i.reply(i.shown.number, true).is_none());
        }
    }
}
