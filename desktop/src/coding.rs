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
}

#[derive(Default)]
struct Inside {
    shown: Shown,
    input: Option<ChildStdin>,
    number: u32,
    /// The runner is at work on this right now. There is never a second one.
    busy: bool,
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

fn read(message: Message) -> Tool {
    let text = |text: &str| cut(text, 1000);
    Tool {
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
    let said = |text: &String| !text.is_empty() && whole(text);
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
    let counts = app.state::<Coding>().with(|i| {
        let counts = i.shown.state == "question" && i.shown.number == number;
        if counts {
            i.shown = working();
            tell(i, &serde_json::json!({ "kind": "answer", "yes": yes }).to_string());
        }
        counts
    });
    if counts {
        shell::coding_changed(app);
    }
}

/// Closing the window, or showing something else in it, is no yes. What already got one stays connected.
pub fn closed(app: &AppHandle) {
    if app.state::<Coding>().asks() {
        app.state::<Coding>().with(stop);
    }
}

fn stop(inside: &mut Inside) {
    inside.shown = working();
    tell(inside, "{\"kind\":\"stop\"}");
}

/// Does it in the background, and then looks again, with a sentence about how it ended.
fn work(app: &AppHandle, what: impl FnOnce(&AppHandle) -> String + Send + 'static) {
    let app = app.clone();
    thread::spawn(move || {
        let text = what(&app);
        app.state::<Coding>().with(|i| i.busy = false);
        if shell::coding_seen(&app) {
            look(&app, text);
        }
    });
}

fn talk(app: &AppHandle, words: &[&str], hear: impl FnMut(Message)) -> End {
    // The input stays open until the runner has ended, because a closed one means stop.
    computer::run(channel::RUNNER, words, |input| app.state::<Coding>().with(|i| i.input = input), hear)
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
}
