//! The window for the person's own API keys: for Claude Code, for Kimi, and one of OpenAI or Google for OpenCode. A key goes from the field to the runner, and
//! nowhere else: it is never in what the app shows, in an error or in a log, and nothing here keeps it.
//! Only the app's own window can send one, and only while the runner's question is on the screen.
use crate::{
    channel,
    computer::{self, End, Message, cut},
    setup::Setup,
    shell,
};
use serde::{Deserialize, Serialize};
use std::{
    io::Write,
    process::ChildStdin,
    sync::Mutex,
    thread,
    time::{Duration, Instant},
};
use tauri::{AppHandle, Manager};

/// How long the runner may need for one step. The system can ask the person something before it opens its place for keys.
const PATIENCE: Duration = Duration::from_secs(if option_env!("WORKNGN_TEST_FOLDER").is_some() { 10 } else { 90 });
const UNSURE: &str = "The app couldn't find out how this ended. Look below whether there is a key now, or check again.";

/// Which key this is. OpenAI and Google share one place for OpenCode, so a new key of one replaces that of the other. The page names one of these, and any other word is refused.
#[derive(Serialize, Deserialize, Clone, Copy, Default, Debug, PartialEq)]
#[serde(rename_all = "camelCase")]
pub enum For {
    #[default]
    ClaudeCode,
    Kimi,
    Openai,
    Google,
}

impl For {
    /// Whose key an AI service needs. A newer runner may name a company that this app doesn't know.
    pub fn company(name: &str) -> Option<For> {
        match name {
            "openai" => Some(For::Openai),
            "google" => Some(For::Google),
            _ => None,
        }
    }

    /// What the runner is started with. Each key has a command of its own, so one never gets into the place of the other.
    fn words(self) -> &'static [&'static str] {
        match self {
            For::ClaudeCode => &["key", "--app"],
            For::Kimi => &["kimi", "key", "--app"],
            For::Openai => &["opencode", "key", "openai", "--app"],
            For::Google => &["opencode", "key", "google", "--app"],
        }
    }

    fn words_to_delete(self) -> &'static [&'static str] {
        match self {
            For::ClaudeCode => &["key", "--app", "--delete"],
            For::Kimi => &["kimi", "key", "--app", "--delete"],
            For::Openai | For::Google => &["opencode", "key", "--app", "--delete"],
        }
    }

    /// What the last check must offer before this window opens, see `Line::can`.
    pub fn enter(self, setup: &Setup) -> &'static str {
        match self {
            For::ClaudeCode if setup.can("add") => "add",
            For::ClaudeCode => "replace",
            For::Kimi if setup.can("addKimi") => "addKimi",
            For::Kimi => "replaceKimi",
            For::Openai if setup.can("addOpenai") => "addOpenai",
            For::Openai => "replaceOpenai",
            For::Google if setup.can("addGoogle") => "addGoogle",
            For::Google => "replaceGoogle",
        }
    }

    /// The person can read it later, when all keys stand there. So it says which one.
    fn saved(self) -> &'static str {
        match self {
            For::ClaudeCode => "The key for Claude Code is saved on this computer.",
            For::Kimi => "The key for Kimi is saved on this computer.",
            For::Openai => "The key of OpenAI for OpenCode is saved on this computer.",
            For::Google => "The key of Google for OpenCode is saved on this computer.",
        }
    }

    /// Whose key lay there for OpenCode, only the runner can say.
    fn deleted(self) -> &'static str {
        match self {
            For::ClaudeCode => "The key for Claude Code is deleted from this computer.",
            For::Kimi => "The key for Kimi is deleted from this computer.",
            For::Openai | For::Google => "The key for OpenCode is deleted from this computer.",
        }
    }

    pub fn delete(self) -> &'static str {
        match self {
            For::ClaudeCode => "delete",
            For::Kimi => "deleteKimi",
            For::Openai | For::Google => "deleteOpenCode",
        }
    }
}

/// What the app's own window shows. The key itself is never in it.
#[derive(Serialize, Clone, Default, Debug, PartialEq)]
pub struct Shown {
    /// "working" or "form"
    state: &'static str,
    whose: For,
    /// Which question this is, so that a key can never answer another one.
    number: u32,
    /// Whether there is a key already, which a new one replaces.
    saved: bool,
    text: String,
    problem: String,
}

