//! The windows: the workspace, which shows the server's page, and the app's own one.
//!
//! The page from the server is not trusted. It gets a window with four requests, and only for its
//! own address. The app's own window has other requests, and no server's page is ever shown in it.
use crate::{
    channel,
    address::{self, Link, Links, Way},
    bar,
    coding::{self, Coding},
    computer::{self, Code, Computer, Limits, Rules, Shown},
    folders::{self, Folders},
    key::{self, Key},
    local::{self, Local},
    notices::{self, Limit, Notice},
    placement::{Movement, Placement, Screen, UNIT, Unit},
    quiet,
    saving,
    service::{self, Service},
    settings::{self, Settings},
    setup::{self, Setup},
    shortcut, updates,
};
use serde::Serialize;
#[cfg(not(target_os = "windows"))]
use std::process::Command;
use std::{
    path::PathBuf,
    sync::{Arc, Mutex, atomic::{AtomicBool, Ordering}, mpsc},
    thread,
    time::{Duration, Instant},
};
use tauri::{
    AppHandle, LogicalSize, Manager, State, Theme, Url, WebviewUrl, WebviewWindow, WebviewWindowBuilder,
    ipc::CapabilityBuilder,
    utils::config::{BackgroundThrottlingPolicy, Color},
    webview::{NewWindowResponse, PageLoadEvent, PermissionKind, PermissionResponse},
};

const OWN: &str = "own";
const CHECK: &str = "check";
/// How long a server may take to answer.
const PATIENCE: Duration = Duration::from_secs(10);
/// The first line is what Tauri itself sets. The others keep the page awake while its window is closed, because
/// messages must arrive then. Every window needs the same words.
#[cfg(target_os = "windows")]
const ENGINE: &str = "--disable-features=msWebOOUI,msPdfOOUI,msSmartScreenProtection,CalculateNativeWinOcclusion \
    --disable-background-timer-throttling --disable-backgrounding-occluded-windows --disable-renderer-backgrounding";

/// What the app's own window shows.
#[derive(Serialize, Clone, Default)]
pub struct View {
    page: &'static str, // "places", "servers", "choose", "local", "looking", "unreachable", "shortcut", "computer", "folders", "setup", "key", "service", "coding", "updates", "backups", "forgotten" or "quit"
    address: String,
    problem: Option<String>,
    shortcut: Option<String>,
    computer: Option<Shown>,
    folders: Option<folders::Shown>,
    setup: Option<setup::Shown>,
    key: Option<key::Shown>,
    updates: Option<updates::Shown>,
    service: Option<service::Shown>,
    coding: Option<coding::Shown>,
    local: Option<local::Shown>,
    backups: Option<local::Backups>,
    forgotten: Option<local::Forgotten>,
    /// Whether Workngn can also be used on this computer: "yes" or "later".
    here: Option<&'static str>,
    /// Whether a workspace on this computer was open before.
    opens: bool,
    /// The servers that this person has opened, for the page where they switch. The page of a workspace never gets them.
    servers: Vec<Known>,
    /// Whether the one on this computer is the one that the app opens at the next start.
    uses_here: bool,
    /// Whether there is something to go back to from the field for an address.
    back: bool,
    /// The app's name if it's Beta or Canary, whose data is apart.
    apart: &'static str,
}

/// A server in the list.
#[derive(Serialize, Clone)]
struct Known {
    address: String,
    /// Whether it's the one that the app opens at the next start.
    current: bool,
}

pub struct Shell {
    file: PathBuf,
    inside: Mutex<Inside>,
}

#[derive(Default)]
struct Inside {
    settings: Settings,
    movement: Movement,
    view: View,
    /// The open workspace. Every server gets a window with a new name, so no permission outlives its server.
    workspace: Option<(String, Url)>,
    count: u32,
    busy: bool,
    /// The page that a link asked for, until the workspace shows it.
    wanted: Option<String>,
    /// The page that signs the person in, and the server that it belongs to. No other server may ever get it.
    once: Option<(Url, String)>,
    /// The window that is signing the person in, until its page has loaded, and the page that comes after that.
    after: Option<(String, Option<String>)>,
    /// Whether the workspace's page has loaded.
    #[cfg(target_os = "linux")]
    loaded: bool,
}

/// A link that started the app arrives before anything else is ready.
static EARLY: Mutex<Option<Url>> = Mutex::new(None);

impl Shell {
    pub fn new(file: PathBuf) -> Self {
        let settings = Settings::read(&file);
        Self { file, inside: Mutex::new(Inside { settings, ..Default::default() }) }
    }

    fn with<T>(&self, change: impl FnOnce(&mut Inside) -> T) -> T {
        change(&mut self.inside.lock().unwrap_or_else(|broken| broken.into_inner()))
    }

    pub fn settings<T>(&self, change: impl FnOnce(&mut Settings) -> T) -> T {
        self.with(|i| change(&mut i.settings))
    }

    pub fn save(&self) {
        self.with(|i| self.write(&i.settings));
    }

    // All writers share the temporary file. Hold the same lock through the rename.
    fn write(&self, settings: &Settings) {
        if let Err(e) = settings.write(&self.file) {
            eprintln!("settings not saved: {e}");
        }
    }

    pub fn save_window(&self, quitting: bool) {
        self.with(|i| {
            if let Some(place) = i.movement.take(Instant::now(), quitting)
                && i.settings.window.replace(place) != Some(place)
            {
                self.write(&i.settings);
            }
        });
    }

    /// Whether the person uses the server on this computer.
    pub fn is_here(&self) -> bool {
        local::HERE == Some("yes") && self.settings(|s| s.here)
    }

    /// Whether a workspace on this computer was open before.
    pub fn was_here(&self) -> bool {
        self.settings(|s| s.told.iter().any(|told| told == "here"))
    }

    fn server(&self) -> Option<Url> {
        // Without a server of its own, this app didn't start the one that it remembers. Whoever answers there now is unknown.
        if self.settings(|s| s.here) && !self.is_here() {
            return None;
        }
        // The file could have been changed, so its address is checked like a typed one.
        self.with(|i| i.settings.server.as_deref().and_then(|text| address::read(text).ok()))
    }
}

pub fn start(app: &AppHandle) {
    if let Some(link) = EARLY.lock().ok().and_then(|mut early| early.take()) {
        return follow(app, &link);
    }
    let shell = app.state::<Shell>();
    if shell.is_here() {
        return local::start(app);
    }
    match shell.server() {
        Some(server) => open(app, server, None),
        None => change_server(app),
    }
}

/// Brings the window back that the person used last.
pub fn come_back(app: &AppHandle) {
    let window = app.get_webview_window(OWN).or_else(|| workspace(app));
    if let Some(window) = window {
        let _ = quiet::front(&window);
        #[cfg(target_os = "linux")]
        notices::explain_missed(app, &window);
    } else if !app.state::<Shell>().with(|i| i.busy) {
        start(app);
    }
}

/// Keeps a link until the app is ready.
pub fn early(link: &Url) {
    if let Ok(mut early) = EARLY.lock() {
        *early = Some(link.clone());
    }
}

/// Moves inside the page. One that signs the person in is at /open until it has read its code, also for a moment after it
/// has loaded. Moved before that, it would never find the code.
/// On a Mac, this can also run before the page's own scripts. The address moves at once, so a page finds it when it
/// starts. It hears about the move only once its scripts have run, because before that nobody listens.
fn move_to(path: &str) -> String {
    let path = serde_json::Value::from(path);
    format!(
        "(function go() {{
            if (location.pathname === '/open') return setTimeout(go, 20);
            history.pushState(null, '', {path});
            const at = location.href, tell = () => at === location.href && dispatchEvent(new PopStateEvent('popstate'));
            if (performance.getEntriesByType('navigation')[0]?.domContentLoadedEventStart === 0) addEventListener('DOMContentLoaded', tell);
            else tell();
        }})()"
    )
}

