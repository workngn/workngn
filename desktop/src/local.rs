//! Workngn on this computer: the app starts a server of its own, for one person, and stops it when it quits. The
//! server is a program beside this one, and talks like the runner: short messages, one per line.
use crate::{
    address, channel,
    computer::{self, End, Message, cut},
    quiet, shell,
};
use serde::{Deserialize, Serialize};
use std::{
    ffi::OsStr,
    io::Write,
    path::PathBuf,
    process::ChildStdin,
    sync::Mutex,
    thread,
    time::{Duration, Instant},
};
use tauri::{AppHandle, Manager, Url};

/// "yes" when the server is packed into this app, and "later" where it doesn't work yet. Decided by build.sh.
/// Without it, the app only joins teams, and says nothing about this.
pub const HERE: Option<&str> = option_env!("WORKNGN_LOCAL");

/// What the app's own window shows about it.
#[derive(Serialize, Clone, Default, Debug, PartialEq)]
pub struct Shown {
    /// "name", "starting" or "fault"
    pub step: &'static str,
    /// Whether this person starts for the first time.
    pub first: bool,
    /// Whether a new version changes the data first. With much data, that takes minutes.
    pub updating: bool,
    /// Whether a backup takes the place of what is there now.
    pub opening: bool,
    /// What is wrong with the name.
    pub problem: String,
    /// Why it doesn't run, and what the server says about that.
    pub reason: String,
    pub text: String,
}

/// A backup as the server describes it.
#[derive(Serialize, Deserialize, Clone, Default, Debug)]
#[serde(default)]
pub struct Backup {
    pub name: String,
    pub path: String,
    /// "saved" by this person, or made by itself before an "update", before going "back" or before an "opening"
    pub why: String,
    /// Milliseconds since 1970
    pub made: i64,
    pub size: u64,
    pub files: u64,
    /// Uploaded files that it doesn't hold, because they were gone from this computer already.
    pub missing: u64,
    pub opens: bool,
    /// Only a newer version can open it.
    pub newer: bool,
}

/// The page about backups.
#[derive(Serialize, Clone, Default, Debug)]
pub struct Backups {
    /// Whether our server runs, so that all this is possible.
    pub runs: bool,
    /// How many stay from before an update, and as many from before going back.
    pub kept: u32,
    /// None until the server has said it.
    pub list: Option<Vec<Backup>>,
    pub saving: bool,
    pub saved: Option<Backup>,
    /// Why the last one wasn't saved, and what the server says about that.
    pub reason: String,
    pub text: String,
}

/// The page for somebody who forgot their password.
#[derive(Serialize, Clone, Default, Debug)]
pub struct Forgotten {
    /// A button was clicked, and the server hasn't answered yet.
    pub busy: bool,
    pub problem: String,
    /// No account here can be opened this way, so there is nothing to click.
    pub nobody: bool,
}

#[derive(Default)]
struct Inside {
    shown: Shown,
    backups: Backups,
    forgotten: Forgotten,
    /// The backup that the next start opens, once.
    open: Option<String>,
    /// Why a backup wasn't opened. The person reads that before the workspace opens as it was.
    unopened: Option<String>,
    input: Option<ChildStdin>,
    /// Somebody looks after the server right now. There is never a second one.
    busy: bool,
    /// The person wants it. Otherwise, it stops.
    wanted: bool,
    /// We have asked it to stop, so its end is no fault.
    asked: bool,
    /// It was already open, started by somebody else.
    elsewhere: bool,
    quitting: bool,
    /// Where it answers. Only from "ready" until its output closes.
    address: Option<Url>,
    /// Who can sign in there: "none", "name" for an account that only this app opens, or "password".
    account: String,
    /// It has to answer whether this person can sign in.
    asking: bool,
    /// Its page was opened, so it needs no new link.
    arrived: bool,
    name: Option<String>,
}

#[derive(Default)]
pub struct Local(Mutex<Inside>);

impl Local {
    fn with<T>(&self, change: impl FnOnce(&mut Inside) -> T) -> T {
        change(&mut self.0.lock().unwrap_or_else(|broken| broken.into_inner()))
    }

    pub fn backups(&self) -> Backups {
        self.with(|i| Backups { runs: runs(i), ..i.backups.clone() })
    }

