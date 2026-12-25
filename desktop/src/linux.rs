//! What only Linux needs. Its desktops talk to apps over the message bus of the person's session. A second start
//! of the app doesn't open a second one: it asks the first to show itself, and ends.
use crate::shell;
use gtk::{
    gio::{self, BusType, Cancellable, DBusCallFlags, DBusConnection, DBusNodeInfo},
    glib::{Variant, variant::ToVariant},
    prelude::*,
};
use std::{
    env,
    sync::{OnceLock, atomic::{AtomicBool, Ordering}},
};
use tauri::{AppHandle, Manager, Url};

const PATH: &str = "/ai/workngn/desktop";
const OPEN: &str = "ai.workngn.Desktop";
const XML: &str = r#"<node><interface name="ai.workngn.Desktop"><method name="Open"><arg type="s" direction="in"/><arg type="s" direction="in"/></method></interface></node>"#;

static APP: OnceLock<AppHandle> = OnceLock::new();
static FOUND: AtomicBool = AtomicBool::new(false);

/// The session's bus. The app holds its connection until it ends. Otherwise its name there would be free again.
pub fn bus() -> Option<DBusConnection> {
    static BUS: OnceLock<Option<DBusConnection>> = OnceLock::new();
    BUS.get_or_init(|| {
        let bus = gio::bus_get_sync(BusType::Session, Cancellable::NONE).ok()?;
        bus.set_exit_on_close(false); // the app ends in order, or goes on without
        Some(bus)
    })
    .clone()
}

/// Asks another program and waits for its answer, at most this many milliseconds.
pub fn call(to: &str, path: &str, what: &str, method: &str, words: &Variant, flags: DBusCallFlags, wait: i32) -> Option<Variant> {
    bus()?.call_sync(Some(to), path, what, method, Some(words), None, flags, wait, Cancellable::NONE).ok()
}

/// Whether this is the only running Workngn of this person. If not, the other one shows itself, with this link.
pub fn first(name: &str, link: Option<&Url>) -> bool {
    let Some(bus) = bus() else { return true };
    let Some(open) = DBusNodeInfo::for_xml(XML).ok().and_then(|all| all.lookup_interface(OPEN)) else { return true };
    let heard = bus.register_object(PATH, &open).method_call(|_, _, _, _, _, words, answer| {
        // Every program of this person can send this, like a link on a website. So it's checked in the same way.
        if let Some((link, token)) = words.get::<(String, String)>() {
            opened(&link, &token);
        }
        answer.return_value(None);
    });
    if heard.build().is_err() {
        return true;
    }
    const ONLY_IF_FREE: u32 = 4;
    let wish = (name, ONLY_IF_FREE).to_variant();
    let system = "org.freedesktop.DBus";
    match call(system, "/org/freedesktop/DBus", system, "RequestName", &wish, DBusCallFlags::NONE, 5000).and_then(|end| end.get::<(u32,)>()) {
        Some((3,)) => {
            // With this, the desktop lets the other one come to the front.
            let token = env::var("XDG_ACTIVATION_TOKEN").or_else(|_| env::var("DESKTOP_STARTUP_ID")).unwrap_or_default();
            let words = (link.map_or("", Url::as_str), token.as_str()).to_variant();
            if call(name, PATH, OPEN, "Open", &words, DBusCallFlags::NONE, 5000).is_none() {
                eprintln!("Workngn is already open, but it doesn't answer.");
            }
            false
        }
        end => {
            FOUND.store(end.is_some(), Ordering::Relaxed);
            true
        }
    }
}

/// Whether opening the app again brings back this one, also when all its windows are closed.
pub fn comes_back() -> bool {
    FOUND.load(Ordering::Relaxed)
}

pub fn listen(app: &AppHandle) {
    let _ = APP.set(app.clone());
}

fn opened(link: &str, token: &str) {
    let link = Url::parse(link).ok();
    let Some(app) = APP.get() else {
        return link.iter().for_each(shell::early); // still starting, so its window comes anyway
    };
    may_come_to_front(app, token);
    match link {
        Some(link) => shell::follow(app, &link),
        None => shell::come_back(app),
    }
}

/// The desktop gives out such a token for each click. Without it, it can keep a window behind the others.
pub fn may_come_to_front(app: &AppHandle, token: &str) {
    if token.is_empty() {
        return;
    }
    for window in app.webview_windows().values() {
        if let Ok(window) = window.gtk_window() {
            window.set_startup_id(token);
        }
    }
}