/// Opens a workngn:// link. It can come from any website, so it only ever shows a page of the person's own server.
pub fn follow(app: &AppHandle, link: &Url) {
    let Some(shell) = app.try_state::<Shell>() else { return early(link) };
    let Some(server) = shell.server() else { return come_back(app) };
    match address::link(link.as_str(), &server) {
        Link::Page(path) => {
            let (busy, unreachable) = shell.with(|i| (i.busy, matches!(i.view.page, "unreachable" | "local") || i.view.page == "places" && !i.view.address.is_empty()));
            let own = app.get_webview_window(OWN);
            // A page that still signs the person in must not go elsewhere before it has read its link.
            if shell.with(|i| i.after.as_mut().map(|(_, to)| *to = Some(path.clone())).is_some()) {
                return;
            }
            match workspace(app) {
                // On Linux, a script for a page that still loads can come after the page has looked at its address.
                // Nobody has written anything there yet, so the other page can simply load instead.
                #[cfg(target_os = "linux")]
                Some(window) if !busy && own.is_none() && !shell.with(|i| i.loaded) => {
                    if let Ok(page) = server.join(&path) {
                        let _ = window.navigate(page);
                    }
                    let _ = quiet::front(&window);
                }
                Some(window) if !busy && !(own.is_some() && unreachable) => {
                    // Moves inside the page. Loading it again would lose what the person is writing.
                    let _ = window.eval(move_to(&path));
                    if let Some(own) = own {
                        let _ = own.destroy();
                    }
                    let _ = quiet::front(&window);
                }
                _ => {
                    shell.with(|i| i.wanted = Some(path));
                    if shell.is_here() { local::start(app) } else { open(app, server, None) }
                }
            }
        }
        Link::Elsewhere(host) => {
            let problem = format!("This link leads to another server, {host}. The app opens only links to yours.");
            show_own(app, View { page: "choose", address: readable(&server), problem: Some(problem), ..Default::default() });
        }
        Link::Nowhere => come_back(app),
    }
}

/// The list of servers, or the first page for somebody who hasn't opened any.
pub fn change_server(app: &AppHandle) {
    let shell = app.state::<Shell>();
    let server = shell.server();
    let current = server.as_ref().filter(|_| !shell.is_here()).map(|server| Known { address: readable(server), current: true });
    // The file could hold anything, so each address is checked like one that somebody types.
    let others = shell.settings(|s| s.servers.clone()).into_iter().filter_map(|other| address::read(&other).ok()).map(|other| Known { address: readable(&other), current: false });
    let servers: Vec<_> = current.into_iter().chain(others).collect();
    let page = if server.is_some() || !servers.is_empty() {
        "servers"
    } else if local::HERE.is_some() {
        "places"
    } else {
        "choose"
    };
    show_own(app, View { page, servers, uses_here: shell.is_here(), ..Default::default() });
}

/// From the page of a workspace, for the menu behind the person's name. The page gets no answer, and never learns of
/// another server. It can't bring the app to the front either, only somebody who is using it.
#[tauri::command]
pub fn switch_server(window: WebviewWindow, shell: State<Shell>) -> Result<(), &'static str> {
    page_of(&window, &shell)?;
    let app = window.app_handle();
    if !(quiet::QUIET || window.is_focused().unwrap_or(false)) || has_own(app) {
        return Err("not possible now");
    }
    change_server(app);
    Ok(())
}

/// The server on this computer has something new to show.
pub fn show_local(app: &AppHandle) {
    show_own(app, View { page: "local", local: Some(app.state::<Local>().shown()), ..Default::default() });
}

/// The same, but only if the person is still looking at it.
pub fn local_changed(app: &AppHandle) {
    if !has_own(app) || app.state::<Shell>().with(|i| i.view.page == "local") {
        show_local(app);
    }
}

pub fn has_own(app: &AppHandle) -> bool {
    app.get_webview_window(OWN).is_some()
}

/// Closes the window of a server that has ended, at once. Its page would go on asking whoever answers there next.
pub fn forget(app: &AppHandle, server: &Url) {
    let name = app.state::<Shell>().with(|i| {
        i.once.take_if(|(whose, _)| whose == server);
        let gone = i.workspace.take_if(|(_, open)| open == server);
        i.after.take_if(|(window, _)| gone.as_ref().is_some_and(|(name, _)| name == window));
        gone
    });
    if let Some(window) = name.and_then(|(name, _)| app.get_webview_window(&name)) {
        let _ = window.destroy();
    }
}

/// Nobody waits for the server on this computer any more, so what would have signed them in there goes away.
pub fn forget_sign_in(app: &AppHandle) {
    app.state::<Shell>().with(|i| (i.once, i.after) = (None, None));
}

/// From now on, the app opens the server on this computer. The page can be one that works only once.
pub fn belongs_here(app: &AppHandle, server: &Url, page: Option<String>) {
    let shell = app.state::<Shell>();
    let known = shell.server().as_ref() == Some(server);
    shell.with(|i| {
        i.settings.switch(server.as_str(), true);
        if !i.settings.told.iter().any(|told| told == "here") {
            i.settings.told.push("here".into());
        }
        if !known {
            i.wanted = None;
        }
        // Without a new one, the one that waits still counts.
        if let Some(page) = page {
            i.once = Some((server.clone(), page));
        }
    });
    shell.save();
    crate::show_here_entries(app);
    if !known {
        computer::cancel(app);
        notices::clear();
    }
}

/// Shows how this computer is connected, or asks whether it should be.
pub fn show_computer(app: &AppHandle) {
    let computer = Some(app.state::<Computer>().shown());
    show_own(app, View { page: "computer", computer, ..Default::default() });
}

/// Shows it because something went wrong, but never in the place of a form or a question. Whatever the person typed there
/// would be lost. The icon and the page about this computer say it, too.
pub fn warn_computer(app: &AppHandle) {
    if !computer::other_asks(app) {
        show_computer(app);
    }
}

/// Quitting would stop an agent, so the person decides. Asking twice shows the same question again.
pub fn ask_to_quit(app: &AppHandle) {
    let computer = Some(app.state::<Computer>().shown());
    eprintln!("the question before quitting comes in {} window", if app.get_webview_window(OWN).is_some() { "the open" } else { "a new" });
    show_own(app, View { page: "quit", computer, ..Default::default() });
}

/// Something changed. An open window shows it, without coming to the front.
pub fn computer_changed(app: &AppHandle) {
    let shown = app.state::<Computer>().shown();
    updates::changed(app); // it waits while an agent works. This also draws the icon in the menu bar
    let view = app.state::<Shell>().with(|i| {
        i.view.computer = Some(shown);
        matches!(i.view.page, "computer" | "quit").then(|| i.view.clone())
    });
    if let (Some(view), Some(own)) = (view, app.get_webview_window(OWN)) && let Ok(view) = serde_json::to_string(&view) {
        let _ = own.eval(format!("show({view})"));
    }
}

/// Shows the folders in which agents may work. Only the person can open this.
fn show_folders(app: &AppHandle) {
    folders::load(app);
    show_own(app, View { page: "folders", folders: Some(app.state::<Folders>().shown()), ..Default::default() });
}

/// Something changed in the list of folders. Says whether anybody can see it.
pub fn folders_changed(app: &AppHandle) -> bool {
    let view = app.state::<Shell>().with(|i| {
        i.view.folders = Some(app.state::<Folders>().shown());
        (i.view.page == "folders").then(|| i.view.clone())
    });
    let (Some(view), Some(own)) = (view, app.get_webview_window(OWN)) else { return false };
    serde_json::to_string(&view).is_ok_and(|view| own.eval(format!("show({view})")).is_ok())
}

/// The check of this computer has something new to show.
pub fn setup_changed(app: &AppHandle) {
    let view = app.state::<Shell>().with(|i| {
        i.view.setup = Some(app.state::<Setup>().shown());
        (i.view.page == "setup").then(|| i.view.clone())
    });
    if let (Some(view), Some(own)) = (view, app.get_webview_window(OWN)) && let Ok(view) = serde_json::to_string(&view) {
        let _ = own.eval(format!("show({view})"));
    }
}

/// The window for the API key has something new to show. Says whether anybody can see it.
pub fn key_changed(app: &AppHandle) -> bool {
    let view = app.state::<Shell>().with(|i| {
        i.view.key = Some(app.state::<Key>().shown());
        (i.view.page == "key").then(|| i.view.clone())
    });
    let (Some(view), Some(own)) = (view, app.get_webview_window(OWN)) else { return false };
    serde_json::to_string(&view).is_ok_and(|view| own.eval(format!("show({view})")).is_ok())
}

/// Whether the window still shows the key.
pub fn key_seen(app: &AppHandle) -> bool {
    app.state::<Shell>().with(|i| i.view.page == "key") && app.get_webview_window(OWN).is_some()
}

/// `back` leads to the AI service again, where the key was missing. Whoever goes away meanwhile isn't called back.
pub fn key_done(app: &AppHandle, note: String, back: bool) {
    let service = app.state::<Service>();
    let mut free = false;
    // The runner of the form before can still be ending.
    for _ in 0..100 {
        free = back && key_seen(app) && service.reserve();
        if free || !back || !key_seen(app) {
            break;
        }
        thread::sleep(Duration::from_millis(50));
    }
    if !free {
        return done(app, "key", note);
    }
    service.comes_back(note);
    show_own(app, View { page: "service", service: Some(service.shown()), ..Default::default() });
    service::choose(app);
}