    pub fn forgotten(&self) -> Forgotten {
        self.with(|i| i.forgotten.clone())
    }

    /// Whether the app can help after a forgotten password: only while the server that it started itself runs.
    pub fn helps(&self) -> bool {
        self.with(|i| helps(i))
    }

    pub fn shown(&self) -> Shown {
        self.with(|i| i.shown.clone())
    }
}

/// Whether our own server runs, and nobody has asked it to stop.
fn runs(inside: &Inside) -> bool {
    inside.address.is_some() && !inside.elsewhere && !inside.asked
}

fn helps(inside: &Inside) -> bool {
    runs(inside) && inside.wanted && inside.account == "password"
}

fn say(inside: &mut Inside, message: serde_json::Value) {
    if let Some(input) = &mut inside.input {
        let _ = input.write_all(format!("{message}\n").as_bytes());
    }
}

/// Asks for a link that signs this person in once, or for the name of somebody new. False if they sign in by themselves.
fn ask(inside: &mut Inside) -> bool {
    match (inside.account.as_str(), inside.name.clone()) {
        ("none", None) => inside.shown = Shown { step: "name", first: true, ..Default::default() },
        ("none" | "name", _) if inside.asking => {}
        ("none", Some(name)) => {
            inside.asking = true;
            say(inside, serde_json::json!({"kind": "signIn", "name": name}));
        }
        ("name", _) => {
            inside.asking = true;
            say(inside, serde_json::json!({"kind": "signIn"}));
        }
        _ => return false,
    }
    true
}

/// Only an address of this computer counts, whatever the program says.
fn own_address(text: &str) -> Option<Url> {
    let url = address::read(text).ok()?;
    (url.scheme() == "http" && url.host_str() == Some("127.0.0.1") && url.port().is_some()).then_some(url)
}

/// The page of a link, without the server. It can hold a secret, so nobody writes it down.
fn page(link: &str, server: &Url) -> Option<String> {
    let link = Url::parse(link).ok().filter(|link| address::way(link, server) == address::Way::Stay)?;
    Some(link.as_str()[link.origin().ascii_serialization().len()..].to_owned())
}

/// The person wants to use it on this computer, or opens the app again.
pub fn start(app: &AppHandle) {
    let known = app.state::<shell::Shell>().was_here();
    let local = app.state::<Local>();
    // Only for somebody new. If a workspace was here and has no account now, a question is better than an empty one.
    let person = if known { None } else { person(app) };
    let (begins, open) = local.with(|i| {
        i.wanted = true;
        i.name = i.name.take().or(person);
        let open = i.address.clone().filter(|_| !i.asked);
        if (!i.arrived || open.is_none()) && !(i.busy && (i.shown.updating || i.shown.opening)) {
            let step = if known || i.name.is_some() { "starting" } else { "name" };
            i.shown = Shown { step, first: !known, ..Default::default() };
        }
        // It runs, but signing in didn't work before.
        let waits = open.is_some() && !i.arrived && ask(i);
        (!std::mem::replace(&mut i.busy, true), open.filter(|_| !waits))
    });
    if let Some(address) = open {
        return arrive(app, address, None);
    }
    // Most starts take less than a second. Only a slow one shows a window about it.
    if !known || shell::has_own(app) || !begins {
        shell::show_local(app);
    } else {
        let app = app.clone();
        thread::spawn(move || {
            thread::sleep(Duration::from_millis(1200));
            if app.state::<Local>().with(|i| i.busy && i.address.is_none() && i.shown.step == "starting") {
                shell::show_local(&app);
            }
        });
    }
    if begins {
        let app = app.clone();
        thread::spawn(move || stay(&app));
    }
}

/// The full name of this person's account on the computer, so that one click is enough. None if it can't be a name here.
/// Then the app asks.
fn person(app: &AppHandle) -> Option<String> {
    #[cfg(target_os = "macos")]
    let name = if quiet::QUIET { quiet::person(app) } else { objc2_foundation::NSFullUserName().to_string() };
    #[cfg(not(target_os = "macos"))]
    let name = quiet::person(app);
    possible(&name).ok().map(Into::into)
}

fn possible(name: &str) -> Result<&str, &'static str> {
    let name = name.trim();
    if name.is_empty() {
        return Err("Enter your name.");
    }
    if name.chars().count() > 80 {
        return Err("This name is too long.");
    }
    Ok(name)
}

