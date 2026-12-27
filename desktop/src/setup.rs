//! Whether agents have what they need on this computer: Git and Claude Code. The runner looks, also before the
//! computer is connected. The app only says it, with what to do about each problem.
use crate::{
    channel,
    computer::{self, End, Message, OpenCode, cut, plain},
    shell,
};
use serde::Serialize;
use std::{process::ChildStdin, sync::Mutex, thread};
use tauri::{AppHandle, Manager};

/// What the app's own window shows.
#[derive(Serialize, Clone, Default, Debug, PartialEq)]
pub struct Shown {
    /// "looking", "done" or "failed"
    state: &'static str,
    good: bool,
    text: String,
    lines: Vec<Line>,
    /// Whether agents can work on this system at all, so that the person can choose the coding tools.
    tools: bool,
    /// How the last change of the key went.
    note: String,
}

#[derive(Serialize, Clone, Default, Debug, PartialEq)]
pub struct Line {
    name: &'static str,
    good: bool,
    text: String,
    /// Which address helps, see `help`.
    help: &'static str,
    /// What stands beside the name instead of "Ready" or "Not ready".
    word: &'static str,
    /// What the person can do: "add", "replace" or "delete" the key, the same with "Kimi", "Openai", "Google" or "OpenCode" behind it for the other keys, "choose", "change" or "remove" the AI service.
    can: &'static [&'static str],
}

#[derive(Default)]
struct Inside {
    shown: Shown,
    /// Open until the runner has ended, because a closed one means stop.
    input: Option<ChildStdin>,
    busy: bool,
    /// Something changed during the look, so what it finds can be old already.
    again: bool,
    /// How a change ended whose window was closed. The person hears it when they come here the next time.
    unheard: String,
}

#[derive(Default)]
pub struct Setup(Mutex<Inside>);

impl Setup {
    fn with<T>(&self, change: impl FnOnce(&mut Inside) -> T) -> T {
        change(&mut self.0.lock().unwrap_or_else(|broken| broken.into_inner()))
    }

    pub fn shown(&self) -> Shown {
        self.with(|i| i.shown.clone())
    }

    /// Keeps the note for the next time. Without one, nothing happened that the person must hear.
    pub fn keep(&self, note: String) {
        if !note.is_empty() {
            self.with(|i| i.unheard = note);
        }
    }

    pub fn unheard(&self) -> String {
        self.with(|i| std::mem::take(&mut i.unheard))
    }

    /// Whether the last check offers this. A runner without a place for a key, or without OpenCode, never does.
    pub fn can(&self, what: &str) -> bool {
        self.with(|i| i.shown.lines.iter().any(|line| line.can.contains(&what)))
    }
}

/// The addresses are fixed here, so nobody else can choose what opens.
pub fn help(what: &str) -> Option<&'static str> {
    match what {
        "git" => Some("https://git-scm.com/downloads"),
        "claude" => Some("https://code.claude.com/docs/en/setup"),
        _ => None,
    }
}

fn read(found: &Message) -> Shown {
    const AGAIN: &str = "This couldn't be checked. Check again, or start it once in a terminal.";
    let line = |name, good, text: &str, help| Line { name, good, text: text.into(), help, ..Default::default() };
    let version = plain(&found.version);
    let git = match found.git.as_str() {
        "ready" => line("Git", true, "Installed", ""),
        "missing" => line("Git", false, "Git isn't installed. Install it, then check again.", "git"),
        "tooOld" => line("Git", false, &format!("Version {} is too old. Agents need 2.34 or newer. Update it, then check again.", plain(&found.git_version)), "git"),
        _ => line("Git", false, AGAIN, ""),
    };
    let claude = match found.claude.as_str() {
        "ready" => line("Claude Code", true, &format!("Version {version} is installed"), ""),
        "missing" => line("Claude Code", false, "Claude Code wasn't found. Install it, then check again.", "claude"),
        "tooOld" => line("Claude Code", false, &format!("Version {version} is too old. Update it, then check again."), "claude"),
        "needsPackages" => line("Claude Code", false, "Agents need bubblewrap and socat, and the system must let bubblewrap start. The guide for the runner says how.", ""),
        "found" => line("Claude Code", false, "Agents can't use Claude Code here yet. So far, that takes a Mac without a Workngn of its own.", ""),
        "unsupported" => line("Claude Code", false, "Agents can't work on this system yet, only on macOS and Linux.", ""),
        _ => line("Claude Code", false, AGAIN, ""),
    };
    let key = match found.key.as_str() {
        "there" => Some(Line { can: &["replace", "delete"], ..line("API key for Claude Code", true, "Saved on this computer", "") }),
        "missing" => Some(Line { can: &["add"], ..line("API key for Claude Code", false, "There is no API key for Claude Code yet.", "") }),
        "unknown" => Some(line("API key for Claude Code", false, "This couldn't be checked. Check again.", "")),
        _ => None, // this runner can't keep one, so there is nothing to do about it
    };
    if found.claude == "unsupported" {
        return Shown { state: "done", lines: vec![claude], ..Default::default() };
    }
    let connect = found.no_tool.then(|| line("Coding tools", false, "No coding tool is connected yet, so agents can't start. Choose “Coding tools” below to connect one.", ""));
    let mut lines: Vec<Line> = [Some(git), Some(claude), key, connect].into_iter().flatten().collect();
    let good = lines.iter().all(|line| line.good); // nobody needs OpenCode or Kimi for the other agents
    lines.extend(found.open_code.as_ref().map(service));
    lines.extend(open_code_key(&found.open_code_key));
    lines.extend(kimi_key(&found.kimi_key));
    Shown { state: "done", good, lines, tools: true, ..Default::default() }
}