/// The window for the AI service has something new to show. Says whether anybody can see it.
pub fn service_changed(app: &AppHandle) -> bool {
    let view = app.state::<Shell>().with(|i| {
        i.view.service = Some(app.state::<Service>().shown());
        (i.view.page == "service").then(|| i.view.clone())
    });
    let (Some(view), Some(own)) = (view, app.get_webview_window(OWN)) else { return false };
    serde_json::to_string(&view).is_ok_and(|view| own.eval(format!("show({view})")).is_ok())
}

pub fn service_done(app: &AppHandle, note: String) {
    done(app, "service", note);
}

/// The list of coding tools, or a question about one, has something new to show. Says whether anybody can see it.
pub fn coding_changed(app: &AppHandle) -> bool {
    let view = app.state::<Shell>().with(|i| {
        i.view.coding = Some(app.state::<Coding>().shown());
        (i.view.page == "coding").then(|| i.view.clone())
    });
    let (Some(view), Some(own)) = (view, app.get_webview_window(OWN)) else { return false };
    serde_json::to_string(&view).is_ok_and(|view| own.eval(format!("show({view})")).is_ok())
}

pub fn coding_seen(app: &AppHandle) -> bool {
    app.state::<Shell>().with(|i| i.view.page == "coding") && app.get_webview_window(OWN).is_some()
}

/// Goes back to the programs and looks again. If the person has closed the window or gone somewhere else, they read the
/// note when they come to the programs the next time.
fn done(app: &AppHandle, page: &str, note: String) {
    let now = app.state::<Shell>().with(|i| i.view.page);
    if app.get_webview_window(OWN).is_none() || (now != page && now != "setup") {
        return app.state::<Setup>().keep(note);
    }
    if now == page {
        show_own(app, View { page: "setup", ..Default::default() });
    }
    setup::changed(app, note);
}

/// Which version runs, whether there is a newer one, and the switch for looking.
pub fn show_updates(app: &AppHandle) {
    show_own(app, View { page: "updates", updates: Some(updates::shown(app)), ..Default::default() });
}

pub fn updates_changed(app: &AppHandle, shown: updates::Shown) {
    let view = app.state::<Shell>().with(|i| {
        i.view.updates = Some(shown);
        (i.view.page == "updates").then(|| i.view.clone())
    });
    if let (Some(view), Some(own)) = (view, app.get_webview_window(OWN)) && let Ok(view) = serde_json::to_string(&view) {
        let _ = own.eval(format!("show({view})"));
    }
}

/// The backups of Workngn on this computer. A team's server has its own way.
pub fn show_backups(app: &AppHandle) {
    if !app.state::<Shell>().is_here() {
        return;
    }
    local::ask_backups(app);
    show_own(app, View { page: "backups", backups: Some(app.state::<Local>().backups()), ..Default::default() });
}

pub fn backups_changed(app: &AppHandle) {
    let shown = app.state::<Local>().backups();
    let view = app.state::<Shell>().with(|i| {
        i.view.backups = Some(shown);
        (i.view.page == "backups").then(|| i.view.clone())
    });
    if let (Some(view), Some(own)) = (view, app.get_webview_window(OWN)) && let Ok(view) = serde_json::to_string(&view) {
        let _ = own.eval(format!("show({view})"));
    }
}

/// Helps somebody who forgot the password of their Workngn on this computer.
pub fn show_forgotten(app: &AppHandle) {
    if !app.state::<Local>().helps() {
        return;
    }
    show_own(app, View { page: "forgotten", forgotten: Some(app.state::<Local>().forgotten()), ..Default::default() });
}

pub fn forgotten_changed(app: &AppHandle) {
    let shown = app.state::<Local>().forgotten();
    let view = app.state::<Shell>().with(|i| {
        (i.view.page == "forgotten").then(|| {
            i.view.forgotten = Some(shown);
            i.view.clone()
        })
    });
    if let (Some(view), Some(own)) = (view, app.get_webview_window(OWN)) && let Ok(view) = serde_json::to_string(&view) {
        let _ = own.eval(format!("show({view})"));
    }
}

/// Shows a file in the system's own program for files.
fn show_file(file: &std::path::Path) {
    if quiet::QUIET {
        return; // a test must not open anything
    }
    #[cfg(target_os = "macos")]
    let open = Command::new("/usr/bin/open").arg("-R").arg(file).spawn();
    #[cfg(target_os = "linux")]
    let open = Command::new("xdg-open").arg(file.parent().unwrap_or(file)).spawn();
    #[cfg(target_os = "windows")]
    crate::windows::open(file.parent().unwrap_or(file).to_string_lossy().into_owned());
    #[cfg(not(target_os = "windows"))]
    match open {
        Ok(mut open) => drop(thread::spawn(move || open.wait())),
        Err(e) => eprintln!("the folder didn't open ({e})"),
    }
}

pub fn own_closed(app: &AppHandle) {
    match app.state::<Shell>().with(|i| i.view.page) {
        "computer" => computer::closed(app),
        "folders" => folders::closed(app),
        "key" => key::closed(app),
        "service" => service::closed(app),
        "coding" => coding::closed(app),
        _ => {}
    }
}

/// Starts listening for the keys that the person chose earlier.
pub fn listen(app: &AppHandle) {
    let keys = app.state::<Shell>().with(|i| i.settings.shortcut.clone());
    if let Err(problem) = shortcut::listen(app, keys.as_deref()) {
        eprintln!("the shortcut doesn't work: {problem}");
    }
}

pub fn choose_shortcut(app: &AppHandle) {
    let shortcut = app.state::<Shell>().with(|i| i.settings.shortcut.clone());
    show_own(app, View { page: "shortcut", shortcut, ..Default::default() });
}

/// Looks whether the server is there, then loads the page again.
pub fn reload(app: &AppHandle) {
    if app.get_webview_window(OWN).is_none() && let Some(server) = app.state::<Shell>().server() {
        open(app, server, None);
    }
}

pub fn zoom(app: &AppHandle, step: Option<isize>) {
    let shell = app.state::<Shell>();
    let size = shell.with(|i| {
        let size = step.map_or(1.0, |step| settings::next_zoom(i.settings.zoom.unwrap_or(1.0), step));
        i.settings.zoom = Some(size);
        size
    });
    if let Some(window) = workspace(app) {
        let _ = window.set_zoom(size);
    }
    shell.save();
}

/// Whether the person hasn't been told this yet. It counts as told from now on, also after a restart.
#[cfg(not(target_os = "macos"))]
pub fn tell_once(app: &AppHandle, what: &str) -> bool {
    let shell = app.state::<Shell>();
    let new = shell.with(|i| {
        let new = !i.settings.told.iter().any(|told| told == what);
        if new {
            i.settings.told.push(what.into());
        }
        new
    });
    if new {
        shell.save();
    }
    new
}

#[cfg(target_os = "linux")]
pub fn was_told(app: &AppHandle, what: &str) -> bool {
    app.state::<Shell>().with(|i| i.settings.told.iter().any(|told| told == what))
}

/// Closes the window that the person is using, like its own button does.
#[cfg(not(target_os = "macos"))]
pub fn close(app: &AppHandle) {
    if let Some(window) = app.webview_windows().values().find(|window| window.is_focused().unwrap_or(false)) {
        let _ = window.close();
    }
}

#[cfg(not(target_os = "macos"))]
pub fn has_workspace(app: &AppHandle) -> bool {
    workspace(app).is_some()
}

fn workspace(app: &AppHandle) -> Option<WebviewWindow> {
    let name = app.state::<Shell>().with(|i| i.workspace.as_ref().map(|(name, _)| name.clone()))?;
    app.get_webview_window(&name)
}

fn readable(server: &Url) -> String {
    server.as_str().trim_end_matches('/').to_owned()
}