#[derive(Default)]
struct Inside {
    shown: Shown,
    input: Option<ChildStdin>,
    number: u32,
    /// The runner is at work on this right now. There is never a second one.
    busy: bool,
    /// Since when the person has been waiting for the runner.
    since: Option<Instant>,
    /// They waited too long, so the window went on without it.
    late: bool,
}

impl Inside {
    /// The person waits for the runner from now on.
    fn wait(&mut self) {
        (self.shown, self.since) = (Shown { state: "working", ..Default::default() }, Some(Instant::now()));
    }

    /// Whether the person has waited too long. It says so once, and asks the runner to stop.
    fn gives_up(&mut self, now: Instant) -> bool {
        let long = self.busy && !self.late && self.since.is_some_and(|since| now.duration_since(since) >= PATIENCE);
        if long {
            self.late = true;
            tell(self, STOP);
        }
        long
    }
}

const STOP: &str = "{\"kind\":\"stop\"}";

#[derive(Default)]
pub struct Key(Mutex<Inside>);

impl Key {
    fn with<T>(&self, change: impl FnOnce(&mut Inside) -> T) -> T {
        change(&mut self.0.lock().unwrap_or_else(|broken| broken.into_inner()))
    }

    pub fn shown(&self) -> Shown {
        self.with(|i| i.shown.clone())
    }

    pub fn asks(&self) -> bool {
        self.with(|i| i.shown.state == "form")
    }

    /// Whether the runner is still at work on the key.
    pub fn busy(&self) -> bool {
        self.with(|i| i.busy)
    }

    /// Reserves the runner for `enter` or `delete`.
    pub fn reserve(&self) -> Result<(), &'static str> {
        self.with(|i| {
            if i.busy {
                return Err(if i.late { "The last try hasn't ended yet. Quit Workngn, open it again, and try once more." } else { "One moment. Then try it again." });
            }
            (i.busy, i.late) = (true, false);
            i.wait();
            Ok(())
        })
    }
}

/// Lets the person type a key. After a wrong one, they can try again. `back` leads to the AI service again, where it was missing.
pub fn enter(app: &AppHandle, whose: For, back: bool) {
    work(app, back, move |app| {
        let mut problem = String::new();
        loop {
            let mut shown_in_full = true;
            let end = talk(app, whose.words(), |message| {
                if message.kind == "keyQuestion" {
                    shown_in_full = ask(app, whose, &message, std::mem::take(&mut problem));
                }
            });
            match end {
                // Whoever has gone away meanwhile isn't asked again. They must read that nothing was saved.
                End::Said { reason, text } if reason == "badKey" && !shell::key_seen(app) => return text,
                End::Said { reason, text } if reason == "badKey" => problem = text,
                _ if !shown_in_full => return "What you must know about the key can't be shown in full, so nothing was changed.".into(),
                end => return said(end, whose.saved()),
            }
        }
    });
}

/// Deletes the key. The page has asked the person before.
pub fn delete(app: &AppHandle, whose: For) {
    work(app, false, move |app| said(talk(app, whose.words_to_delete(), |_| {}), whose.deleted()));
}

/// How it ended, for people. What the runner adds after "Done." matters too.
fn said(end: End, done: &str) -> String {
    match end {
        End::Said { reason, text } if reason == "done" => format!("{done} {}", text.trim_start_matches("Done.").trim()).trim().into(),
        End::Said { reason, .. } if reason == "stopped" => String::new(), // they went away from it
        End::Said { text, .. } => text,
        End::Unsupported => "This version of the app can't do this yet.".into(),
        End::Crash => "This didn't work. Try it again.".into(),
    }
}

/// Shows the question. Says no if it can't be shown in full, because it names what the key costs and where it lies.
fn ask(app: &AppHandle, whose: For, message: &Message, problem: String) -> bool {
    let whole = !message.text.is_empty() && cut(&message.text, 1000) == message.text;
    if whole {
        app.state::<Key>().with(|i| {
            i.number += 1;
            i.since = None; // the person may take as long as they like
            i.shown = Shown { state: "form", whose, number: i.number, saved: message.saved == "there", text: message.text.clone(), problem };
        });
    }
    // Nobody can answer a question that nobody sees.
    if !whole || !shell::key_changed(app) {
        app.state::<Key>().with(|i| {
            i.wait();
            tell(i, STOP);
        });
    }
    whole
}