/// The key of OpenAI or Google. Whose it is, nobody can say without reading it. Nobody needs one for a model on this computer.
fn open_code_key(state: &str) -> Option<Line> {
    let line = Line { name: "API key for OpenCode", good: true, ..Default::default() };
    match state {
        "there" => Some(Line { word: "Saved", text: "Saved on this computer".into(), can: &["replaceOpenai", "replaceGoogle", "deleteOpenCode"], ..line }),
        "missing" => Some(Line { word: "Not added", text: "OpenCode needs one only for a model of OpenAI or Google.".into(), can: &["addOpenai", "addGoogle"], ..line }),
        "unknown" => Some(Line { good: false, text: "This couldn't be checked. Check again.".into(), ..line }),
        _ => None,
    }
}

/// The key for Kimi. Without a place for it, or without Kimi in the runner, there is nothing to do about it.
fn kimi_key(state: &str) -> Option<Line> {
    let line = Line { name: "API key for Kimi", good: true, ..Default::default() };
    match state {
        "there" => Some(Line { word: "Saved", text: "Saved on this computer".into(), can: &["replaceKimi", "deleteKimi"], ..line }),
        "missing" => Some(Line { word: "Not added", text: "Before agents can use Kimi here, add a key of the Kimi Open Platform.".into(), can: &["addKimi"], ..line }),
        "unknown" => Some(Line { good: false, text: "This couldn't be checked. Check again.".into(), ..line }),
        _ => None,
    }
}

/// Who answers OpenCode. Whether anything listens there is checked only when somebody chooses it.
fn service(now: &OpenCode) -> Line {
    let line = Line { name: "AI service for OpenCode", good: true, ..Default::default() };
    match now.state.as_str() {
        "none" => Line { word: "Not chosen", text: "Before agents can use OpenCode here, choose who answers it.".into(), can: &["choose"], ..line },
        "chosen" => Line { word: "Chosen", text: format!("{} at {}", cut(&now.model, 1000), cut(&now.address, 1000)), can: &["change", "remove"], ..line },
        "noKey" => Line { good: false, text: format!("{} at {}. Its API key is missing on this computer.", cut(&now.model, 1000), cut(&now.address, 1000)), can: &["change", "remove"], ..line },
        _ => Line { good: false, text: "The choice can't be read. Choose again.".into(), can: &["choose", "remove"], ..line },
    }
}

/// Looks after a change. If the app is just looking, it looks once more.
pub fn changed(app: &AppHandle, note: String) {
    app.state::<Setup>().with(|i| i.again = i.busy);
    look(app, note);
}

/// Looks again, in the background. There is never a second look at the same time. `note` stays above what it finds.
pub fn look(app: &AppHandle, note: String) {
    let busy = app.state::<Setup>().with(|i| {
        i.shown = Shown { state: "looking", note, ..Default::default() };
        std::mem::replace(&mut i.busy, true)
    });
    shell::setup_changed(app);
    if busy {
        return;
    }
    let app = app.clone();
    thread::spawn(move || {
        let mut found = None;
        let end = computer::run(channel::RUNNER, &["check", "--app"], |input| app.state::<Setup>().with(|i| i.input = input), |message| {
            if message.kind == "tools" {
                found = Some(read(&message));
            }
        });
        let shown = found.unwrap_or_else(|| Shown {
            state: "failed",
            text: match end {
                End::Said { text, .. } => text,
                End::Unsupported => "This version of the app can't check this yet.".into(),
                End::Crash => "The check didn't work. Try it again.".into(),
            },
            ..Default::default()
        });
        let again = app.state::<Setup>().with(|i| {
            i.busy = false;
            let note = std::mem::take(&mut i.shown.note);
            if std::mem::take(&mut i.again) {
                return Some(note);
            }
            i.shown = Shown { note, ..shown };
            None
        });
        match again {
            Some(note) => look(&app, note),
            None => shell::setup_changed(&app),
        }
    });
}