/// Checks the server in the background, then shows its page, or says what is wrong. "invitation" is the page of
/// an invite link, which opens instead of the first one.
pub fn open(app: &AppHandle, server: Url, invitation: Option<String>) {
    if app.state::<Shell>().with(|i| std::mem::replace(&mut i.busy, true)) {
        return;
    }
    // The server on this computer has no address that a person would know.
    let here = app.state::<Shell>().is_here() && app.state::<Shell>().server().as_ref() == Some(&server);
    let looking = if here {
        View { page: "local", local: Some(local::Shown { step: "starting", ..Default::default() }), ..Default::default() }
    } else {
        View { page: "looking", address: readable(&server), ..Default::default() }
    };
    if app.get_webview_window(OWN).is_some() {
        show_own(app, looking.clone());
    }
    let app = app.clone();
    thread::spawn(move || {
        let (done, wait) = mpsc::channel::<()>();
        let patient = {
            let app = app.clone();
            // Most servers answer at once. Only a slow one makes the app say what it is doing.
            thread::spawn(move || {
                if wait.recv_timeout(Duration::from_secs(2)) == Err(mpsc::RecvTimeoutError::Timeout) {
                    // Waits for the window. Otherwise, it could come after the answer, and nobody would close it.
                    if let Some(height) = tell_own(&app, looking) {
                        open_own(&app, height);
                    }
                }
            })
        };
        let found = check(&app, &server);
        let _ = done.send(());
        let _ = patient.join();
        let shell = app.state::<Shell>();
        let known = shell.server().as_ref() == Some(&server);
        // While the window is being made, a second one would take its place.
        let ready = || {
            shell.with(|i| {
                i.busy = false;
                i.wanted.is_some()
            })
        };
        match found {
            Ok(()) => {
                if !known {
                    shell.with(|i| {
                        i.settings.switch(server.as_str(), false);
                        i.wanted = None; // it was a page of the server before
                    });
                    shell.save();
                    crate::show_here_entries(&app);
                    computer::cancel(&app);
                    notices::clear();
                }
                // Also if they came back to the server they already had: the one on this computer may still be starting.
                if !here {
                    local::leave(&app);
                }
                if invitation.is_some() {
                    shell.with(|i| i.wanted = invitation);
                }
                if here && !local::serves(&app, &server) {
                    ready();
                    return;
                }
                match show_workspace(&app, &server) {
                    // It can end at any moment. While the window was being made, nobody else could find and close it.
                    Ok(name) if here && !(local::serves(&app, &server) && shell.with(|i| i.workspace.as_ref().is_some_and(|(open, _)| *open == name))) => {
                        forget(&app, &server);
                        if let Some(window) = app.get_webview_window(&name) {
                            let _ = window.destroy();
                        }
                        ready();
                        return;
                    }
                    Ok(_) => {}
                    Err(e) => eprintln!("the workspace's window didn't open: {e}"),
                }
                // A question about this computer stays until somebody answers it.
                if let Some(own) = app.get_webview_window(OWN) && shell.with(|i| !matches!(i.view.page, "computer" | "folders" | "setup" | "key" | "service" | "coding" | "updates" | "backups" | "forgotten" | "quit")) {
                    let _ = own.destroy();
                }
                // A link came meanwhile.
                if ready() {
                    open(&app, server, None);
                }
            }
            Err(_) if here => {
                ready();
                local::silent(&app);
            }
            Err(problem) => {
                ready();
                if known && let Some(window) = workspace(&app) {
                    let _ = window.hide();
                }
                // Something on this computer that was started by hand is often just gone. A team's server isn't, and its
                // page has to say so.
                let page = match known {
                    true if local::HERE.is_some() && address::on_this_computer(&server) => "places",
                    true => "unreachable",
                    false => "choose",
                };
                // The invite link isn't lost: it stays in the field, or waits for the next try.
                let mut address = readable(&server);
                if let Some(invitation) = invitation {
                    if known {
                        shell.with(|i| i.wanted = Some(invitation));
                    } else {
                        address += &invitation;
                    }
                }
                show_own(&app, View { page, address, problem: Some(problem.into()), ..Default::default() });
            }
        }
    });
}

const EMPTY: &str = "about:blank";

/// What a window for a server begins with, and whether a step is this beginning. On Windows, it's empty until
/// src/windows.rs guards it and ends the beginning. Afterwards, no page may go there.
fn beginning(page: &Url, begins: &Arc<AtomicBool>) -> (WebviewUrl, impl Fn(&Url) -> bool + Send + 'static) {
    let empty = Url::parse(EMPTY).ok().filter(|_| cfg!(target_os = "windows"));
    begins.store(empty.is_some(), Ordering::Relaxed);
    let begins = begins.clone();
    (WebviewUrl::External(empty.unwrap_or_else(|| page.clone())), move |to| to.as_str() == EMPTY && begins.load(Ordering::Relaxed))
}

/// Asks the server for its health in a window that nobody sees. This way the system's own rules about
/// certificates and proxies apply, and the app needs no library for web requests.
fn check(app: &AppHandle, server: &Url) -> Result<(), &'static str> {
    const NOTHING: &str = "Nothing answers at this address, or this computer doesn't trust its certificate. Check the address and your internet connection.";
    const OTHER: &str = "Something answers at this address, but it isn't Workngn. Check the address.";
    let health = server.join("/api/v1/health").map_err(|_| OTHER)?;
    let (loaded, wait) = mpsc::channel();
    let home = server.clone();
    let new = Arc::new(AtomicBool::new(false));
    let (first, begins) = beginning(&health, &new);
    let builder = WebviewWindowBuilder::new(app, CHECK, first);
    // On Linux, Tauri offers the app's own pages once for each folder, and counts this window although it keeps
    // nothing. In the same folder as the app's own window, that window would stay empty.
    #[cfg(target_os = "linux")]
    let builder = builder.data_directory(app.path().app_local_data_dir().map_err(|_| NOTHING)?.join("check"));
    #[cfg(target_os = "windows")]
    let builder = builder.additional_browser_args(ENGINE);
    let window = builder
        .visible(false)
        .focused(false)
        .incognito(true)
        .on_navigation(move |to| begins(to) || address::way(to, &home) == Way::Stay)
        .on_new_window(|_, _| NewWindowResponse::Deny)
        .on_download(|_, _| false)
        .on_permission_request(|_, _| PermissionResponse::Deny)
        .on_page_load(move |_, page| {
            if page.event() == PageLoadEvent::Finished && !(cfg!(target_os = "windows") && page.url().as_str() == EMPTY) {
                let _ = loaded.send(());
            }
        })
        .build()
        .map_err(|e| {
            eprintln!("the check didn't start: {e}");
            NOTHING
        })?;
    #[cfg(target_os = "windows")]
    crate::windows::load(&window, server, &health, new).map_err(|_| NOTHING)?;
    let begin = Instant::now();
    let result = loop {
        if wait.recv_timeout(Duration::from_millis(50)).is_ok() {
            // On Linux and Windows, a failed load ends with an error page of the web engine, which has no address of its own.
            let text = answer(&window, "['about:', 'chrome-error:'].includes(location.protocol) ? 'about:' : document.body ? document.body.innerText : ''");
            if text.as_deref() == Some("about:") {
                break Err(NOTHING);
            }
            break if text.is_some_and(|text| address::is_workngn(&text)) { Ok(()) } else { Err(OTHER) };
        }
        // After a failed first load, the window has no address any more.
        let failed = begin.elapsed() > Duration::from_millis(300) && window.url().is_err();
        if failed || begin.elapsed() > PATIENCE {
            break Err(NOTHING);
        }
    };
    let _ = window.destroy();
    gone(app, CHECK);
    result
}

/// Waits a moment until a destroyed window is really gone. Only then its name is free again. And a new window can get the
/// old one's place in memory: on a Mac, Tauri would then take the late end of the old one for the end of the new one.
fn gone(app: &AppHandle, name: &str) {
    for _ in 0..100 {
        if app.get_webview_window(name).is_none() {
            break;
        }
        thread::sleep(Duration::from_millis(10));
    }
}

/// Asks a page for a text. The app asks here, not the page.
fn answer(window: &WebviewWindow, script: &str) -> Option<String> {
    let (send, wait) = mpsc::channel();
    window.eval_with_callback(script, move |text| {
        let _ = send.send(text);
    }).ok()?;
    serde_json::from_str(&wait.recv_timeout(Duration::from_secs(2)).ok()?).ok()
}

