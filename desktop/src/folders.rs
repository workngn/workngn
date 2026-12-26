//! The folders on this computer in which agents may work. The person picks the project and the folder in the
//! app's own window, and says yes there. The rules for each folder are chosen in the same way. No page of a server can name a folder or start anything here.
//! The list itself belongs to the runner, which checks everything again.
use crate::{
    channel,
    computer::{self, End, Limits, Message, Rules, cut, plain},
    picker, shell,
};
use serde::Serialize;
use std::{io::Write, process::ChildStdin, sync::Mutex, thread};
use tauri::{AppHandle, Manager, WebviewWindow};

/// What the app's own window shows. The texts can come from other people.
#[derive(Serialize, Clone, Default, Debug)]
pub struct Shown {
    /// "working", "list", "question", "rules", "risks", "limits" or "failed"
    state: &'static str,
    /// Which question this is, so that a click can never answer another one.
    number: u32,
    server: String,
    workspace: String,
    text: String,
    list: Vec<Entry>,
    question: Option<Question>,
    form: Option<Form>,
    limits: Option<LimitsForm>,
}

/// How much agents may use on this computer, in all projects together.
#[derive(Serialize, Clone, Default, Debug)]
struct LimitsForm {
    typed: Limits,
    most: Limits,
    /// Somebody changed them while the window was open. The runner says what counts now, and saved nothing.
    news: String,
    problem: String,
    risks: Vec<String>,
}

/// The rules of one project, first to be changed and then with what each of them exposes.
#[derive(Serialize, Clone, Default, Debug)]
struct Form {
    prefix: String,
    project: String,
    suggested: bool,
    left: Vec<String>,
    /// The coding tools that need a yes of their own and that the runner can start, "openCode", "codex" or "kimi".
    offers: Vec<String>,
    typed: Rules,
    /// The same as for the limits, and below it the rules that are different now.
    news: String,
    changed: Vec<Line>,
    problem: String,
    lines: Vec<Line>,
    risks: Vec<String>,
}

#[derive(Serialize, Clone, Debug, PartialEq)]
struct Line {
    name: String,
    value: String,
    risk: String,
}

#[derive(Serialize, Clone, Debug)]
struct Entry {
    prefix: String,
    project: String,
    allowed: bool,
    folder: Vec<String>,
    problem: String,
}

#[derive(Serialize, Clone, Debug)]
struct Question {
    server: String,
    workspace: String,
    prefix: String,
    project: String,
    folder: Vec<String>,
    instead: Vec<String>,
    people: Vec<String>,
    name: String,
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
pub struct Folders(Mutex<Inside>);

impl Folders {
    fn with<T>(&self, change: impl FnOnce(&mut Inside) -> T) -> T {
        change(&mut self.0.lock().unwrap_or_else(|broken| broken.into_inner()))
    }

    pub fn shown(&self) -> Shown {
        self.with(|i| i.shown.clone())
    }

    pub fn asks(&self) -> bool {
        self.with(|i| matches!(i.shown.state, "question" | "rules" | "risks" | "limits"))
    }
}

/// The parts of a full path, each to be shown on its own. A path is never cut: one that is too long to show gives nothing.
fn parts(path: &str) -> Option<Vec<String>> {
    let parts = path.strip_prefix('/')?;
    (path.chars().count() <= 1000).then(|| parts.split('/').map(|part| cut(part, 1000)).collect())
}

fn entry(one: Message) -> Entry {
    let allowed = !one.folder.is_empty();
    let folder = parts(&one.folder);
    let problem = if allowed && folder.is_none() { "Its path is too long to show here.".into() } else { cut(&one.problem, 1000) };
    Entry { prefix: plain(&one.prefix), project: plain(&one.project), allowed, folder: folder.unwrap_or_default(), problem }
}

/// Everything that the person must know before a yes, or nothing if it can't be shown in full.
fn question(message: Message) -> Option<Question> {
    Some(Question {
        folder: parts(&message.folder)?,
        instead: if message.instead.is_empty() { Vec::new() } else { parts(&message.instead)? },
        server: plain(&message.server),
        workspace: plain(&message.workspace),
        prefix: plain(&message.prefix),
        project: plain(&message.project),
        people: message.people.iter().map(|name| plain(name)).collect(),
        name: cut(&message.name, 1000),
    })
}

/// Loads the list. Called when the person opens it.
pub fn load(app: &AppHandle) {
    work(app, |app| list(app, String::new()));
}

/// Opens the system's window for choosing a folder, and then asks about the chosen one.
pub fn choose(window: &WebviewWindow, prefix: String) -> Result<(), &'static str> {
    let app = window.app_handle().clone();
    if !known(&app, &prefix) {
        return Ok(());
    }
    let message = format!("Choose the Git folder for {prefix}. Workngn asks you once more before agents may use it.");
    picker::folder(window, &message, move |folder| {
        // Meanwhile, the list could have changed.
        if known(&app, &prefix) {
            work(&app, move |app| allow(app, &prefix, &folder));
        }
    })
}

