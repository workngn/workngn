//! Looks after the runner, the program that connects this computer. The app starts it with fixed words and
//! talks to it in short messages, one per line. The page of a server can only ask for a code. Whether this
//! computer gets connected is decided by a click in the app's own window.
use crate::{channel, coding::Coding, folders::Folders, key::Key, local, service::Service, shell, updates};
use serde::{Deserialize, Serialize};
use std::{
    ffi::OsStr,
    io::{BufRead, BufReader, Read, Write},
    process::{ChildStdin, Command, Stdio},
    sync::{Mutex, mpsc},
    thread,
    time::{Duration, Instant},
};
use tauri::{AppHandle, Manager, Url};

/// What the runner says. Unknown kinds and fields are ignored, because later runners say more.
#[derive(Deserialize, Default, Debug)]
#[serde(default, rename_all = "camelCase")]
pub struct Message {
    pub kind: String,
    pub code: String,
    pub seconds_left: u64,
    pub email: String,
    pub name: String,
    pub workspace: String,
    pub computer: String,
    pub server: String,
    pub connected: bool,
    pub unfinished: bool,
    pub reason: String,
    pub text: String,
    pub prefix: String,
    pub project: String,
    pub folder: String,
    pub instead: String,
    pub problem: String,
    pub people: Vec<String>,
    pub list: Vec<Message>,
    pub tickets: Vec<String>,
    pub preparing: bool,
    pub git: String,
    pub git_version: String,
    pub claude: String,
    pub version: String,
    pub key: String,
    /// The same for the key of Kimi. Only a runner that can start Kimi says it.
    pub kimi_key: String,
    /// Whether the person has connected no coding tool yet, although one works here.
    pub no_tool: bool,
    /// The same for the one of OpenAI or Google. Both share one place.
    #[serde(rename = "openCodeKey")]
    pub open_code_key: String,
    /// With `serviceAgain`: whose key is missing.
    pub company: String,
    pub saved: String,
    #[serde(rename = "openCode")]
    pub open_code: Option<OpenCode>,
    pub address: String,
    pub model: String,
    pub answers: Option<bool>,
    pub suggested: bool,
    pub left: Vec<String>,
    pub offers: Vec<String>,
    pub rules: Rules,
    pub limits: Limits,
    pub most: Limits,
    pub lines: Vec<Message>,
    pub tool: String,
    pub codex_approval: bool,
    pub action: String,
    pub ticket: Option<String>,
    pub challenge: String,
    pub state: String,
    pub others: Vec<Message>,
    pub value: String,
    pub risk: String,
    pub risks: Vec<String>,
    // From the server on this computer, see local.rs. Its address comes in `address`.
    pub link: String,
    pub account: String,
    pub kept: u32,
    pub backup: Option<local::Backup>,
    pub backups: Vec<local::Backup>,
}

/// Who answers OpenCode on this computer. Only a runner that can start OpenCode says it.
#[derive(Deserialize, Clone, Default, Debug)]
#[serde(default)]
pub struct OpenCode {
    pub state: String,
    pub address: String,
    pub model: String,
}

/// The limits of this computer as the person types them. The runner checks them.
#[derive(Deserialize, Serialize, Clone, Default, Debug)]
#[serde(default)]
pub struct Limits {
    minutes: String,
    cost: String,
    day: String,
}

/// The rules of a project as the person types them. The runner takes them apart and checks them.
#[derive(Deserialize, Serialize, Clone, Default, Debug)]
#[serde(default)]
pub struct Rules {
    from: String,
    prepare: String,
    commands: String,
    read: String,
    websites: String,
    show: bool,
    approve: bool,
    #[serde(rename = "openCode")]
    open_code: bool,
    codex: bool,
    kimi: bool,
}

/// What the app's own window shows about this computer. The texts can come from other people.
#[derive(Serialize, Clone, Default, Debug)]
pub struct Shown {
    /// Empty until the runner has said for the first time how it is, then "none", "connecting", "question", "online", "waiting", "offline", "stopped" or "unsupported"
    pub state: &'static str,
    /// Which question this is, so that a click can never answer another one.
    pub number: u32,
    pub server: String,
    pub workspace: String,
    pub computer: String,
    pub email: String,
    pub name: String,
    pub text: String,
    /// Includes preparation so quitting and updating still wait for the run.
    pub work: Vec<String>,
    pub preparing: bool,
    /// The latest failed command stays in this window after the run ends.
    pub preparation_failure: String,
}