/// Opens the server's page, and returns the name of its window.
fn show_workspace(app: &AppHandle, server: &Url) -> tauri::Result<String> {
    let shell = app.state::<Shell>();
    let (wanted, after) = shell.with(|i| {
        i.after = None;
        let wanted = i.wanted.take();
        match i.once.take().filter(|(whose, _)| whose == server) {
            Some((_, once)) => (Some(once), Some(wanted)),
            None => (wanted, None),
        }
    });
    let wanted = wanted.and_then(|path| server.join(&path).ok());
    if let Some(window) = workspace(app) {
        if shell.with(|i| i.workspace.as_ref().is_some_and(|(_, open)| open == server)) {
            let name = window.label().to_owned();
            shell.with(|i| i.after = after.map(|path| (name.clone(), path)));
            match wanted {
                Some(page) => window.navigate(page)?,
                None => window.reload()?,
            }
            quiet::front(&window)?;
            return Ok(name);
        }
        window.destroy()?;
        gone(app, window.label());
    }
    let name = shell.with(|i| {
        i.count += 1;
        let name = format!("workspace-{}", i.count);
        i.workspace = Some((name.clone(), server.clone()));
        i.after = after.map(|path| (name.clone(), path));
        name
    });
    quiet::slow(app);
    app.add_capability(
        CapabilityBuilder::new(&name).local(false).remote(address::pages(server)).window(&name).permission("allow-about").permission("allow-connect").permission("allow-unread").permission("allow-notify").permission("allow-switch-server"),
    )?;

    let (home, links) = (server.clone(), Arc::new(Mutex::new(Links::default())));
    #[cfg(not(target_os = "macos"))]
    let more = links.clone();
    let (offers, opens, own, label) = (server.clone(), server.clone(), app.clone(), name.clone());
    let page = wanted.unwrap_or_else(|| server.clone());
    let new = Arc::new(AtomicBool::new(false));
    let (first, begins) = beginning(&page, &new);
    let builder = WebviewWindowBuilder::new(app, &name, first)
        .title(channel::NAME)
        .inner_size(1200.0, 800.0)
        .min_inner_size(360.0, 480.0)
        // Messages must arrive while the window is closed.
        .background_throttling(BackgroundThrottlingPolicy::Disabled)
        .profile_identifier(address::storage(server))
        .on_navigation(move |to| {
            if begins(to) {
                return true;
            }
            let way = address::way(to, &home);
            if way == Way::Browser && links.lock().is_ok_and(|mut links| links.may_open(Instant::now())) {
                open_browser(to);
            }
            way == Way::Stay
        })
        // On a Mac, a link for a new window comes through on_navigation first. The app shows no second window, but
        // such a file of the server, for example a PDF, can be saved.
        .on_new_window(move |to, _| {
            #[cfg(not(target_os = "macos"))]
            if address::way(&to, &opens) == Way::Browser && more.lock().is_ok_and(|mut links| links.may_open(Instant::now())) {
                open_browser(&to);
            }
            if address::way(&to, &opens) == Way::Stay && to.path().starts_with("/api/") {
                saving::fetch(&own, &label, to);
            }
            NewWindowResponse::Deny
        })
        .on_download(move |page, event| saving::happens(page.app_handle(), page.label(), &offers, event))
        // Without this line, the camera and the microphone would be allowed. Windows also asks here about every file
        // after the first that nobody clicked on, such as one that we fetch after the person's yes. src/saving.rs decides.
        .on_permission_request(|_, what| {
            if cfg!(target_os = "windows") && matches!(what, PermissionKind::AutomaticDownloads) {
                return PermissionResponse::Allow;
            }
            eprintln!("a page may not have this: {what:?}");
            PermissionResponse::Deny
        })
        .on_page_load(|window, page| {
            #[cfg(target_os = "linux")]
            window.state::<Shell>().with(|i| i.loaded = page.event() == PageLoadEvent::Finished);
            match page.event() {
                // The number belongs to the page before, perhaps of another person or server.
                PageLoadEvent::Started => show_unread(&window, 0),
                PageLoadEvent::Finished if page.url().as_str() == EMPTY => {} // the beginning on Windows, and the real page comes next
                PageLoadEvent::Finished => {
                    paint(&window);
                    if let Some((_, Some(path))) = window.state::<Shell>().with(|i| i.after.take_if(|(name, _)| name == window.label())) {
                        let _ = window.eval(move_to(&path));
                    }
                }
            }
        });
    // The normal title bar lets blurred remains of scrolled text shine through. This one has a color
    // of its own, see paint. The page can't tell us its theme, so a title could be unreadable: none.
    #[cfg(target_os = "macos")]
    let builder = builder.title_bar_style(tauri::TitleBarStyle::Transparent).hidden_title(!channel::SHOWS_NAME);
    // Linux knows no profiles, so each server gets a folder of its own. The sign-in lies there.
    #[cfg(target_os = "linux")]
    let builder = builder.data_directory(private_folder(app, server)?);
    #[cfg(target_os = "windows")]
    let builder = builder.data_directory(private_folder(app, server)?).additional_browser_args(ENGINE);
    shell.save_window(true); // the person may just have moved the window of the server before
    let saved = shell.with(|i| i.movement.last().or(i.settings.window));
    let window = quiet::build(builder, saved.is_none())?;
    let restored = saved.and_then(|place| restore_window(&window, place));
    if saved.is_some() {
        quiet::front(&window)?;
    }
    watch_window(&window, restored);
    #[cfg(target_os = "windows")]
    crate::windows::load(&window, server, &page, new)?;
    if window.theme().is_ok_and(|theme| theme == Theme::Dark) {
        let _ = window.set_background_color(Some(Color(0x17, 0x1b, 0x24, 255))); // until the page has loaded
    }
    let size = shell.with(|i| i.settings.zoom.unwrap_or(1.0));
    window.set_zoom(size)?;
    keep_painted(window);
    Ok(name)
}

// Wayland leaves placement to the compositor, even when GTK reports an origin of (0, 0).
fn knows_position() -> bool {
    #[cfg(target_os = "linux")]
    return std::env::var_os("WAYLAND_DISPLAY").is_none() && std::env::var_os("DISPLAY").is_some();
    #[cfg(not(target_os = "linux"))]
    true
}

fn screens_of(monitors: Vec<tauri::Monitor>) -> Vec<Screen> {
    let screen = |monitor: &tauri::Monitor| {
        let area = monitor.work_area();
        UNIT.screen((area.position.x, area.position.y), (area.size.width, area.size.height), monitor.scale_factor())
    };
    monitors.iter().map(screen).collect()
}

fn put(window: &WebviewWindow, x: i32, y: i32) {
    let _ = match UNIT {
        Unit::Points => window.set_position(tauri::LogicalPosition::new(x, y)),
        Unit::Pixels => window.set_position(tauri::PhysicalPosition::new(x, y)),
    };
}

/// Returns the place that the window got.
fn restore_window(window: &WebviewWindow, mut place: Placement) -> Option<Placement> {
    if !knows_position() {
        place.position = None;
        place.maximized = false;
    }
    let monitors = if place.position.is_none() {
        window.current_monitor().ok().flatten().or_else(|| window.primary_monitor().ok().flatten()).into_iter().collect()
    } else {
        window.available_monitors().unwrap_or_default()
    };
    let screens = screens_of(monitors);
    // Move first so the frame is measured at the destination scale.
    if let Some((x, y)) = place.fit(&screens, (0, 0)).and_then(|fit| fit.position) {
        put(window, x, y);
    }
    let (Ok(outer), Ok(inner), Ok(scale)) = (window.outer_size(), window.inner_size(), window.scale_factor()) else { return None };
    let frame = UNIT.size((outer.width.saturating_sub(inner.width), outer.height.saturating_sub(inner.height)), scale);
    let fit = place.fit(&screens, frame)?;
    let (w, h) = fit.size;
    if w < 360 || h < 480 {
        let _ = window.set_min_size(Some(LogicalSize::new(w.min(360), h.min(480))));
    }
    let _ = window.set_size(LogicalSize::new(w, h));
    if let Some((x, y)) = fit.position {
        put(window, x, y);
    }
    if fit.maximized {
        let _ = window.maximize();
    }
    Some(fit)
}

fn normal_window(window: &WebviewWindow) -> Option<Placement> {
    let scale = window.scale_factor().ok()?;
    let size = window.inner_size().ok()?.to_logical::<u32>(scale);
    let position = if knows_position() { window.outer_position().ok().map(|p| UNIT.position((p.x, p.y), scale)) } else { None };
    Some(Placement { position, size: (size.width, size.height), maximized: false }).filter(Placement::valid)
}

fn watch_window(window: &WebviewWindow, restored: Option<Placement>) {
    use tauri::WindowEvent;
    let app = window.app_handle().clone();
    let name = window.label().to_owned();
    // A window that fills the screen can't say where it would be otherwise. On a Mac, it only fills it a moment later.
    let first = restored.filter(|place| place.maximized).or_else(|| normal_window(window));
    app.state::<Shell>().with(|i| i.movement = Movement::begin(first));
    window.on_window_event(move |event| {
        if !matches!(event, WindowEvent::Moved(_) | WindowEvent::Resized(_) | WindowEvent::ScaleFactorChanged { .. }) {
            return;
        }
        let Some(window) = app.get_webview_window(&name) else { return };
        if !window.is_visible().unwrap_or(false) || window.is_minimized().unwrap_or(true) || window.is_fullscreen().unwrap_or(true) {
            return;
        }
        let Ok(maximized) = window.is_maximized() else { return };
        if maximized && !knows_position() { return; }
        let normal = if maximized { None } else { normal_window(&window) };
        app.state::<Shell>().with(|i| {
            if i.workspace.as_ref().is_some_and(|(label, _)| label == &name) {
                i.movement.observe(normal, maximized, Instant::now());
            }
        });
    });
}

