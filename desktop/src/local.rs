//! Workngn on this computer: the app starts a server of its own, for one person, and stops it when it quits. The
//! server is a program beside this one, and talks like the runner: short messages, one per line.
use crate::{
    address, channel,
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
    /// What is wrong with the name.
    pub problem: String,
    /// Why it doesn't run, and what the server says about that.
    pub reason: String,
    pub text: String,
    /// The app's name if it's Beta or Canary, whose data is apart.
    pub apart: &'static str,
}

#[derive(Default)]
struct Inside {
    shown: Shown,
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

    pub fn shown(&self) -> Shown {
        self.with(|i| Shown { apart: if channel::NAME == "Workngn" { "" } else { channel::NAME }, ..i.shown.clone() })
    }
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
    let known = app.state::<shell::Shell>().settings(|s| s.told.iter().any(|told| told == "here"));
    let local = app.state::<Local>();
    let (begins, open) = local.with(|i| {
        i.wanted = true;
        let open = i.address.clone().filter(|_| !i.asked);
        if (!i.arrived || open.is_none()) && !(i.busy && i.shown.updating) {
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

/// The name that the person typed. The server may still be starting.
pub fn name(app: &AppHandle, name: &str) -> Result<(), &'static str> {
    let name = name.trim();
    if name.is_empty() {
        return Err("Enter your name.");
    }
    if name.chars().count() > 80 {
        return Err("This name is too long.");
    }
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
        (i.wanted, i.name) = (false, None);
        if i.busy {
            i.asked = true;
            say(i, serde_json::json!({"kind": "stop"}));
        }
    });
    shell::forget_sign_in(app);
}

/// Whether the server at this address still runs, as far as we know.
pub fn serves(app: &AppHandle, address: &Url) -> bool {
    app.state::<Local>().with(|i| i.address.as_ref() == Some(address))
}

/// Asks the server to stop, and says whether it has ended. If it needs longer to save, it goes on by itself.
pub fn quit(app: &AppHandle) -> bool {
    let Some(local) = app.try_state::<Local>() else { return true };
    let address = local.with(|i| {
        (i.quitting, i.asked) = (true, true);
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
        local.with(|i| (i.asked, i.elsewhere, i.arrived, i.address) = (!i.wanted, false, false, None));
        let ran = Instant::now();
        let mut came = false;
        let folder = app.path().resource_dir().unwrap_or_default().join("postgres");
        let end = computer::run(
            channel::SERVER,
            &["local".as_ref(), "--app".as_ref(), folder.as_os_str()],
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
            let waits = local.with(|i| {
                (i.address, i.elsewhere, i.account) = (Some(address.clone()), message.kind == "running", message.account);
                !i.wanted || !i.elsewhere && ask(i)
            });
            if !waits {
                arrive(app, address, None);
            } else if local.with(|i| i.wanted) {
                shell::local_changed(app);
            }
        }
        "signIn" | "passwordNeeded" => {
            let Some(address) = local.with(|i| i.address.clone().filter(|_| i.wanted)) else { return };
            match page(&message.link, &address) {
                None if message.kind == "signIn" => fault(app, "signIn", String::new()),
                page => arrive(app, address, page),
            }
        }
        "updating" => {
            if local.with(|i| {
                i.shown = Shown { step: "starting", updating: true, ..Default::default() };
                i.wanted
            }) {
                shell::show_local(app);
            }
        }
        "signInFailed" => fault(app, "signIn", cut(&message.text, 1000)),
        // Another program could take the address now, and the open page would send it this person's sign-in. The output
        // can stay open long after "stopping", and a server that crashes only closes it.
        "stopping" | "closed" => {
            let address = local.with(|i| i.address.take_if(|_| !i.elsewhere));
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