/// What the page gets. It enters the code for the person who is signed in.
#[derive(Serialize, Clone, Debug)]
#[serde(rename_all = "camelCase")]
pub struct Code {
    code: String,
    seconds_left: u64,
}

#[derive(Default)]
struct Inside {
    shown: Shown,
    input: Option<ChildStdin>,
    number: u32,
    /// Somebody looks after the runner right now. There is never a second one.
    busy: bool,
    quitting: bool,
    /// Another runner is open, and nobody here knows what it does.
    elsewhere: bool,
    code: Option<(Code, Instant)>,
    asked: Vec<Instant>,
}

#[derive(Default)]
pub struct Computer(Mutex<Inside>);

impl Computer {
    fn with<T>(&self, change: impl FnOnce(&mut Inside) -> T) -> T {
        change(&mut self.0.lock().unwrap_or_else(|broken| broken.into_inner()))
    }

    pub fn shown(&self) -> Shown {
        self.with(|i| i.shown.clone())
    }

    /// Whether this computer belongs to this server, and whether this app can connect it at all.
    pub fn seen_from(&self, server: &Url) -> (bool, bool) {
        let end = Instant::now() + Duration::from_secs(5);
        while self.shown().state.is_empty() && Instant::now() < end {
            thread::sleep(Duration::from_millis(20));
        }
        let shown = self.shown();
        let known = matches!(shown.state, "online" | "waiting" | "offline" | "stopped");
        let same = Url::parse(&shown.server).is_ok_and(|url| url.origin() == server.origin());
        (known && same, !matches!(shown.state, "" | "unsupported"))
    }
}

/// How one run of the runner ended.
#[derive(Debug, PartialEq)]
pub enum End {
    Said { reason: String, text: String },
    Crash,
    /// This runner doesn't know the messages for the app.
    Unsupported,
}

#[derive(Debug, PartialEq)]
enum Next {
    Stop,
    Again(Duration),
    GiveUp,
}

const FORGET: Duration = Duration::from_secs(600);

/// Starts again only after a crash or an error, with growing pauses, and not after the fifth in 10 minutes.
fn next(end: &End, crashes: &mut Vec<Instant>, now: Instant) -> Next {
    match end {
        End::Unsupported => return Next::Stop,
        End::Said { reason, .. } if reason != "error" => return Next::Stop,
        _ => {}
    }
    crashes.retain(|crash| now.duration_since(*crash) < FORGET);
    crashes.push(now);
    if crashes.len() >= 5 { Next::GiveUp } else { Next::Again(Duration::from_secs(1 << (crashes.len() - 1))) }
}

/// After a restart of the app, the runner from before can still be saving an agent's work. It gives itself
/// 2 minutes for that, after up to 10 seconds to stop the agent.
fn still_ends(end: &End, since: Duration) -> bool {
    matches!(end, End::Said { reason, .. } if reason == "alreadyOpen") && since < Duration::from_secs(150)
}

/// Other people choose these names. Hidden signs could turn a text around or make two of them look the same.
pub fn plain(text: &str) -> String {
    cut(text, 200)
}

/// The same for longer texts. What is missing at the end is never missing silently.
pub fn cut(text: &str, most: usize) -> String {
    let hidden = |c: char| {
        c.is_control() || matches!(c, '\u{ad}' | '\u{61c}' | '\u{180e}' | '\u{200b}'..='\u{200f}' | '\u{2028}'..='\u{202e}' | '\u{2060}'..='\u{206f}' | '\u{feff}')
    };
    let end = if text.chars().count() > most { "…" } else { "" };
    text.chars().take(most).map(|c| if hidden(c) { '\u{fffd}' } else { c }).chain(end.chars()).collect()
}

/// An email address decides the answer, so letters that only look like others are written out.
fn email(text: &str) -> String {
    text.chars().take(320).map(|c| if c.is_ascii_graphic() { c.to_string() } else { format!("\\u{:04x}", c as u32) }).collect()
}