/// Only this person may look into it. On Windows, that is true for everything in the folder for local data.
#[cfg(not(target_os = "macos"))]
fn private_folder(app: &AppHandle, server: &Url) -> tauri::Result<PathBuf> {
    let name: String = address::storage(server).iter().map(|byte| format!("{byte:02x}")).collect();
    let folder = app.path().app_local_data_dir()?.join("servers").join(name);
    #[cfg(target_os = "linux")]
    {
        use std::os::unix::fs::{DirBuilderExt, PermissionsExt};
        std::fs::DirBuilder::new().recursive(true).mode(0o700).create(&folder)?;
        std::fs::set_permissions(&folder, PermissionsExt::from_mode(0o700))?;
    }
    #[cfg(target_os = "windows")]
    std::fs::create_dir_all(&folder)?;
    Ok(folder)
}

/// Gives the title bar the page's color.
pub fn paint(window: &WebviewWindow) {
    if !window.label().starts_with("workspace-") {
        return;
    }
    let painted = window.clone();
    let _ = window.eval_with_callback("getComputedStyle(document.body).backgroundColor", move |text| {
        let color = serde_json::from_str::<String>(&text).ok().and_then(|text| address::color(&text));
        if let Some((r, g, b)) = color {
            let _ = painted.set_background_color(Some(Color(r, g, b, 255)));
        }
    });
}

/// People can change the colors inside the page, and the page has no request to say so.
/// So the app looks once a second while its window is in front, and ends with the window.
fn keep_painted(window: WebviewWindow) {
    thread::spawn(move || {
        while window.app_handle().get_webview_window(window.label()).is_some() {
            // The same timer can save a finished move, even after the window was hidden.
            window.state::<Shell>().save_window(false);
            if window.is_focused().unwrap_or(false) {
                paint(&window);
            }
            thread::sleep(Duration::from_secs(1));
        }
    });
}

/// Opens an https address in the person's normal browser. The program and its place are fixed.
fn open_browser(to: &Url) {
    #[cfg(target_os = "macos")]
    match Command::new("/usr/bin/open").arg(to.as_str()).spawn() {
        Ok(mut open) => drop(thread::spawn(move || open.wait())),
        Err(e) => eprintln!("not opened in the browser: {to} ({e})"),
    }
    #[cfg(target_os = "linux")]
    match Command::new("xdg-open").arg(to.as_str()).spawn() {
        Ok(mut open) => drop(thread::spawn(move || open.wait())),
        Err(e) => eprintln!("not opened in the browser: {to} ({e})"),
    }
    #[cfg(target_os = "windows")]
    crate::windows::browse(to);
}

/// Shows the licenses of the software of others, a file inside the app, in the system's own program for texts.
pub fn open_licenses(app: &AppHandle) {
    let Ok(folder) = app.path().resource_dir() else { return };
    #[cfg(target_os = "macos")]
    match Command::new("/usr/bin/open").arg("-t").arg(folder.join("LICENSES-OF-OTHERS.txt")).spawn() {
        Ok(mut open) => drop(thread::spawn(move || open.wait())),
        Err(e) => eprintln!("the licenses didn't open ({e})"),
    }
    #[cfg(target_os = "windows")]
    crate::windows::open(folder.join("LICENSES-OF-OTHERS.txt").to_string_lossy().into_owned());
    #[cfg(target_os = "linux")]
    match Command::new("xdg-open").arg(folder.join("LICENSES-OF-OTHERS.txt")).spawn() {
        Ok(mut open) => drop(thread::spawn(move || open.wait())),
        Err(e) => eprintln!("the licenses didn't open ({e})"),
    }
}

fn show_own(app: &AppHandle, view: View) {
    let Some(height) = tell_own(app, view) else { return };
    // On Windows, making a window while the app deals with a click would wait for itself for ever.
    if cfg!(target_os = "windows") {
        let app = app.clone();
        thread::spawn(move || open_own(&app, height));
    } else {
        open_own(app, height);
    }
}

/// Shows this in the app's own window. If there is none, it says how high a new one must be.
fn tell_own(app: &AppHandle, mut view: View) -> Option<f64> {
    view.here = local::HERE;
    view.opens = app.state::<Shell>().was_here();
    view.back = local::HERE.is_some() || app.state::<Shell>().settings(|s| s.server.is_some() || !s.servers.is_empty());
    view.apart = if channel::NAME == "Workngn" { "" } else { channel::NAME };
    let before = app.state::<Shell>().with(|i| std::mem::replace(&mut i.view, view.clone()).page);
    if before == "folders" && view.page != "folders" {
        folders::closed(app);
    }
    if before == "key" && view.page != "key" {
        key::closed(app);
    }
    if before == "service" && view.page != "service" {
        service::closed(app);
    }
    if before == "coding" && view.page != "coding" {
        coding::closed(app);
    }
    let height = if matches!(view.page, "folders" | "coding") { 680.0 } else { 520.0 };
    if let Some(own) = app.get_webview_window(OWN) {
        if let Ok(view) = serde_json::to_string(&view) {
            let _ = own.eval(format!("show({view})"));
        }
        if height > 520.0 {
            let _ = own.set_size(LogicalSize::new(560.0, height));
        }
        let _ = quiet::front(&own);
        return None;
    }
    Some(height)
}

fn open_own(app: &AppHandle, height: f64) {
    let builder = WebviewWindowBuilder::new(app, OWN, WebviewUrl::App("index.html".into()))
        .title(channel::NAME)
        .inner_size(560.0, height)
        .min_inner_size(360.0, 400.0)
        .on_page_load(|window, page| {
            if page.event() == PageLoadEvent::Finished {
                if window.app_handle().state::<Shell>().with(|i| i.view.page == "quit") {
                    eprintln!("the window with the question before quitting has loaded");
                }
                let _ = quiet::front(&window);
            }
        })
        .on_navigation(is_own_page) // nothing else is ever shown here
        .on_new_window(|_, _| NewWindowResponse::Deny)
        .on_permission_request(|_, _| PermissionResponse::Deny);
    #[cfg(target_os = "macos")]
    let builder = builder.title_bar_style(tauri::TitleBarStyle::Transparent).hidden_title(!channel::SHOWS_NAME);
    #[cfg(target_os = "windows")]
    let builder = builder.additional_browser_args(ENGINE);
    // It appears when there is something to see.
    match quiet::build(builder, false) {
        #[cfg(not(target_os = "macos"))]
        Ok(own) => drop(own.hide_menu()), // it is for the workspace
        #[cfg(target_os = "macos")]
        Ok(_) => {}
        Err(e) => eprintln!("the app's own window didn't open: {e}"),
    }
}

/// The pages that are packed into the app. On Windows, they have an address that never leaves the app.
fn is_own_page(url: &Url) -> bool {
    if cfg!(target_os = "windows") {
        url.scheme() == "http" && url.host_str() == Some("tauri.localhost") && url.port().is_none()
    } else {
        url.scheme() == "tauri"
    }
}

/// The second lock: Tauri has already checked who asks, and this checks it again.
fn is_own(window: &WebviewWindow) -> Result<(), &'static str> {
    let right = window.label() == OWN && window.url().is_ok_and(|url| is_own_page(&url));
    if right { Ok(()) } else { Err("not allowed") }
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
pub struct About {
    version: String,
    /// Whether this computer is connected to the page's own server. About other servers, the page learns nothing.
    connected: bool,
    can_connect: bool,
    /// The first part of the links that open this app. A sign-in in the person's browser comes back with one.
    links: &'static str,
    /// The page shows its entry only if the app knows the request.
    can_switch: bool,
}

/// The server that a page belongs to, if it may ask for something.
fn page_of(window: &WebviewWindow, shell: &Shell) -> Result<Url, &'static str> {
    let (name, server) = shell.with(|i| i.workspace.clone()).ok_or("not allowed")?;
    let right = window.label() == name && window.url().is_ok_and(|url| address::way(&url, &server) == Way::Stay);
    if right { Ok(server) } else { Err("not allowed") }
}

/// The server's page has five requests, and no more.
#[tauri::command(async)]
pub fn about(window: WebviewWindow, shell: State<Shell>, computer: State<Computer>) -> Result<About, &'static str> {
    let (connected, can_connect) = computer.seen_from(&page_of(&window, &shell)?);
    Ok(About { version: window.package_info().version.to_string(), connected, can_connect, links: channel::LINK, can_switch: true })
}