/// The name that the person typed. The server may still be starting.
pub fn name(app: &AppHandle, name: &str) -> Result<(), &'static str> {
    let name = possible(name)?;
    app.state::<Local>().with(|i| {
        i.name = Some(name.into());
        i.shown = Shown { step: "starting", first: true, ..Default::default() };
        if i.address.is_some() && i.account == "none" {
            ask(i);
        }
    });
    shell::show_local(app);
    Ok(())
}

/// The person went back or chose a team. What is saved here stays.
pub fn leave(app: &AppHandle) {
    app.state::<Local>().with(|i| {
        (i.wanted, i.name, i.open) = (false, None, None);
        if i.busy {
            i.asked = true;
            say(i, serde_json::json!({"kind": "stop"}));
        }
    });
    shell::forget_sign_in(app);
    crate::show_here_entries(app);
}

/// Whether the server at this address still runs, as far as we know.
pub fn serves(app: &AppHandle, address: &Url) -> bool {
    app.state::<Local>().with(|i| i.address.as_ref() == Some(address))
}

/// Asks the server to stop, and says whether it has ended. If it needs longer to save, it goes on by itself.
pub fn quit(app: &AppHandle) -> bool {
    let Some(local) = app.try_state::<Local>() else { return true };
    let address = local.with(|i| {
        (i.quitting, i.asked, i.open) = (true, true, None);
        i.address.take()
    });
    if let Some(address) = address {
        shell::forget(app, &address);
    }
    local.with(|i| say(i, serde_json::json!({"kind": "stop"})));
    let end = Instant::now() + Duration::from_secs(3);
    while local.with(|i| i.input.is_some()) && Instant::now() < end {
        thread::sleep(Duration::from_millis(20));
    }
    local.with(|i| i.input.is_none())
}

/// Asks for a link that opens the account, or one that sets a new password. Only after a click in the app's own window.
pub fn help(app: &AppHandle, kind: &str) -> Result<(), &'static str> {
    app.state::<Local>().with(|i| {
        if !helps(i) {
            return Err("Your workspace isn't open yet. Wait a moment, then try again.");
        }
        if !std::mem::replace(&mut i.forgotten, Forgotten { busy: true, ..Default::default() }).busy {
            say(i, serde_json::json!({"kind": kind}));
        }
        Ok(())
    })?;
    shell::forgotten_changed(app);
    Ok(())
}

/// Asks the server which backups there are.
pub fn ask_backups(app: &AppHandle) {
    app.state::<Local>().with(|i| {
        i.backups = Backups { saving: i.backups.saving, ..Default::default() };
        if runs(i) {
            say(i, serde_json::json!({"kind": "backups"}));
        }
    });
}

pub fn save_backup(app: &AppHandle) -> Result<(), &'static str> {
    app.state::<Local>().with(|i| {
        if !runs(i) {
            return Err("Your workspace isn't open yet. Wait a moment, then try again.");
        }
        if !std::mem::replace(&mut i.backups.saving, true) {
            (i.backups.saved, i.backups.reason, i.backups.text) = Default::default();
            say(i, serde_json::json!({"kind": "saveBackup"}));
        }
        Ok(())
    })?;
    shell::backups_changed(app);
    Ok(())
}

/// Stops the server, and starts it again with this backup. It saves what is there now first.
pub fn open_backup(app: &AppHandle, name: &str) -> Result<(), &'static str> {
    let computer = app.state::<computer::Computer>().shown();
    if computer.preparing {
        return Err("This computer is preparing a project. Wait until the run has finished, then try again.");
    }
    if !computer.work.is_empty() {
        return Err("An agent is working on this computer. Wait until it has finished, then try again.");
    }
    app.state::<Local>().with(|i| {
        if !i.backups.list.iter().flatten().any(|one| one.opens && one.name == name) {
            return Err("This backup isn't there any more.");
        }
        if !runs(i) || i.backups.saving {
            return Err("Workngn is busy. Wait a moment, then try again.");
        }
        (i.open, i.asked) = (Some(name.into()), true);
        i.shown = Shown { step: "starting", opening: true, ..Default::default() };
        say(i, serde_json::json!({"kind": "stop"}));
        Ok(())
    })?;
    shell::show_local(app);
    Ok(())
}