fn talk(app: &AppHandle, words: &[&str], hear: impl FnMut(Message)) -> End {
    let keep = |input: Option<ChildStdin>| app.state::<Computer>().with(|i| i.input = input.filter(|_| !i.quitting));
    let end = run(channel::RUNNER, words, keep, hear);
    if matches!(&end, End::Said { reason, .. } if reason == "alreadyOpen") {
        app.state::<Computer>().with(|i| i.elsewhere = true);
    }
    end
}

/// Runs a program that is packed into the app once, the runner or the server, and returns when it has ended. `keep` gets
/// its input, and nothing at the end. A closed input means stop.
pub fn run(name: &str, words: &[impl AsRef<OsStr>], keep: impl Fn(Option<ChildStdin>), mut hear: impl FnMut(Message)) -> End {
    let program = std::env::current_exe().ok().and_then(|own| Some(own.parent()?.join(format!("{name}{}", std::env::consts::EXE_SUFFIX))));
    let started = program.ok_or(std::io::ErrorKind::NotFound.into()).and_then(|program| {
        let mut runner = Command::new(program);
        // Otherwise, Windows would open a black window for it.
        #[cfg(target_os = "windows")]
        std::os::windows::process::CommandExt::creation_flags(&mut runner, 0x0800_0000); // CREATE_NO_WINDOW
        runner.args(words).stdin(Stdio::piped()).stdout(Stdio::piped()).spawn()
    });
    let mut child = match started {
        Ok(child) => child,
        Err(e) => {
            eprintln!("{name} didn't start: {e}");
            return End::Crash;
        }
    };
    keep(child.stdin.take());
    let mut end = None;
    if let Some(output) = child.stdout.take() {
        let mut lines = BufReader::new(output);
        loop {
            let mut line = Vec::new();
            match lines.by_ref().take(1 << 20).read_until(b'\n', &mut line) {
                Ok(0) | Err(_) => break,
                Ok(_) => {}
            }
            let Ok(message) = serde_json::from_slice::<Message>(&line) else { continue };
            if message.kind == "ended" {
                end = Some(End::Said { reason: message.reason, text: cut(&message.text, 1000) });
            } else {
                hear(message);
            }
        }
    }
    hear(Message { kind: "closed".into(), ..Default::default() }); // before it has ended, which can take longer
    let code = child.wait().ok().and_then(|status| status.code());
    keep(None);
    end.unwrap_or(if code == Some(2) { End::Unsupported } else { End::Crash })
}

/// Reserves the runner for one thread. The caller must call release at the end.
fn reserve(app: &AppHandle) -> bool {
    app.state::<Computer>().with(|i| !i.quitting && !std::mem::replace(&mut i.busy, true))
}

fn release(app: &AppHandle) {
    app.state::<Computer>().with(|i| i.busy = false);
}

fn set(app: &AppHandle, change: impl FnOnce(&mut Shown)) {
    let computer = app.state::<Computer>();
    let quitting = computer.with(|i| {
        change(&mut i.shown);
        i.quitting
    });
    if !quitting {
        shell::computer_changed(app);
    }
}

/// Goes online if this computer is connected. Called when the app opens, and by "Try again".
pub fn start(app: &AppHandle) {
    if !reserve(app) {
        return;
    }
    let app = app.clone();
    thread::spawn(move || {
        let mut status = None;
        let end = talk(&app, &["status", "--app"], |message| {
            if message.kind == "status" {
                status = Some(message);
            }
        });
        match status {
            Some(status) if status.connected => {
                set(&app, |s| {
                    *s = Shown {
                        state: "offline",
                        server: plain(&status.server),
                        workspace: plain(&status.workspace),
                        computer: plain(&status.computer),
                        ..Default::default()
                    }
                });
                stay(&app, None);
            }
            Some(status) if status.unfinished => set(&app, |s| {
                let text = format!("The server {} didn't answer your last yes. Open Computers there and connect this computer again.", plain(&status.server));
                *s = Shown { state: "none", text, ..Default::default() }
            }),
            Some(_) => set(&app, |s| *s = Shown { state: "none", ..Default::default() }),
            None => set(&app, |s| {
                let (state, text) = match end {
                    End::Unsupported => ("unsupported", String::new()),
                    // Agents can't work on this system at all, and the runner says so.
                    End::Said { reason, text } if reason == "unsupported" => ("unsupported", text),
                    End::Said { text, .. } => ("stopped", text),
                    End::Crash => ("stopped", "The app couldn't find out whether this computer is connected.".into()),
                };
                *s = Shown { state, text, ..Default::default() }
            }),
        }
        release(&app);
    });
}

