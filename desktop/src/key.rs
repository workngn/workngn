//! The window for the person's own API key for Claude Code. The key goes from the field to the runner, and
//! nowhere else: it is never in what the app shows, in an error or in a log, and nothing here keeps it.
//! Only the app's own window can send one, and only while the runner's question is on the screen.
use crate::{
    channel,
    computer::{self, End, Message, cut},
    shell,
};
use serde::Serialize;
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

/// What the app's own window shows. The key itself is never in it.
#[derive(Serialize, Clone, Default, Debug, PartialEq)]
pub struct Shown {
    /// "working" or "form"
    state: &'static str,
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

/// Lets the person type a key. After a wrong one, they can try again.
pub fn enter(app: &AppHandle) {
    work(app, |app| {
        let mut problem = String::new();
        loop {
            let mut shown_in_full = true;
            let end = talk(app, &["key", "--app"], |message| {
                if message.kind == "keyQuestion" {
                    shown_in_full = ask(app, &message, std::mem::take(&mut problem));
                }
            });
            match end {
                // Whoever has gone away meanwhile isn't asked again. They must read that nothing was saved.
                End::Said { reason, text } if reason == "badKey" && !shell::key_seen(app) => return text,
                End::Said { reason, text } if reason == "badKey" => problem = text,
                _ if !shown_in_full => return "What you must know about the key can't be shown in full, so nothing was changed.".into(),
                end => return said(end, "The key is saved on this computer."),
            }
        }
    });
}

/// Deletes the key. The page has asked the person before.
pub fn delete(app: &AppHandle) {
    work(app, |app| said(talk(app, &["key", "--app", "--delete"], |_| {}), "The key is deleted from this computer."));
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
fn ask(app: &AppHandle, message: &Message, problem: String) -> bool {
    let whole = !message.text.is_empty() && cut(&message.text, 1000) == message.text;
    if whole {
        app.state::<Key>().with(|i| {
            i.number += 1;
            i.since = None; // the person may take as long as they like
            i.shown = Shown { state: "form", number: i.number, saved: message.saved == "there", text: message.text.clone(), problem };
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

/// Does it in the background, and then goes back to the programs with a sentence about how it ended. If that takes too
/// long, the person goes back earlier, and the programs change once the runner has ended.
fn work(app: &AppHandle, what: impl FnOnce(&AppHandle) -> String + Send + 'static) {
    let (own, app) = (app.clone(), app.clone());
    thread::spawn(move || {
        while own.state::<Key>().busy() {
            if own.state::<Key>().with(|i| i.gives_up(Instant::now())) {
                return shell::key_done(&own, UNSURE.into());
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
        shell::key_done(&app, if late && text.is_empty() { UNSURE.into() } else { text });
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
    fn says_how_it_ended() {
        let end = |reason: &str, text: &str| End::Said { reason: reason.into(), text: text.into() };
        assert_eq!(said(end("done", "Done."), "Saved."), "Saved.");
        assert_eq!(said(end("done", "Done. It still works at Anthropic."), "Deleted."), "Deleted. It still works at Anthropic.");
        assert_eq!(said(end("refused", "Nothing was changed."), "Saved."), "Nothing was changed.");
        assert_eq!(said(end("stopped", "The runner was stopped."), "Saved."), "");
        assert!(!said(End::Crash, "Saved.").contains("Saved"));
    }
}
