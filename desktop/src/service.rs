//! The window for the AI service of OpenCode: its address and the model. The runner checks and
//! saves both, so the app and the terminal can't differ. The page of a server can't open it, type into it or say yes.
use crate::{
    channel,
    computer::{self, End, Message, cut},
    key::For,
    shell,
};
use serde::{Deserialize, Serialize};
use std::{io::Write, process::ChildStdin, sync::Mutex, thread};
use tauri::{AppHandle, Manager};

/// What the person typed.
#[derive(Serialize, Deserialize, Clone, Default, Debug, PartialEq)]
pub struct Typed {
    address: String,
    model: String,
}

/// What the app's own window shows.
#[derive(Serialize, Clone, Default, Debug, PartialEq)]
pub struct Shown {
    /// "working", "form" or "question"
    state: &'static str,
    /// Which form or question this is, so that an answer can never count for another one.
    number: u32,
    /// In a form what the person typed, in a question what the runner made of it.
    service: Typed,
    problem: String,
    /// Whose key is missing. The form leads to the window for it.
    company: Option<For>,
    /// How that window ended, after the person came back from it.
    note: String,
    /// Whether anything answers at the address right now. Nothing if the runner didn't try, as for a company.
    answers: Option<bool>,
    risks: Vec<String>,
}

#[derive(Default)]
struct Inside {
    shown: Shown,
    typed: Typed,
    /// The person comes back from the window for a key, with this note. The form shows what they had typed.
    back: Option<String>,
    /// The person went on to the window for a key, so the end of this form must not lead them away from there.
    left: bool,
    input: Option<ChildStdin>,
    number: u32,
    /// The runner is at work on this right now. There is never a second one.
    busy: bool,
}

#[derive(Default)]
pub struct Service(Mutex<Inside>);

impl Service {
    fn with<T>(&self, change: impl FnOnce(&mut Inside) -> T) -> T {
        change(&mut self.0.lock().unwrap_or_else(|broken| broken.into_inner()))
    }

    pub fn shown(&self) -> Shown {
        self.with(|i| i.shown.clone())
    }

    pub fn asks(&self) -> bool {
        self.with(|i| matches!(i.shown.state, "form" | "question"))
    }

    /// Whose key the open form asks for.
    pub fn needs(&self, number: u32) -> Option<For> {
        self.with(|i| i.shown.company.filter(|_| i.shown.state == "form" && i.shown.number == number))
    }

    pub fn leave(&self) {
        self.with(|i| i.left = i.busy);
    }

    /// Keeps the note for the form, which opens next.
    pub fn comes_back(&self, note: String) {
        self.with(|i| i.back = Some(note));
    }

    /// Reserves the runner for `choose` or `forget`.
    pub fn reserve(&self) -> bool {
        self.with(|i| {
            if i.busy {
                return false;
            }
            (i.busy, i.shown, i.back) = (true, working(), None);
            true
        })
    }
}

fn working() -> Shown {
    Shown { state: "working", ..Default::default() }
}

/// Lets the person choose. The runner asks again until they say yes or go back.
pub fn choose(app: &AppHandle) {
    work(app, |app| {
        let mut in_full = true;
        let end = talk(app, &["opencode", "--app"], |message| in_full &= hear(app, message));
        if !in_full {
            return "This choice can't be shown in full, so nothing was changed.".into();
        }
        said(end, "Saved.")
    });
}

/// Takes the choice back. The page has asked the person before.
pub fn forget(app: &AppHandle) {
    work(app, |app| said(talk(app, &["opencode", "--app", "--delete"], |_| {}), "Removed."));
}

/// How it ended, for people. What the runner adds after "Done." matters too.
pub fn said(end: End, done: &str) -> String {
    match end {
        End::Said { reason, text } if reason == "done" => format!("{done} {}", text.trim_start_matches("Done.").trim()).trim().into(),
        End::Said { reason, .. } if reason == "stopped" => String::new(), // they went away from it
        End::Said { text, .. } => text,
        End::Unsupported => "This version of the app can't do this yet.".into(),
        End::Crash => "This didn't work. Try it again.".into(),
    }
}

/// What to show for a message, or nothing if that can't be done in full. A yes must never count for something hidden.
fn read(message: Message, typed: &Typed, back: Option<String>) -> Option<Shown> {
    let service = Typed { address: message.address, model: message.model };
    match message.kind.as_str() {
        "service" => Some(match back {
            Some(note) => Shown { state: "form", service: typed.clone(), note, ..Default::default() },
            None => Shown { state: "form", service, ..Default::default() },
        }),
        "serviceAgain" => Some(Shown { state: "form", service: typed.clone(), problem: message.text, company: For::company(&message.company), ..Default::default() }),
        "serviceQuestion" => {
            let whole = |text: &String| !text.is_empty() && cut(text, 1000) == *text;
            let all = whole(&service.address) && whole(&service.model) && !message.risks.is_empty() && message.risks.iter().all(whole);
            all.then_some(Shown { state: "question", service, answers: message.answers, risks: message.risks, ..Default::default() })
        }
        _ => None,
    }
}