/// The file that this person has just saved, or the newest one.
pub fn backup_file(app: &AppHandle) -> Option<PathBuf> {
    let shown = app.state::<Local>().backups();
    shown.saved.or_else(|| shown.list?.into_iter().next()).map(|one| one.path.into())
}

/// The server runs, but its page doesn't open.
pub fn silent(app: &AppHandle) {
    app.state::<Local>().with(|i| i.arrived = false); // a link that wasn't used ends soon
    fault(app, "noAnswer", String::new());
}

fn fault(app: &AppHandle, reason: &str, text: String) {
    app.state::<Local>().with(|i| i.shown = Shown { step: "fault", reason: reason.into(), text, ..Default::default() });
    shell::show_local(app);
}

/// Looks after the server until it has ended and nobody wants it any more.
fn stay(app: &AppHandle) {
    let local = app.state::<Local>();
    let mut rested = false;
    loop {
        let backup = local.with(|i| {
            (i.asked, i.elsewhere, i.arrived, i.address, i.unopened) = (!i.wanted, false, false, None, None);
            i.open.take()
        });
        let ran = Instant::now();
        let mut came = false;
        let folder = app.path().resource_dir().unwrap_or_default().join("postgres");
        let mut words: Vec<&OsStr> = vec!["local".as_ref(), "--app".as_ref()];
        if let Some(name) = &backup {
            words.extend(["--open-backup".as_ref(), name.as_ref()] as [&OsStr; 2]);
        }
        words.push(folder.as_os_str());
        let end = computer::run(
            channel::SERVER,
            &words,
            |input| {
                local.with(|i| {
                    i.input = input;
                    if i.asked || i.quitting {
                        say(i, serde_json::json!({"kind": "stop"})); // it was asked before the program ran
                    }
                });
            },
            |message| {
                if message.kind == "ready" {
                    came = true;
                    if std::mem::take(&mut rested) {
                        computer::start(app);
                    }
                }
                hear(app, message);
            },
        );
        // In one step, so that a click in this moment isn't lost.
        let (over, silent) = local.with(|i| {
            let silent = i.asked || i.elsewhere;
            let over = i.quitting || !i.wanted || i.elsewhere;
            if over {
                i.busy = false;
            }
            (over, silent)
        });
        if over {
            if rested {
                computer::start(app);
            }
            return;
        }
        if silent {
            continue; // it was stopped, and then wanted again
        }
        let (reason, text) = match end {
            End::Said { reason, text } => (reason, text),
            End::Unsupported | End::Crash => (String::new(), String::new()),
        };
        // At the very first start, no agent may be able to work here. That's often only our own runner.
        if reason == "agentsWork" && !rested && ran.elapsed() < Duration::from_secs(60) && computer::rest(app) {
            rested = true;
            continue;
        }
        if rested {
            computer::start(app);
        }
        local.with(|i| i.busy = false);
        let reason = if reason == "crashed" || came && matches!(reason.as_str(), "" | "error" | "stopped") { "ended" } else { &reason };
        return fault(app, reason, text);
    }
}