#[cfg(test)]
mod tests {
    use super::*;

    fn found(git: &str, claude: &str, key: &str) -> Shown {
        read(&Message { git: git.into(), claude: claude.into(), key: key.into(), version: "2.1.358".into(), ..Default::default() })
    }

    #[test]
    fn says_what_is_missing_and_what_helps() {
        assert!(found("ready", "ready", "unsupported").good);
        assert!(found("ready", "ready", "there").good);
        let nothing = read(&Message { git: "ready".into(), claude: "ready".into(), key: "there".into(), no_tool: true, ..Default::default() });
        assert!(!nothing.good && nothing.tools && nothing.lines[3].text.contains("No coding tool is connected"));
        for (git, claude, key) in [("missing", "ready", "there"), ("tooOld", "ready", "there"), ("ready", "tooOld", "there"), ("ready", "ready", "missing"), ("", "ready", "there"), ("ready", "new word", "there")] {
            let shown = found(git, claude, key);
            assert!(!shown.good && shown.lines.iter().filter(|line| !line.good).count() == 1, "{git} {claude} {key}");
        }
        let missing = found("missing", "missing", "unsupported");
        assert_eq!(missing.lines.iter().map(|line| help(line.help).is_some()).collect::<Vec<_>>(), [true, true]);
        assert_eq!(found("ready", "unsupported", "missing").lines.len(), 1);
        assert!(missing.tools && !found("ready", "unsupported", "missing").tools);
        assert_eq!(found("ready", "found", "unsupported").lines[1].text, "Agents can't use Claude Code here yet. So far, that takes a Mac without a Workngn of its own.");
        assert_eq!(help("https://evil.example"), None);
    }

    #[test]
    fn talks_about_opencode_only_if_the_runner_does() {
        let shown = |state: Option<&str>| {
            let open_code = state.map(|state| OpenCode { state: state.into(), address: "http://127.0.0.1:11434/v1".into(), model: "coder".into() });
            read(&Message { git: "ready".into(), claude: "ready".into(), open_code, ..Default::default() })
        };
        assert_eq!(shown(None).lines.len(), 2);
        for (state, can) in [("none", &["choose"][..]), ("chosen", &["change", "remove"]), ("noKey", &["change", "remove"]), ("unreadable", &["choose", "remove"])] {
            let shown = shown(Some(state));
            assert!(shown.good && shown.lines[2].can == can, "{state}");
        }
        assert_eq!(shown(Some("chosen")).lines[2].text, "coder at http://127.0.0.1:11434/v1");
    }

    #[test]
    fn talks_about_kimi_only_if_the_runner_does() {
        let shown = |key: &str| read(&Message { git: "ready".into(), claude: "ready".into(), key: "there".into(), kimi_key: key.into(), ..Default::default() });
        for state in ["", "unsupported", "new word"] {
            assert_eq!(shown(state).lines.len(), 3, "{state}");
        }
        for (state, can) in [("missing", &["addKimi"][..]), ("there", &["replaceKimi", "deleteKimi"]), ("unknown", &[])] {
            let shown = shown(state);
            assert!(shown.good && shown.lines[3].can == can && shown.lines[2].can == ["replace", "delete"], "{state}");
        }
    }

    #[test]
    fn offers_the_key_for_open_code_before_a_company_is_chosen() {
        let shown = |key: &str| read(&Message { git: "ready".into(), claude: "ready".into(), open_code: Some(OpenCode { state: "none".into(), ..Default::default() }), open_code_key: key.into(), ..Default::default() });
        for state in ["", "unsupported", "new word"] {
            assert_eq!(shown(state).lines.len(), 3, "{state}");
        }
        for (state, can) in [("missing", &["addOpenai", "addGoogle"][..]), ("there", &["replaceOpenai", "replaceGoogle", "deleteOpenCode"]), ("unknown", &[])] {
            let shown = shown(state);
            assert!(shown.good && shown.lines[2].can == ["choose"] && shown.lines[3].can == can, "{state}");
        }
    }

    #[test]
    fn offers_only_what_is_possible_with_the_key() {
        let can = |key: &str| found("ready", "ready", key).lines.iter().flat_map(|line| line.can).copied().collect::<Vec<_>>();
        assert_eq!(can("missing"), ["add"]);
        assert_eq!(can("there"), ["replace", "delete"]);
        assert!(can("unknown").is_empty() && can("unsupported").is_empty() && can("new word").is_empty());
    }
}