/// The key that the person typed. Without one, they changed their mind. It counts once.
pub fn save(app: &AppHandle, number: u32, key: Option<String>) {
    let counts = app.state::<Key>().with(|i| {
        if i.shown.state != "form" || i.shown.number != number {
            return false;
        }
        i.wait();
        tell(i, &serde_json::json!({ "kind": "key", "key": key.unwrap_or_default() }).to_string());
        true
    });
    if counts {
        shell::key_changed(app);
    }
}

/// Closing the window, or showing something else in it, changes nothing.
pub fn closed(app: &AppHandle) {
    app.state::<Key>().with(|i| {
        if i.shown.state == "form" {
            i.wait();
            tell(i, STOP);
        }
    });
}

/// Does it in the background, and then goes back to the programs or the AI service with a sentence about how it ended. If that takes too
/// long, the person goes back earlier, and the programs change once the runner has ended.
fn work(app: &AppHandle, back: bool, what: impl FnOnce(&AppHandle) -> String + Send + 'static) {
    let (own, app) = (app.clone(), app.clone());
    thread::spawn(move || {
        while own.state::<Key>().busy() {
            if own.state::<Key>().with(|i| i.gives_up(Instant::now())) {
                return shell::key_done(&own, UNSURE.into(), false);
            }
            thread::sleep(Duration::from_millis(200));
        }
    });
    thread::spawn(move || {
        let text = what(&app);
        let late = app.state::<Key>().with(|i| {
            i.busy = false;
            i.late
        });
        // After our stop, nobody knows more than before. Then only what lies there now counts.
        shell::key_done(&app, if late && text.is_empty() { UNSURE.into() } else { text }, back && !late);
    });
}

fn talk(app: &AppHandle, words: &[&str], hear: impl FnMut(Message)) -> End {
    // The input stays open until the runner has ended, because a closed one means stop.
    computer::run(channel::RUNNER, words, |input| app.state::<Key>().with(|i| i.input = input), hear)
}

fn tell(inside: &mut Inside, line: &str) {
    if let Some(input) = &mut inside.input {
        let _ = input.write_all(format!("{line}\n").as_bytes());
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn waits_only_for_the_runner_and_not_for_ever() {
        let key = Key::default();
        assert!(key.reserve().is_ok() && key.reserve() == Err("One moment. Then try it again."));
        let later = Instant::now() + PATIENCE;
        key.with(|i| {
            assert!(!i.gives_up(i.since.unwrap()));
            i.since = None; // the form is open
            assert!(!i.gives_up(later));
            i.wait();
            assert!(i.gives_up(later + PATIENCE) && !i.gives_up(later + PATIENCE), "once");
        });
        assert!(key.reserve().is_err_and(|text| text.contains("Quit Workngn")), "never two at the same time");
        key.with(|i| i.busy = false);
        assert!(key.reserve().is_ok());
    }

    #[test]
    fn each_key_has_its_own_command() {
        assert_eq!(For::ClaudeCode.words(), ["key", "--app"]);
        assert_eq!(For::Kimi.words(), ["kimi", "key", "--app"]);
        assert_eq!(For::Google.words(), ["opencode", "key", "google", "--app"]);
        for whose in [For::ClaudeCode, For::Kimi, For::Openai, For::Google] {
            let (enter, delete) = (whose.words(), whose.words_to_delete());
            assert!(enter[0] == delete[0] && delete.ends_with(&["key", "--app", "--delete"]), "{whose:?}");
        }
        assert_eq!(serde_json::from_str::<For>("\"openai\"").unwrap(), For::Openai);
        assert_eq!(serde_json::from_str::<For>("\"google\"").unwrap(), For::Google);
        assert_eq!(serde_json::from_str::<For>("\"kimi\"").unwrap(), For::Kimi);
        assert_eq!(serde_json::from_str::<For>("\"claudeCode\"").unwrap(), For::ClaudeCode);
        assert!(serde_json::from_str::<For>("\"codex\"").is_err());
    }

    #[test]
    fn says_how_it_ended() {
        let end = |reason: &str, text: &str| End::Said { reason: reason.into(), text: text.into() };
        assert_eq!(said(end("done", "Done."), "Saved."), "Saved.");
        assert_eq!(said(end("done", "Done. It still works at Anthropic."), "Deleted."), "Deleted. It still works at Anthropic.");
        assert_eq!(said(end("refused", "Nothing was changed."), "Saved."), "Nothing was changed.");
        assert_eq!(said(end("stopped", "The runner was stopped."), "Saved."), "");
        assert!(!said(End::Crash, "Saved.").contains("Saved"));
    }
}