/// Keeps the runner going until there is a reason to stop. `before` is how it ended just now.
fn stay(app: &AppHandle, mut before: Option<End>) {
    let (mut crashes, begin) = (Vec::new(), Instant::now());
    loop {
        let end = before.take().unwrap_or_else(|| talk(app, &["run", "--app"], |message| hear(app, message, None)));
        let quitting = || app.state::<Computer>().with(|i| i.quitting);
        if quitting() {
            return;
        }
        if !app.state::<Computer>().shown().work.is_empty() {
            set(app, |s| (s.work, s.preparing) = (Vec::new(), false)); // no runner, no agent
        }
        if still_ends(&end, begin.elapsed()) {
            set(app, |s| (s.state, s.text) = ("waiting", String::new()));
            thread::sleep(Duration::from_secs(2));
            if quitting() {
                return;
            }
            continue;
        }
        match next(&end, &mut crashes, Instant::now()) {
            Next::Again(pause) => {
                set(app, |s| s.state = "offline");
                thread::sleep(pause);
                if quitting() {
                    return;
                }
            }
            Next::GiveUp => {
                let text = match end {
                    End::Said { text, .. } => text,
                    _ => "The part of the app that connects this computer stopped several times.".into(),
                };
                set(app, |s| (s.state, s.text) = ("stopped", text));
                return shell::warn_computer(app);
            }
            Next::Stop => {
                let (reason, text) = match end {
                    End::Said { reason, text } => (reason, text),
                    _ => Default::default(),
                };
                if matches!(reason.as_str(), "disconnected" | "notMember" | "notConnected") {
                    return set(app, |s| *s = Shown { state: "none", text, ..Default::default() });
                }
                set(app, |s| (s.state, s.text) = ("stopped", text));
                // The person must know about these two. Another runner in a terminal is no problem.
                if reason == "takenOver" || reason == "wrongVersion" {
                    shell::warn_computer(app);
                }
                if reason == "wrongVersion" {
                    updates::needed(app);
                }
                return;
            }
        }
    }
}