/// Gets a code for connecting this computer. The page enters it, and then the app's own window asks the person.
#[tauri::command(async)]
pub fn connect(window: WebviewWindow, shell: State<Shell>) -> Result<Code, &'static str> {
    computer::connect(window.app_handle(), page_of(&window, &shell)?)
}

/// Shows on the app's icon how much is unread. It is only ever a number, and 0 removes it.
#[tauri::command]
pub fn unread(window: WebviewWindow, shell: State<Shell>, count: u32) -> Result<(), &'static str> {
    page_of(&window, &shell)?;
    show_unread(&window, count);
    if count == 0 {
        notices::clear(); // also when somebody signs out
    }
    Ok(())
}

/// Shows a notification. A click on it opens a page of the same server, and nothing else.
#[tauri::command(async)]
pub fn notify(window: WebviewWindow, shell: State<Shell>, limit: State<Limit>, title: String, text: String, page: String) -> Result<(), &'static str> {
    let notice = Notice::read(&title, &text, &page, &page_of(&window, &shell)?)?;
    if !limit.allows(Instant::now()) {
        return Err("Too many notifications. Wait a minute.");
    }
    notices::show(window.app_handle(), notice)
}

fn show_unread(window: &WebviewWindow, count: u32) {
    #[cfg(target_os = "linux")]
    let _ = (window, bar::unread(count.min(999)));
    #[cfg(target_os = "windows")]
    let _ = window.set_overlay_icon((count > 0).then(crate::windows::dot));
    #[cfg(target_os = "macos")]
    let _ = window.set_badge_count((count > 0).then_some(count.min(999).into()));
}

#[tauri::command]
pub fn own_view(window: WebviewWindow, shell: State<Shell>) -> Result<View, &'static str> {
    is_own(&window)?;
    Ok(shell.with(|i| i.view.clone()))
}

#[tauri::command]
pub fn own_open(window: WebviewWindow, address: String) -> Result<(), &'static str> {
    is_own(&window)?;
    open(window.app_handle(), address::read(&address)?, address::invitation(&address));
    Ok(())
}

/// Where the person wants to use Workngn: on this computer, or in a team.
#[tauri::command]
pub fn own_place(window: WebviewWindow, shell: State<Shell>, here: bool) -> Result<(), &'static str> {
    is_own(&window)?;
    let app = window.app_handle();
    match (here, local::HERE) {
        (true, Some("yes")) => local::start(app),
        (true, _) => return Err("This doesn't work here yet."),
        _ => {
            // One that doesn't answer any more may only need a small change.
            let address = shell.with(|i| if i.view.page == "places" { i.view.address.clone() } else { String::new() });
            show_own(app, View { page: "choose", address, ..Default::default() });
        }
    }
    Ok(())
}

/// Takes a server out of the list. This deletes nothing else: its data is on that server, and the sign-in stays too.
#[tauri::command]
pub fn own_forget_server(window: WebviewWindow, shell: State<Shell>, address: String) -> Result<(), &'static str> {
    is_own(&window)?;
    if shell.with(|i| i.view.page) != "servers" {
        return Err("not possible now");
    }
    let server = address::read(&address)?;
    shell.with(|i| i.settings.servers.retain(|one| one != server.as_str()));
    shell.save();
    change_server(window.app_handle());
    Ok(())
}

/// Back to the question above, or to the list.
#[tauri::command]
pub fn own_places(window: WebviewWindow, shell: State<Shell>) -> Result<(), &'static str> {
    is_own(&window)?;
    let app = window.app_handle();
    if !shell.is_here() {
        local::leave(app);
    }
    change_server(app);
    Ok(())
}

/// The name of the person who uses Workngn on this computer.
#[tauri::command]
pub fn own_name(window: WebviewWindow, name: String) -> Result<(), &'static str> {
    is_own(&window)?;
    local::name(window.app_handle(), &name)
}

#[tauri::command]
pub fn own_again(window: WebviewWindow) -> Result<(), &'static str> {
    is_own(&window)?;
    start(window.app_handle());
    Ok(())
}

#[tauri::command]
pub fn own_change(window: WebviewWindow, shell: State<Shell>) -> Result<(), &'static str> {
    is_own(&window)?;
    let address = shell.server().filter(|_| !shell.is_here()).map(|s| readable(&s)).unwrap_or_default();
    show_own(window.app_handle(), View { page: "choose", address, ..Default::default() });
    Ok(())
}

#[tauri::command]
pub fn own_shortcut(window: WebviewWindow, shell: State<Shell>, keys: Option<String>) -> Result<(), &'static str> {
    is_own(&window)?;
    let app = window.app_handle().clone();
    shortcut::listen(&app, keys.as_deref())?;
    shell.with(|i| i.settings.shortcut = keys);
    shell.save();
    // In the background, so that the window still gets its answer.
    thread::spawn(move || {
        let seen = workspace(&app).is_some_and(|w| w.is_visible().unwrap_or(false));
        if seen {
            let _ = window.destroy();
        } else {
            start(&app); // it goes on in the same window
        }
    });
    Ok(())
}

#[tauri::command]
pub fn own_answer(window: WebviewWindow, number: u32, yes: bool) -> Result<(), &'static str> {
    is_own(&window)?;
    let app = window.app_handle().clone();
    if computer::answer(&app, number, yes) && !yes {
        thread::spawn(move || {
            let _ = window.destroy();
        });
    }
    Ok(())
}

/// "Try again" after the runner has stopped.
#[tauri::command]
pub fn own_online(window: WebviewWindow) -> Result<(), &'static str> {
    is_own(&window)?;
    computer::start(window.app_handle());
    Ok(())
}

/// Opens the list of folders, or goes back from it.
#[tauri::command]
pub fn own_folders(window: WebviewWindow, open: bool) -> Result<(), &'static str> {
    is_own(&window)?;
    if open { show_folders(window.app_handle()) } else { show_computer(window.app_handle()) }
    Ok(())
}

#[tauri::command]
pub fn own_choose(window: WebviewWindow, prefix: String) -> Result<(), &'static str> {
    is_own(&window)?;
    folders::choose(&window, prefix)
}

#[tauri::command]
pub fn own_allow(window: WebviewWindow, number: u32, yes: bool) -> Result<(), &'static str> {
    is_own(&window)?;
    folders::answer(window.app_handle(), number, yes);
    Ok(())
}

#[tauri::command]
pub fn own_forbid(window: WebviewWindow, prefix: String) -> Result<(), &'static str> {
    is_own(&window)?;
    folders::forbid(window.app_handle(), prefix);
    Ok(())
}

/// Opens the rules of a project from the list.
#[tauri::command]
pub fn own_rules(window: WebviewWindow, prefix: String) -> Result<(), &'static str> {
    is_own(&window)?;
    folders::rules(window.app_handle(), prefix);
    Ok(())
}

/// The rules as they were typed, to be checked. Without any, the person went back. This saves nothing yet.
#[tauri::command]
pub fn own_typed(window: WebviewWindow, number: u32, rules: Option<Rules>) -> Result<(), &'static str> {
    is_own(&window)?;
    folders::typed(window.app_handle(), number, rules);
    Ok(())
}

/// The answer below the risks.
#[tauri::command]
pub fn own_save(window: WebviewWindow, number: u32, yes: bool) -> Result<(), &'static str> {
    is_own(&window)?;
    folders::save(window.app_handle(), number, yes);
    Ok(())
}

/// Opens the limits of this computer from the list.
#[tauri::command]
pub fn own_limits(window: WebviewWindow) -> Result<(), &'static str> {
    is_own(&window)?;
    folders::limits(window.app_handle());
    Ok(())
}

#[tauri::command]
pub fn own_save_limits(window: WebviewWindow, number: u32, limits: Option<Limits>) -> Result<(), &'static str> {
    is_own(&window)?;
    folders::save_limits(window.app_handle(), number, limits);
    Ok(())
}

/// The answer to the question before quitting.
#[tauri::command]
pub fn own_quit(window: WebviewWindow, shell: State<Shell>, yes: bool) -> Result<(), &'static str> {
    is_own(&window)?;
    let shown = shell.with(|i| i.view.page);
    eprintln!("the answer to the question before quitting: {}, while the window shows \"{shown}\"", if yes { "yes" } else { "no" });
    if shown != "quit" {
        return Err("not asked");
    }
    // In the background, so that the window still gets its answer.
    thread::spawn(move || {
        if yes {
            bar::quit(window.app_handle());
        } else {
            let _ = window.destroy();
        }
    });
    Ok(())
}