pub fn forbid(app: &AppHandle, prefix: String) {
    if known(app, &prefix) {
        work(app, move |app| {
            let end = talk(app, &["forbid", "--app", &prefix], |_| {});
            list(app, text(end));
        });
    }
}

/// Every rule in full, or nothing if one of them can't be shown exactly as it is.
fn lines(message: &Message) -> Option<Vec<Line>> {
    let same = |text: &str| (cut(text, 20_000) == text).then(|| text.to_string());
    let all: Option<Vec<_>> = message.lines.iter().map(|one| Some(Line { name: same(&one.name)?, value: same(&one.value)?, risk: same(&one.risk)? })).collect();
    all.filter(|all| !all.is_empty() && !message.risks.is_empty())
}

/// Lets the person change the rules of a project. The runner checks them, and only a yes to its question saves them.
pub fn rules(app: &AppHandle, prefix: String) {
    if known(app, &prefix) {
        work(app, move |app| {
            let end = talk(app, &["rules", "--app", &prefix], |message| hear_rules(app, message));
            // Whoever goes back knows that nothing was changed.
            let stopped = matches!(&end, End::Said { reason, .. } if reason == "stopped");
            list(app, if stopped { String::new() } else { text(end) });
        });
    }
}

fn hear_rules(app: &AppHandle, message: Message) {
    app.state::<Folders>().with(|i| {
        let mut form = i.shown.form.take().unwrap_or_default();
        let mut state = "rules";
        match message.kind.as_str() {
            "rules" => {
                form = Form {
                    prefix: plain(&message.prefix),
                    project: plain(&message.project),
                    suggested: message.suggested,
                    left: message.left.iter().map(|folder| cut(folder, 1000)).collect(),
                    offers: message.offers,
                    typed: message.rules,
                    news: cut(&message.text, 1000),
                    changed: message.lines.iter().map(|one| Line { name: plain(&one.name), value: cut(&one.value, 20_000), risk: String::new() }).collect(),
                    ..Default::default()
                }
            }
            // An empty text comes after "Back". Then a problem of our own stays.
            "rulesAgain" if message.text.is_empty() => {}
            "rulesAgain" => form.problem = cut(&message.text, 1000),
            "rulesQuestion" => match lines(&message) {
                Some(lines) => {
                    (form.lines, form.risks, form.problem) = (lines, message.risks.iter().map(|risk| cut(risk, 1000)).collect(), String::new());
                    state = "risks";
                }
                None => {
                    form.problem = "These rules can't be shown in full, so they can't be saved. Make them shorter.".into();
                    i.shown.form = Some(form);
                    return say(i, false); // then the runner says "rulesAgain"
                }
            },
            _ => {
                i.shown.form = Some(form);
                return;
            }
        }
        i.number += 1;
        (i.shown.state, i.shown.number, i.shown.form) = (state, i.number, Some(form));
    });
    // Nobody can answer a question that nobody sees.
    if !shell::folders_changed(app) {
        app.state::<Folders>().with(|i| tell(i, "{\"kind\":\"stop\"}"));
    }
}

/// What the person typed into the form that is on the screen. Without rules, they went back.
pub fn typed(app: &AppHandle, number: u32, rules: Option<Rules>) {
    app.state::<Folders>().with(|i| {
        if i.shown.state != "rules" || i.shown.number != number {
            return;
        }
        let Some(rules) = rules else { return tell(i, "{\"kind\":\"stop\"}") };
        let line = serde_json::json!({ "kind": "rules", "rules": rules }).to_string();
        i.number += 1; // a second click finds nothing
        i.shown.number = i.number;
        if let Some(form) = &mut i.shown.form {
            (form.typed, form.problem) = (rules, String::new());
        }
        tell(i, &line);
    });
}