/// Stops the runner for a moment if no agent works, and says whether it has ended. Then the caller starts it again.
pub fn rest(app: &AppHandle) -> bool {
    let computer = app.state::<Computer>();
    let asked = computer.with(|i| {
        let may = i.busy && i.shown.work.is_empty() && matches!(i.shown.state, "online" | "waiting" | "offline");
        if may {
            say(i, r#"{"kind":"stop"}"#);
        }
        may
    });
    let end = Instant::now() + Duration::from_secs(10);
    while asked && Instant::now() < end {
        if !computer.with(|i| i.busy) {
            return true;
        }
        thread::sleep(Duration::from_millis(20));
    }
    if asked {
        // It still saves. The caller goes on without it, so it comes back from here.
        let app = app.clone();
        thread::spawn(move || {
            while app.state::<Computer>().with(|i| i.busy && !i.quitting) {
                thread::sleep(Duration::from_millis(200));
            }
            start(&app);
        });
    }
    false
}

type Waiting = mpsc::Sender<Option<Code>>;

fn hear(app: &AppHandle, message: Message, connecting: Option<(&Url, &Waiting)>) {
    app.state::<Computer>().with(|i| i.elsewhere = false); // it's our runner that speaks
    match (message.kind.as_str(), connecting) {
        ("online", _) => set(app, |s| (s.state, s.text) = ("online", String::new())),
        ("offline", _) => set(app, |s| (s.state, s.text) = ("offline", plain(&message.text))),
        // Always the whole list. Without a connection, an agent goes on for a while.
        ("work", _) => set(app, |s| {
            s.work = message.tickets.iter().take(20).map(|ticket| cut(ticket, 40)).collect();
            s.preparing = message.preparing && !s.work.is_empty();
        }),
        ("prepareFailed", _) => set(app, |s| {
            s.preparation_failure = message.text.lines().take(20).map(|line| cut(line, 4100)).collect::<Vec<_>>().join("\n");
        }),
        ("code", Some((_, waiting))) => {
            let code = Code { code: plain(&message.code), seconds_left: message.seconds_left };
            app.state::<Computer>().with(|i| i.code = Some((code.clone(), Instant::now())));
            let _ = waiting.send(Some(code));
        }
        ("question", Some((server, _))) => {
            let shown = Shown {
                state: "question",
                number: app.state::<Computer>().with(|i| {
                    i.number += 1;
                    i.number
                }),
                server: server.as_str().trim_end_matches('/').into(),
                workspace: plain(&message.workspace),
                email: email(&message.email),
                name: plain(&message.name),
                ..Default::default()
            };
            app.state::<Computer>().with(|i| (i.shown, i.code) = (shown, None));
            shell::show_computer(app);
        }
        ("connected", Some((server, _))) => set(app, |s| {
            *s = Shown {
                state: "offline", // until it says that it is online
                server: server.as_str().trim_end_matches('/').into(),
                workspace: plain(&message.workspace),
                computer: plain(&message.computer),
                ..Default::default()
            }
        }),
        _ => {}
    }
}

/// Whether the app's own window has a form or a question open that isn't about connecting this computer.
pub fn other_asks(app: &AppHandle) -> bool {
    app.state::<Folders>().asks() || app.state::<Key>().asks() || app.state::<Service>().asks() || app.state::<Coding>().asks()
}

/// The page asks for a code. This connects nothing yet. The page learns only that it isn't possible, and
/// the person reads the reason in the app's own window.
pub fn connect(app: &AppHandle, server: Url) -> Result<Code, &'static str> {
    const NO: &str = "This isn't possible now. The app shows the reason.";
    let computer = app.state::<Computer>();
    // Somebody closed the page's window with the code and asks again.
    let kept = computer.with(|i| {
        let (code, since) = i.code.clone()?;
        let left = code.seconds_left.checked_sub(since.elapsed().as_secs())?;
        (i.shown.server == server.as_str()).then_some(Code { seconds_left: left, ..code })
    });
    if let Some(code) = kept {
        return Ok(code);
    }
    let often = computer.with(|i| {
        i.asked.retain(|before| before.elapsed() < FORGET);
        i.asked.push(Instant::now());
        i.asked.len() > 5
    });
    if often {
        return Err("Too many tries. Wait a few minutes.");
    }
    if !reserve(app) {
        // An open question stays where it is. Otherwise, a page could push it under a click that was meant for the page.
        if computer.shown().state != "question" && !other_asks(app) {
            shell::show_computer(app);
        }
        return Err(NO);
    }
    set(app, |s| *s = Shown { state: "connecting", server: server.to_string(), ..Default::default() });
    let (waiting, wait) = mpsc::channel();
    let own = app.clone();
    thread::spawn(move || {
        let mut connected = false;
        let end = talk(&own, &["connect", "--app", server.as_str()], |message| {
            connected |= message.kind == "connected";
            hear(&own, message, Some((&server, &waiting)));
        });
        let asked = own.state::<Computer>().with(|i| {
            i.code = None;
            i.shown.state != "connecting" || !i.shown.name.is_empty()
        });
        let already = matches!(&end, End::Said { reason, .. } if reason == "alreadyConnected");
        if connected {
            stay(&own, Some(end));
        } else {
            let (reason, text) = match end {
                End::Said { reason, text } => (reason, text),
                End::Unsupported => (String::new(), "This version of the app can't connect this computer yet.".into()),
                End::Crash => (String::new(), "Connecting didn't work. Try it again.".into()),
            };
            set(&own, |s| *s = Shown { state: "none", text, ..Default::default() });
            // Nobody needs to hear that they said no, or that a code ended which nobody used.
            if !(reason == "refused" || reason == "stopped" || reason == "codeExpired" && !asked) {
                shell::warn_computer(&own);
            }
        }
        let _ = waiting.send(None);
        release(&own);
        if already {
            start(&own); // then the window says where it is connected
        }
    });
    wait.recv_timeout(Duration::from_secs(20)).ok().flatten().ok_or(NO)
}