/// Looks whether agents have what they need on this computer, and shows it. The same request looks again.
#[tauri::command]
pub fn own_setup(window: WebviewWindow, shell: State<Shell>) -> Result<(), &'static str> {
    is_own(&window)?;
    let app = window.app_handle();
    if shell.with(|i| i.view.page != "setup") {
        show_own(app, View { page: "setup", ..Default::default() });
    }
    let unheard = app.state::<Setup>().unheard();
    let busy = app.state::<Key>().busy();
    setup::look(app, if unheard.is_empty() && busy { "The last change of the key isn't finished yet.".into() } else { unheard });
    Ok(())
}

/// Opens one of our fixed addresses in the browser.
#[tauri::command]
pub fn own_help(window: WebviewWindow, what: String) -> Result<(), &'static str> {
    is_own(&window)?;
    let address = setup::help(&what).and_then(|address| Url::parse(address).ok()).ok_or("not known")?;
    open_browser(&address);
    Ok(())
}

/// Shows the window for an API key, if the check has offered this. Only the person can open it.
fn show_key(window: &WebviewWindow, what: &str) -> Result<AppHandle, &'static str> {
    is_own(window)?;
    let app = window.app_handle();
    if !app.state::<Shell>().with(|i| i.view.page == "setup") || !app.state::<Setup>().can(what) {
        return Err("not possible now");
    }
    app.state::<Key>().reserve()?;
    show_own(app, View { page: "key", key: Some(app.state::<Key>().shown()), ..Default::default() });
    Ok(app.clone())
}

/// Opens the form for a new key, also for one that replaces another.
#[tauri::command]
pub fn own_key(window: WebviewWindow, setup: State<Setup>, whose: key::For) -> Result<(), &'static str> {
    key::enter(&show_key(&window, whose.enter(&setup))?, whose, false);
    Ok(())
}

/// The key as it was typed. Without one, the person went back.
#[tauri::command]
pub fn own_save_key(window: WebviewWindow, number: u32, key: Option<String>) -> Result<(), &'static str> {
    is_own(&window)?;
    key::save(window.app_handle(), number, key);
    Ok(())
}

/// Deletes the key from this computer. The page has asked before.
#[tauri::command]
pub fn own_delete_key(window: WebviewWindow, whose: key::For) -> Result<(), &'static str> {
    key::delete(&show_key(&window, whose.delete())?, whose);
    Ok(())
}

/// The buttons and the switch of the page about updates.
#[tauri::command]
pub fn own_updates(window: WebviewWindow, what: String) -> Result<(), &'static str> {
    is_own(&window)?;
    let app = window.app_handle();
    match what.as_str() {
        "look" => updates::look_soon(app),
        "restart" => updates::go(app),
        "on" | "off" => updates::choose(app, what == "on"),
        "show" => show_updates(app),
        "page" => open_browser(&Url::parse(updates::PAGE).map_err(|_| "not known")?),
        _ => return Err("not known"),
    }
    Ok(())
}

/// The buttons of the page about backups.
#[tauri::command]
pub fn own_backups(window: WebviewWindow, shell: State<Shell>, what: String) -> Result<(), &'static str> {
    is_own(&window)?;
    let app = window.app_handle();
    if !shell.is_here() {
        return Err("not possible now");
    }
    match what.as_str() {
        "save" => return local::save_backup(app),
        "file" => drop(local::backup_file(app).map(|file| show_file(&file))),
        _ => return Err("not known"),
    }
    Ok(())
}

/// Puts a backup in the place of what is there now. The page has asked before.
#[tauri::command]
pub fn own_open_backup(window: WebviewWindow, shell: State<Shell>, name: String) -> Result<(), &'static str> {
    is_own(&window)?;
    if !shell.is_here() || shell.with(|i| i.view.page != "backups") {
        return Err("not possible now");
    }
    local::open_backup(window.app_handle(), &name)
}

/// The two buttons of the page about a forgotten password. No page of a workspace can ask for this, whoever is signed in there.
#[tauri::command]
pub fn own_forgotten(window: WebviewWindow, shell: State<Shell>, what: String) -> Result<(), &'static str> {
    is_own(&window)?;
    if !shell.is_here() || shell.with(|i| i.view.page != "forgotten") {
        return Err("not possible now");
    }
    match what.as_str() {
        "open" => local::help(window.app_handle(), "openAccount"),
        "password" => local::help(window.app_handle(), "newPassword"),
        _ => Err("not known"),
    }
}

/// Shows the window for the AI service of OpenCode, if the check has offered this. Only the person can open it.
fn show_service(window: &WebviewWindow, what: &str) -> Result<AppHandle, &'static str> {
    is_own(window)?;
    let app = window.app_handle();
    if !app.state::<Shell>().with(|i| i.view.page == "setup") || !app.state::<Setup>().can(what) {
        return Err("not possible now");
    }
    if !app.state::<Service>().reserve() {
        return Err("One moment. Then try it again.");
    }
    show_own(app, View { page: "service", service: Some(app.state::<Service>().shown()), ..Default::default() });
    Ok(app.clone())
}

/// Opens the form for the AI service, also for one that replaces another.
#[tauri::command]
pub fn own_service(window: WebviewWindow, setup: State<Setup>) -> Result<(), &'static str> {
    service::choose(&show_service(&window, if setup.can("choose") { "choose" } else { "change" })?);
    Ok(())
}

/// Leads from the form to the window for the key that is missing there. This ends the form, but not what was typed in it.
#[tauri::command]
pub fn own_service_key(window: WebviewWindow, number: u32) -> Result<(), &'static str> {
    is_own(&window)?;
    let app = window.app_handle();
    let whose = app.state::<Service>().needs(number).ok_or("not possible now")?;
    app.state::<Key>().reserve()?;
    app.state::<Service>().leave();
    show_own(app, View { page: "key", key: Some(app.state::<Key>().shown()), ..Default::default() });
    key::enter(app, whose, true);
    Ok(())
}

/// The address and the model as they were typed. Without them, the person went back.
#[tauri::command]
pub fn own_typed_service(window: WebviewWindow, number: u32, service: Option<service::Typed>) -> Result<(), &'static str> {
    is_own(&window)?;
    service::typed(window.app_handle(), number, service);
    Ok(())
}

#[tauri::command]
pub fn own_save_service(window: WebviewWindow, number: u32, yes: bool) -> Result<(), &'static str> {
    is_own(&window)?;
    service::save(window.app_handle(), number, yes);
    Ok(())
}

/// Takes the choice back. The page has asked before.
#[tauri::command]
pub fn own_remove_service(window: WebviewWindow) -> Result<(), &'static str> {
    service::forget(&show_service(&window, "remove")?);
    Ok(())
}

/// Shows which coding tools agents may use on this computer. The same request looks again. Only the person can open it.
#[tauri::command]
pub fn own_coding(window: WebviewWindow, shell: State<Shell>, coding: State<Coding>) -> Result<(), &'static str> {
    is_own(&window)?;
    let app = window.app_handle();
    match shell.with(|i| i.view.page) {
        "coding" if coding.asks() => return Err("not possible now"),
        "coding" => {}
        "setup" => show_own(app, View { page: "coding", ..Default::default() }),
        _ => return Err("not possible now"),
    }
    coding::look(app, String::new());
    Ok(())
}

/// Lets the runner ask about one tool of the list, or without one about all that can be connected.
#[tauri::command]
pub fn own_connect_tool(window: WebviewWindow, tool: Option<String>) -> Result<(), &'static str> {
    change_tools(&window, |app| coding::connect(app, tool))
}

/// Only the app's own coding tools window can request a Codex question.
#[tauri::command]
pub fn own_codex(window: WebviewWindow, action: String, ticket: String) -> Result<(), &'static str> {
    change_tools(&window, |app| coding::codex(app, action, ticket))
}

#[tauri::command]
pub fn own_answer_tool(window: WebviewWindow, number: u32, yes: bool) -> Result<(), &'static str> {
    is_own(&window)?;
    coding::answer(window.app_handle(), number, yes);
    Ok(())
}

/// Agents can't start with this tool any more. The page has asked before.
#[tauri::command]
pub fn own_disconnect_tool(window: WebviewWindow, tool: String) -> Result<(), &'static str> {
    change_tools(&window, |app| coding::disconnect(app, tool))
}

/// Changes something in the list, if the person is looking at it and it offers this.
fn change_tools(window: &WebviewWindow, change: impl FnOnce(&AppHandle) -> bool) -> Result<(), &'static str> {
    is_own(window)?;
    let app = window.app_handle();
    if !coding_seen(app) || !change(app) {
        return Err("One moment. Then try it again.");
    }
    coding_changed(app);
    Ok(())
}