/// The click below the risks. It counts once. After a no, the runner asks for the rules again.
pub fn save(app: &AppHandle, number: u32, yes: bool) {
    app.state::<Folders>().with(|i| {
        if i.shown.state == "risks" && i.shown.number == number {
            i.number += 1;
            i.shown.number = i.number;
            say(i, yes);
        }
    });
}

/// Lets the person change the limits of this computer. They see what the limits mean while they type, so saving is the yes.
pub fn limits(app: &AppHandle) {
    if app.state::<Folders>().with(|i| i.shown.state == "list") {
        work(app, |app| {
            let end = talk(app, &["rules", "--app"], |message| hear_limits(app, message));
            let stopped = matches!(&end, End::Said { reason, .. } if reason == "stopped");
            list(app, if stopped { String::new() } else { text(end) });
        });
    }
}

fn hear_limits(app: &AppHandle, message: Message) {
    app.state::<Folders>().with(|i| {
        let mut form = i.shown.limits.take().unwrap_or_default();
        match message.kind.as_str() {
            "limits" => {
                let risks = message.risks.iter().map(|risk| cut(risk, 1000)).collect();
                form = LimitsForm { typed: message.limits, most: message.most, news: cut(&message.text, 1000), risks, ..Default::default() };
            }
            "limitsAgain" => form.problem = cut(&message.text, 1000),
            _ => {}
        }
        i.number += 1;
        (i.shown.state, i.shown.number, i.shown.limits) = ("limits", i.number, Some(form));
    });
    if !shell::folders_changed(app) {
        app.state::<Folders>().with(|i| tell(i, "{\"kind\":\"stop\"}"));
    }
}

/// The limits that the person saves. Without any, they went back.
pub fn save_limits(app: &AppHandle, number: u32, limits: Option<Limits>) {
    app.state::<Folders>().with(|i| {
        if i.shown.state != "limits" || i.shown.number != number {
            return;
        }
        let Some(limits) = limits else { return tell(i, "{\"kind\":\"stop\"}") };
        let line = serde_json::json!({ "kind": "limits", "limits": limits }).to_string();
        i.number += 1; // a second click finds nothing
        i.shown.number = i.number;
        if let Some(form) = &mut i.shown.limits {
            (form.typed, form.problem) = (limits, String::new());
        }
        tell(i, &line);
    });
}

/// Only a project from the list on the screen, and never a word that the runner could read as something else.
fn known(app: &AppHandle, prefix: &str) -> bool {
    prefix.chars().all(|c| c.is_ascii_alphanumeric())
        && app.state::<Folders>().with(|i| i.shown.state == "list" && i.shown.list.iter().any(|one| one.prefix == prefix))
}

fn allow(app: &AppHandle, prefix: &str, folder: &str) {
    let mut problem = None;
    let end = talk(app, &["allow", "--app", prefix, folder], |message| {
        if message.kind != "folderQuestion" {
            return;
        }
        let number = match question(message) {
            Some(question) => app.state::<Folders>().with(|i| {
                i.number += 1;
                (i.shown.state, i.shown.number, i.shown.question) = ("question", i.number, Some(question));
                i.number
            }),
            None => {
                problem = Some("This path is too long to show in full, so nothing was allowed.");
                return app.state::<Folders>().with(|i| say(i, false));
            }
        };
        // Nobody can answer a question that nobody sees.
        if !shell::folders_changed(app) {
            answer(app, number, false);
        }
    });
    list(app, problem.map_or_else(|| text(end), Into::into));
}

/// Gets the newest list and shows it, together with how the last step went.
fn list(app: &AppHandle, before: String) {
    let mut found = None;
    let end = talk(app, &["folders", "--app"], |message| {
        if message.kind == "folders" {
            found = Some(message);
        }
    });
    let worked = matches!(&end, End::Said { reason, .. } if reason == "done");
    let now = text(end);
    // "Done." says nothing about a list. What follows it does.
    let now = if worked { now.trim_start_matches("Done.").trim() } else { &now };
    let text = [before.as_str(), now].into_iter().filter(|text| !text.is_empty()).collect::<Vec<_>>().join(" ");
    set(app, match found {
        Some(found) if worked => Shown {
            state: "list",
            server: plain(&found.server),
            workspace: plain(&found.workspace),
            text,
            list: found.list.into_iter().map(entry).collect(),
            ..Default::default()
        },
        _ => Shown { state: "failed", text, ..Default::default() },
    });
}