/// The click in the app's own window. It counts once, and only for the question that was on the screen.
pub fn answer(app: &AppHandle, number: u32, yes: bool) -> bool {
    let counts = app.state::<Computer>().with(|i| {
        if i.shown.state != "question" || i.shown.number != number {
            return false;
        }
        i.shown.state = "connecting";
        say(i, if yes { r#"{"kind":"answer","yes":true}"# } else { r#"{"kind":"answer","yes":false}"# });
        true
    });
    if counts {
        shell::computer_changed(app); // the question and its buttons disappear
    }
    counts
}

/// Closing the window with the question means no.
pub fn closed(app: &AppHandle) {
    let shown = app.state::<Computer>().shown();
    answer(app, shown.number, false);
}

/// The person chose another server, so an open question about the old one ends.
pub fn cancel(app: &AppHandle) {
    app.state::<Computer>().with(|i| {
        if matches!(i.shown.state, "connecting" | "question") {
            say(i, r#"{"kind":"stop"}"#);
        }
    });
}

fn say(inside: &mut Inside, line: &str) {
    if let Some(input) = &mut inside.input {
        let _ = input.write_all(format!("{line}\n").as_bytes());
    }
}

/// Asks the runner to stop and gives it a moment. If it needs longer, it goes on stopping by itself.
/// Says whether it has ended and no agent worked. Whenever that isn't sure, the answer is no.
pub fn quit(app: &AppHandle) -> bool {
    let Some(computer) = app.try_state::<Computer>() else { return false };
    computer.with(|i| {
        i.quitting = true;
        say(i, r#"{"kind":"stop"}"#);
        // The input stays open until the app has ended, because the runner may still want to read the line.
    });
    let end = Instant::now() + Duration::from_secs(3);
    while computer.with(|i| i.input.is_some()) && Instant::now() < end {
        thread::sleep(Duration::from_millis(20));
    }
    computer.with(|i| i.input.is_none() && !i.elsewhere && !i.shown.state.is_empty() && i.shown.work.is_empty())
}

#[cfg(test)]
mod tests {
    use super::*;

    fn said(reason: &str) -> End {
        End::Said { reason: reason.into(), text: String::new() }
    }

    #[test]
    fn starts_again_only_after_a_crash_and_not_for_ever() {
        let begin = Instant::now();
        let at = |seconds| begin + Duration::from_secs(seconds);
        for reason in ["stopped", "disconnected", "notMember", "takenOver", "wrongVersion", "alreadyOpen", "notConnected", "refused", "something new"] {
            assert_eq!(next(&said(reason), &mut Vec::new(), begin), Next::Stop, "{reason}");
        }
        assert_eq!(next(&End::Unsupported, &mut Vec::new(), begin), Next::Stop);
        let mut crashes = Vec::new();
        for (i, end) in [End::Crash, said("error"), End::Crash, End::Crash].iter().enumerate() {
            assert_eq!(next(end, &mut crashes, at(i as u64)), Next::Again(Duration::from_secs(1 << i)));
        }
        assert_eq!(next(&End::Crash, &mut crashes, at(599)), Next::GiveUp);
        assert_eq!(next(&End::Crash, &mut crashes, at(1300)), Next::Again(Duration::from_secs(1)));
    }

    #[test]
    fn waits_until_the_runner_from_before_has_saved() {
        let after = Duration::from_secs;
        assert!(still_ends(&said("alreadyOpen"), after(149)));
        assert!(!still_ends(&said("alreadyOpen"), after(150)));
        assert!(!still_ends(&said("takenOver"), after(1)));
        assert!(!still_ends(&End::Crash, after(1)));
    }

    #[test]
    fn names_and_addresses_of_others_cant_pretend() {
        assert_eq!(plain("Ana Müller"), "Ana Müller");
        assert_eq!(plain("a\u{202e}b\nc"), "a\u{fffd}b\u{fffd}c");
        assert_eq!(cut("abc", 3), "abc");
        assert_eq!(cut("abcd", 3), "abc…");
        assert_eq!(email("ana@example.com"), "ana@example.com");
        assert_eq!(email("\u{430}na@example.com"), "\\u0430na@example.com");
    }

    #[test]
    fn ignores_what_it_does_not_know() {
        let message: Message = serde_json::from_str(r#"{"kind":"run","later":{"a":1}}"#).unwrap();
        assert_eq!(message.kind, "run");
    }
}