/// Shows what the runner asks. Says no if that can't be shown in full.
fn hear(app: &AppHandle, message: Message) -> bool {
    if !matches!(message.kind.as_str(), "service" | "serviceAgain" | "serviceQuestion") {
        return true; // a newer runner may say more
    }
    let shown = app.state::<Service>().with(|i| {
        let back = i.back.take();
        let shown = read(message, &i.typed, back);
        if let Some(shown) = &shown {
            i.number += 1;
            i.shown = Shown { number: i.number, ..shown.clone() };
        }
        shown.is_some()
    });
    // Nobody can answer a question that nobody sees.
    if !shown || !shell::service_changed(app) {
        app.state::<Service>().with(stop);
    }
    shown
}

/// What the person typed. Without anything, they went back.
pub fn typed(app: &AppHandle, number: u32, service: Option<Typed>) {
    answer(app, "form", number, |i| match service {
        Some(service) => {
            tell(i, &serde_json::json!({ "kind": "service", "service": service }).to_string());
            i.typed = service;
        }
        None => tell(i, STOP),
    });
}

/// The answer to the question. After a no, the runner shows the form again.
pub fn save(app: &AppHandle, number: u32, yes: bool) {
    answer(app, "question", number, |i| tell(i, &serde_json::json!({ "kind": "answer", "yes": yes }).to_string()));
}

/// An answer counts once, and only for what is on the screen.
fn answer(app: &AppHandle, state: &str, number: u32, send: impl FnOnce(&mut Inside)) {
    let counts = app.state::<Service>().with(|i| {
        let counts = i.shown.state == state && i.shown.number == number;
        if counts {
            i.shown = working();
            send(i);
        }
        counts
    });
    if counts {
        shell::service_changed(app);
    }
}

/// Closing the window, or showing something else in it, changes nothing.
pub fn closed(app: &AppHandle) {
    if app.state::<Service>().asks() {
        app.state::<Service>().with(stop);
    }
}

const STOP: &str = "{\"kind\":\"stop\"}";

fn stop(inside: &mut Inside) {
    inside.shown = working();
    tell(inside, STOP);
}

/// Does it in the background, and then goes back to the programs with a sentence about how it ended.
fn work(app: &AppHandle, what: impl FnOnce(&AppHandle) -> String + Send + 'static) {
    let app = app.clone();
    thread::spawn(move || {
        let text = what(&app);
        let left = app.state::<Service>().with(|i| {
            i.busy = false;
            std::mem::take(&mut i.left)
        });
        if !left {
            shell::service_done(&app, text);
        }
    });
}

fn talk(app: &AppHandle, words: &[&str], hear: impl FnMut(Message)) -> End {
    // The input stays open until the runner has ended, because a closed one means stop.
    computer::run(channel::RUNNER, words, |input| app.state::<Service>().with(|i| i.input = input), hear)
}

fn tell(inside: &mut Inside, line: &str) {
    if let Some(input) = &mut inside.input {
        let _ = input.write_all(format!("{line}\n").as_bytes());
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn question(address: &str, risks: &[&str]) -> Message {
        Message { kind: "serviceQuestion".into(), address: address.into(), model: "coder".into(), risks: risks.iter().map(|one| one.to_string()).collect(), ..Default::default() }
    }

    #[test]
    fn asks_only_what_it_can_show_in_full() {
        let typed = Typed::default();
        assert_eq!(read(question("http://127.0.0.1:1/v1", &["It reads all"]), &typed, None).unwrap().state, "question");
        for message in [question("", &["It reads all"]), question("http://127.0.0.1:1/\u{202e}v1", &["It reads all"]), question(&"x".repeat(1001), &["It reads all"]), question("http://127.0.0.1:1/v1", &[]), question("http://127.0.0.1:1/v1", &["It reads all", ""])] {
            assert_eq!(read(message, &typed, None), None);
        }
    }

    #[test]
    fn a_wrong_address_stays_in_the_form() {
        let typed = Typed { address: "http://example.com".into(), model: "coder".into() };
        let shown = read(Message { kind: "serviceAgain".into(), text: "Not here.".into(), ..Default::default() }, &typed, None).unwrap();
        assert_eq!((shown.state, shown.service, shown.problem.as_str()), ("form", typed, "Not here."));
    }

    #[test]
    fn what_was_typed_is_still_there_after_the_key() {
        let typed = Typed { address: "https://api.openai.com/v1".into(), model: "coder".into() };
        let missing = read(Message { kind: "serviceAgain".into(), text: "No key.".into(), company: "openai".into(), ..Default::default() }, &typed, None).unwrap();
        let service = Service::default();
        service.with(|i| i.shown = Shown { number: 3, ..missing });
        assert_eq!((service.needs(3), service.needs(2)), (Some(For::Openai), None));
        let back = read(Message { kind: "service".into(), address: "http://127.0.0.1:1/v1".into(), ..Default::default() }, &typed, Some("Saved.".into())).unwrap();
        assert_eq!((back.service, back.note.as_str(), back.company), (typed, "Saved.", None));
    }
}