fn text(end: End) -> String {
    match end {
        End::Said { text, .. } => text,
        End::Unsupported => "This version of the app can't do this yet.".into(),
        End::Crash => "This didn't work. Try it again.".into(),
    }
}

fn set(app: &AppHandle, shown: Shown) {
    app.state::<Folders>().with(|i| i.shown = shown);
    shell::folders_changed(app);
}

/// Does one thing after the other, in the background.
fn work(app: &AppHandle, what: impl FnOnce(&AppHandle) + Send + 'static) {
    if app.state::<Folders>().with(|i| std::mem::replace(&mut i.busy, true)) {
        return;
    }
    set(app, Shown { state: "working", ..Default::default() });
    let app = app.clone();
    thread::spawn(move || {
        what(&app);
        app.state::<Folders>().with(|i| i.busy = false);
    });
}

fn talk(app: &AppHandle, words: &[&str], hear: impl FnMut(Message)) -> End {
    // The input stays open until the runner has ended, because a closed one means stop.
    computer::run(channel::RUNNER, words, |input| app.state::<Folders>().with(|i| i.input = input), hear)
}

fn say(inside: &mut Inside, yes: bool) {
    tell(inside, &format!("{{\"kind\":\"answer\",\"yes\":{yes}}}"));
}

fn tell(inside: &mut Inside, line: &str) {
    if let Some(input) = &mut inside.input {
        let _ = input.write_all(format!("{line}\n").as_bytes());
    }
}

/// The click in the app's own window. It counts once, and only for the question that was on the screen.
pub fn answer(app: &AppHandle, number: u32, yes: bool) {
    let counts = app.state::<Folders>().with(|i| {
        if i.shown.state != "question" || i.shown.number != number {
            return false;
        }
        i.shown = Shown { state: "working", ..Default::default() };
        say(i, yes);
        true
    });
    if counts {
        shell::folders_changed(app); // the question and its buttons disappear
    }
}

/// Closing the window with the question means no, and so does showing something else in it.
pub fn closed(app: &AppHandle) {
    let number = app.state::<Folders>().with(|i| {
        if matches!(i.shown.state, "rules" | "risks" | "limits") {
            i.shown = Shown { state: "working", ..Default::default() };
            tell(i, "{\"kind\":\"stop\"}");
        }
        i.shown.number
    });
    answer(app, number, false);
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_path_is_shown_in_full_or_not_at_all() {
        assert_eq!(parts("/Users/ana/a b").unwrap(), ["Users", "ana", "a b"]);
        assert_eq!(parts("/a\u{202e}b/c").unwrap(), ["a\u{fffd}b", "c"]);
        let all = format!("/{}/{}", "a".repeat(255), "b".repeat(700));
        assert_eq!(parts(&all).unwrap().iter().map(|part| part.len() + 1).sum::<usize>(), all.len());
        assert_eq!(parts(&format!("/{}", "a".repeat(1000))), None);
        assert_eq!(parts("not/full"), None);
        assert_eq!(parts(""), None);
    }

    #[test]
    fn rules_are_shown_exactly_or_cant_be_saved() {
        let ask = |value: &str| lines(&Message { risks: vec!["a risk".into()], lines: vec![Message { name: "Commands".into(), value: value.into(), ..Default::default() }], ..Default::default() });
        assert_eq!(ask("go test *").unwrap()[0].value, "go test *");
        assert_eq!(ask(&"x".repeat(20_000)).unwrap()[0].value.len(), 20_000);
        assert!(ask(&"x".repeat(20_001)).is_none() && ask("go \u{202e}test").is_none());
        assert!(lines(&Message::default()).is_none());
    }

    #[test]
    fn a_question_that_cant_be_shown_in_full_is_no_question() {
        let ask = |folder: &str, instead: &str| question(Message { folder: folder.into(), instead: instead.into(), ..Default::default() });
        let long = "/a".repeat(501);
        assert!(ask("/a", "").is_some_and(|q| q.instead.is_empty()));
        assert!(ask("/a", "/b").is_some());
        assert!(ask(&long, "").is_none() && ask("/a", &long).is_none() && ask("", "").is_none());
    }
}