fn hear(app: &AppHandle, message: Message) {
    let local = app.state::<Local>();
    if matches!(message.kind.as_str(), "ready" | "signIn" | "passwordNeeded" | "signInFailed" | "nameAgain" | "stopping" | "closed") {
        local.with(|i| i.asking = false);
    }
    match message.kind.as_str() {
        "ready" | "running" => {
            let Some(address) = own_address(&message.address) else { return };
            let (waits, unopened) = local.with(|i| {
                (i.address, i.elsewhere, i.account) = (Some(address.clone()), message.kind == "running", message.account);
                let unopened = i.unopened.take().filter(|_| i.wanted);
                (!i.wanted || unopened.is_none() && !i.elsewhere && ask(i), unopened)
            });
            if let Some(text) = unopened {
                return fault(app, "notOpened", text);
            }
            if !waits {
                arrive(app, address, None);
            } else if local.with(|i| i.wanted) {
                shell::local_changed(app);
            }
            crate::show_here_entries(app);
        }
        "signIn" | "passwordNeeded" => {
            let Some(address) = local.with(|i| i.address.clone().filter(|_| i.wanted)) else { return };
            match page(&message.link, &address) {
                None if message.kind == "signIn" => fault(app, "signIn", String::new()),
                page => arrive(app, address, page),
            }
        }
        // The account got a password while the workspace was open.
        "account" => {
            local.with(|i| i.account = message.account);
            crate::show_here_entries(app);
        }
        // A link that nobody waits for isn't opened.
        "forgotten" => {
            let asked = local.with(|i| std::mem::take(&mut i.forgotten).busy);
            let Some(address) = local.with(|i| i.address.clone().filter(|_| asked && i.wanted)) else { return };
            match page(&message.link, &address) {
                None => {
                    local.with(|i| i.forgotten.problem = "Workngn couldn't open your account. Try again.".into());
                    shell::forgotten_changed(app);
                }
                page => arrive(app, address, page),
            }
        }
        "notForgotten" => {
            local.with(|i| i.forgotten = Forgotten { problem: cut(&message.text, 1000), nobody: message.reason == "noAccount", ..Default::default() });
            shell::forgotten_changed(app);
        }
        "backups" => {
            local.with(|i| (i.backups.kept, i.backups.list) = (message.kept, Some(message.backups)));
            shell::backups_changed(app);
        }
        "backupSaved" | "backupNotSaved" => {
            local.with(|i| {
                (i.backups.saving, i.backups.saved) = (false, message.backup);
                (i.backups.reason, i.backups.text) = (message.reason, cut(&message.text, 1000));
            });
            shell::backups_changed(app);
        }
        "backupNotOpened" => local.with(|i| i.unopened = Some(cut(&message.text, 1000))),
        "updating" | "opening" => {
            let opening = message.kind == "opening";
            if local.with(|i| {
                i.shown = Shown { step: "starting", updating: !opening, opening, ..Default::default() };
                i.wanted
            }) {
                shell::show_local(app);
            }
        }
        "signInFailed" => fault(app, "signIn", cut(&message.text, 1000)),
        // Another program could take the address now, and the open page would send it this person's sign-in. The output
        // can stay open long after "stopping", and a server that crashes only closes it.
        "stopping" | "closed" => {
            let address = local.with(|i| {
                (i.backups, i.forgotten) = Default::default();
                i.address.take_if(|_| !i.elsewhere)
            });
            shell::backups_changed(app);
            shell::forgotten_changed(app);
            crate::show_here_entries(app);
            if let Some(address) = address {
                shell::forget(app, &address);
            }
        }
        "nameAgain" => {
            local.with(|i| {
                i.name = None;
                i.shown = Shown { step: "name", first: true, problem: cut(&message.text, 300), ..Default::default() };
            });
            shell::local_changed(app);
        }
        _ => {}
    }
}

/// Remembers that Workngn is on this computer, and opens it.
fn arrive(app: &AppHandle, address: Url, page: Option<String>) {
    app.state::<Local>().with(|i| i.arrived = true);
    shell::belongs_here(app, &address, page);
    shell::open(app, address, None);
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_name_can_be_used_or_is_asked_for() {
        assert_eq!(possible(" Ana Ángel "), Ok("Ana Ángel"));
        assert_eq!(possible(&"é".repeat(80)), Ok(&*"é".repeat(80)));
        for other in ["", " \n", &"a".repeat(81)] {
            assert!(possible(other).is_err(), "{other}");
        }
    }

    #[test]
    fn opens_only_this_computer() {
        assert_eq!(own_address("http://127.0.0.1:8470").unwrap().as_str(), "http://127.0.0.1:8470/");
        for other in ["", "https://127.0.0.1:8470", "http://127.0.0.1", "https://chat.example.com", "http://chat.example.com:8470", "http://127.0.0.1@evil.example:8470"] {
            assert!(own_address(other).is_none(), "{other}");
        }
        let server = own_address("http://127.0.0.1:8470").unwrap();
        assert_eq!(page("http://127.0.0.1:8470/open#ONCE", &server).as_deref(), Some("/open#ONCE"));
        for other in ["", "/open#ONCE", "http://127.0.0.1:8471/open#ONCE", "https://evil.example/", "javascript:alert(1)"] {
            assert!(page(other, &server).is_none(), "{other}");
        }
    }
}
