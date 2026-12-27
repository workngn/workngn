//! Updates of the app itself. It asks our website for the newest version, never the server of a team. It takes only
//! a file that our own key has signed for exactly that version, and only a newer one. It installs nothing before the
//! person says so. Then it puts the new app in place while quitting, after the runner has ended, so a run is never
//! interrupted.
use crate::{bar, channel, computer::Computer, quiet::QUIET, shell};
use base64::{Engine, engine::general_purpose::STANDARD};
use minisign_verify::{PublicKey, Signature};
use serde::Serialize;
use std::{
    path::PathBuf,
    sync::{Arc, Mutex, mpsc},
    thread,
    time::{Duration, Instant, SystemTime},
};
use tauri::{AppHandle, Manager, Url, Wry, async_runtime, plugin::Plugin};
use tauri_plugin_updater::{Error, Update, UpdaterExt};

/// Whether the app looks by itself until the person decides. This line alone changes it for everybody.
const BY_ITSELF: bool = true;
/// The small file on our website that names the newest version. NEVER change this address: every app that somebody has
/// installed goes on asking here, for good. Nobody has to trust it, because only the signature counts.
const ADDRESS: &str = channel::of(
    "https://workngn.ai/desktop/updates.json",
    "https://workngn.ai/desktop/beta/updates.json",
    "https://workngn.ai/desktop/canary/updates.json",
    "https://workngn.ai/desktop/none", // never asked, because the test build of a pull request has no key
);
/// Where a person finds a new version, if the app can't install it.
pub const PAGE: &str = "https://workngn.ai/download/";
/// The line in update-key.pub, or in the file of a beta or a canary, see build.rs. Without it, updates are switched off.
const KEY: Option<&str> = option_env!("WORKNGN_UPDATE_KEY");
const DAY: Duration = Duration::from_secs(24 * 60 * 60);
const HOUR: Duration = Duration::from_secs(60 * 60);
/// The app has about 10 MB. Whatever is much larger isn't an update.
const MOST: usize = 200 << 20;
/// How long a download may stand still.
const PATIENCE: Duration = Duration::from_secs(60);

#[derive(Serialize, Clone, Default, Debug, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct Shown {
    /// "off", "idle", "looking", "newest", "ready", "move", "byhand", "nonews", "unreachable" or "refused"
    pub state: &'static str,
    /// The version that is running.
    pub now: String,
    /// The new one, as far as it's known.
    pub version: String,
    pub by_itself: bool,
    /// The update waits during preparation and while the agent works.
    pub working: bool,
    pub preparing: bool,
}

#[derive(Default)]
struct Inside {
    state: &'static str,
    version: String,
    /// Checked, and kept in memory, where no other program can change it.
    ready: Option<(Update, Vec<u8>)>,
    busy: bool,
    /// When the person asked for a restart. It counts only for a moment, because the system can refuse to quit.
    asked: Option<Instant>,
    restart: bool,
    computer_ends: bool,
}

#[derive(Default)]
pub struct Updates(Mutex<Inside>);

impl Updates {
    fn with<T>(&self, change: impl FnOnce(&mut Inside) -> T) -> T {
        change(&mut self.0.lock().unwrap_or_else(|broken| broken.into_inner()))
    }
}

pub fn shown(app: &AppHandle) -> Shown {
    let (state, version) = app.state::<Updates>().with(|i| (i.state, i.version.clone()));
    let computer = app.state::<Computer>().shown();
    Shown {
        state: if KEY.is_none() { "off" } else if state.is_empty() { "idle" } else { state },
        now: app.package_info().version.to_string(),
        version,
        by_itself: by_itself(app),
        working: !computer.work.is_empty(),
        preparing: computer.preparing,
    }
}

fn by_itself(app: &AppHandle) -> bool {
    app.state::<shell::Shell>().settings(|s| s.updates).unwrap_or(BY_ITSELF)
}

/// The entry in the menus, and whether it can be clicked. None while there is nothing new.
pub fn line(shown: &Shown) -> Option<(String, bool)> {
    match shown.state {
        "ready" if shown.preparing => Some(("Updates when the run has finished".into(), false)),
        "ready" if shown.working => Some(("Updates when the agent has finished".into(), false)),
        "ready" => Some((format!("Restart to update to {}", shown.version), true)),
        "move" | "byhand" => Some((format!("Version {} is there…", shown.version), true)),
        _ => None,
    }
}

/// Called once, when the app opens. Looks now and then once a day, or an hour after a try that failed.
pub fn start(app: &AppHandle) {
    app.manage(Updates::default());
    let Some(key) = KEY else { return };
    // As a registered plugin, the library would add four requests that a page could try. So the app only lets it
    // read its settings, and never registers it.
    let settings = serde_json::json!({
        "pubkey": key,
        "endpoints": [ADDRESS],
        "requireSignedVersion": true, // otherwise, an old version could be offered under a new number
        "dangerousInsecureTransportProtocol": QUIET, // the tests have a server on this computer
    });
    let mut library = tauri_plugin_updater::Builder::new().build::<Wry>();
    if let Err(e) = library.initialize(app, settings) {
        return eprintln!("no updates: {e}");
    }
    let app = app.clone();
    thread::spawn(move || {
        let mut next = SystemTime::UNIX_EPOCH;
        loop {
            let now = SystemTime::now();
            // By the clock, because a computer that sleeps doesn't count. If the clock was wrong, it looks too.
            if by_itself(&app) && next.duration_since(now).map_or(true, |left| left > DAY) {
                look(&app);
                next = now + if matches!(shown(&app).state, "nonews" | "unreachable" | "refused") { HOUR } else { DAY };
            }
            thread::sleep(Duration::from_secs(60));
        }
    });
}

/// The same in the background, for a click, or when a server needs a newer app.
pub fn look_soon(app: &AppHandle) {
    let app = app.clone();
    thread::spawn(move || look(&app));
}

/// A server refused this version. If the person allows it, the app looks at once.
pub fn needed(app: &AppHandle) {
    if by_itself(app) {
        look_soon(app);
    }
}

fn look(app: &AppHandle) {
    let updates = app.state::<Updates>();
    let Some(address) = address(app).filter(|_| KEY.is_some()) else { return };
    if updates.with(|i| std::mem::replace(&mut i.busy, true)) {
        return;
    }
    // While one is ready, the menus go on offering it.
    updates.with(|i| if i.ready.is_none() { i.state = "looking" });
    changed(app);
    let found = search(app, address);
    updates.with(|i| {
        i.busy = false;
        match found {
            Ok(Found::Nothing) => (i.state, i.ready) = ("newest", None), // also when a version was withdrawn
            Ok(Found::Same) => i.state = "ready",
            Ok(Found::Ready(update, bytes)) => (i.version, i.state, i.ready) = (update.version.clone(), "ready", Some((*update, bytes))),
            Ok(Found::ByHand(state, version)) => (i.state, i.version, i.ready) = (state, version, None),
            Err(state) if i.ready.is_none() => i.state = state,
            Err(_) => {}
        }
    });
    changed(app);
}

enum Found {
    Nothing,
    /// The one that is ready already.
    Same,
    Ready(Box<Update>, Vec<u8>),
    ByHand(&'static str, String),
}

fn search(app: &AppHandle, address: Url) -> Result<Found, &'static str> {
    let newer = Arc::new(Mutex::new(None));
    let keep = newer.clone();
    let updater = app
        .updater_builder()
        .version_comparator(move |now, offered| {
            let newer = offered.version > now && channel::has(offered.version.pre.as_str()); // never back to an older one
            *keep.lock().unwrap_or_else(|broken| broken.into_inner()) = newer.then(|| (offered.version.to_string(), offered.notes));
            newer
        })
        .timeout(Duration::from_secs(30))
        .configure_client(|client| client.https_only(!QUIET))
        .endpoints(vec![address])
        .and_then(|builder| builder.build())
        .map_err(problem)?;
    let update = match async_runtime::block_on(updater.check()) {
        Ok(Some(update)) => update,
        Ok(None) => return Ok(Found::Nothing),
        // There is no file for this kind of computer. On a Mac, that's no news.
        Err(Error::TargetNotFound(_) | Error::TargetsNotFound(_)) => {
            let (version, notes) = newer.lock().unwrap_or_else(|broken| broken.into_inner()).take().ok_or("nonews")?;
            let known = news(notes.as_deref()).is_some_and(|(known, _)| known == version);
            return if known && !cfg!(target_os = "macos") { Ok(Found::ByHand("byhand", version)) } else { Err("nonews") };
        }
        Err(e) => return Err(problem(e)),
    };
    // The list itself isn't signed. So the app speaks of a version that it can't install only if our key says that it exists.
    let known = news(update.body.as_deref()).filter(|(version, _)| *version == update.version);
    let by_hand = |state| if known.is_some() { Ok(Found::ByHand(state, update.version.clone())) } else { Err("refused") };
    if app.state::<Updates>().with(|i| i.ready.as_ref().is_some_and(|(ready, _)| ready.version == update.version && ready.signature == update.signature)) {
        return Ok(Found::Same);
    }
    if let Err(state) = place() {
        return by_hand(state);
    }
    if app.state::<shell::Shell>().settings(|s| s.stuck.as_ref() == Some(&update.version)) {
        return by_hand("byhand");
    }
    match fits(&update.signature, &update.version) {
        Some(true) => {}
        Some(false) if known.as_ref().is_some_and(|(_, needs)| *needs > system()) => return by_hand("byhand"),
        Some(false) => {
            eprintln!("no update: our key didn't say that it needs a newer macOS");
            return Err("refused");
        }
        None => {
            eprintln!("no update: the file is for another kind of computer");
            return Err("refused");
        }
    }
    let bytes = download(update.clone())?;
    Ok(Found::Ready(Box::new(update), bytes))
}

/// Whether the file can run on this Mac, by its signed name. None if it's for another kind of computer. The list on
/// our website isn't signed, and an app that doesn't open could never repair itself. The library checks the
/// signature, with this name, after the download.
fn fits(signature: &str, version: &str) -> Option<bool> {
    let (_, file) = signed(signature)?;
    let kind = if cfg!(target_arch = "aarch64") { "apple" } else { "intel" };
    Some(numbers(file.strip_prefix(&format!("{}{version}-{kind}-macos", channel::FILES))?.strip_suffix(".app.tar.gz")?)? <= system())
}

/// A signature, and the name of its file. Nothing is checked yet. The old kind of signature doesn't count.
fn signed(signature: &str) -> Option<(Signature, String)> {
    let text = String::from_utf8(STANDARD.decode(signature.trim()).ok()?).ok()?;
    if !STANDARD.decode(text.lines().nth(1)?).ok()?.starts_with(b"ED") {
        return None;
    }
    let signature = Signature::decode(&text).ok()?;
    let file = signature.trusted_comment().split('\t').find_map(|part| part.strip_prefix("file:"))?.to_string();
    Some((signature, file))
}

/// Which version exists, and which macOS it needs, as our key has signed it. The signed file contains only its own
/// name, such as "Workngn-0.2.0-news-macos13.0", so the signature alone says everything.
fn news(signature: Option<&str>) -> Option<(String, (isize, isize))> {
    let (signature, file) = signed(signature?)?;
    let key = String::from_utf8(STANDARD.decode(KEY?).ok()?).ok()?;
    PublicKey::decode(&key).ok()?.verify(file.as_bytes(), &signature, false).ok()?;
    let (version, needs) = file.strip_prefix(channel::FILES)?.split_once("-news-macos")?;
    Some((version.into(), numbers(needs)?))
}

fn numbers(system: &str) -> Option<(isize, isize)> {
    let (main, more) = system.split_once('.')?;
    Some((main.parse().ok()?, more.parse().ok()?))
}

#[cfg(target_os = "macos")]
fn system() -> (isize, isize) {
    let version = objc2_foundation::NSProcessInfo::processInfo().operatingSystemVersion();
    (version.majorVersion, version.minorVersion)
}
#[cfg(not(target_os = "macos"))]
fn system() -> (isize, isize) {
    (0, 0)
}

/// Fetches the file. The library gives it back only if the signature fits the file, the key and the version.
fn download(update: Update) -> Result<Vec<u8>, &'static str> {
    enum News {
        Part(usize),
        End(Result<Vec<u8>, Error>),
    }
    let (tell, news) = mpsc::channel();
    let part = tell.clone();
    let task = async_runtime::spawn(async move {
        let end = update.download(move |size, _| drop(part.send(News::Part(size))), || {}).await;
        let _ = tell.send(News::End(end));
    });
    let mut size = 0;
    loop {
        match news.recv_timeout(PATIENCE) {
            Ok(News::End(end)) => return end.map_err(problem),
            Ok(News::Part(more)) if size + more <= MOST => size += more,
            other => {
                task.abort();
                eprintln!("no update: {}", if other.is_ok() { "the file is too large" } else { "the download stood still" });
                return Err(if other.is_ok() { "refused" } else { "unreachable" });
            }
        }
    }
}

/// Says what went wrong. No connection is nothing unusual, and neither is a list that is missing or isn't one, such as
/// an error page. But a file that doesn't fit is.
fn problem(e: Error) -> &'static str {
    eprintln!("no update: {e}");
    match e {
        Error::Minisign(_) | Error::Base64(_) | Error::SignatureUtf8(_) | Error::MissingSignedVersion | Error::SignedVersionMismatch { .. } => "refused",
        Error::ReleaseNotFound | Error::Serialization(_) => "nonews",
        Error::Reqwest(e) if e.is_decode() => "nonews",
        _ => "unreachable",
    }
}

fn address(app: &AppHandle) -> Option<Url> {
    if !QUIET {
        return Url::parse(ADDRESS).ok();
    }
    let file = app.path().app_config_dir().ok()?.join("updates");
    std::fs::read_to_string(file).ok()?.trim().parse().ok()
}

#[cfg(target_os = "macos")]
fn bundle() -> Option<PathBuf> {
    let own = std::env::current_exe().ok()?;
    own.ancestors().nth(3).filter(|app| app.extension().is_some_and(|end| end == "app")).map(PathBuf::from)
}
#[cfg(not(target_os = "macos"))]
fn bundle() -> Option<PathBuf> {
    None
}

/// Whether the app can replace itself without anybody's password. If not, the state that says why.
#[cfg(target_os = "macos")]
fn place() -> Result<(), &'static str> {
    use std::{ffi::CString, io, os::unix::ffi::OsStrExt};
    let app = bundle().ok_or("byhand")?;
    for place in [app.parent().ok_or("byhand")?, &app] {
        let path = CString::new(place.as_os_str().as_bytes()).map_err(|_| "byhand")?;
        // Safe, because access only reads this text.
        if unsafe { libc::access(path.as_ptr(), libc::W_OK) } != 0 {
            // Opened straight from the downloaded file, the app lies where nobody can write.
            return Err(if io::Error::last_os_error().raw_os_error() == Some(libc::EROFS) { "move" } else { "byhand" });
        }
    }
    Ok(())
}
#[cfg(not(target_os = "macos"))]
fn place() -> Result<(), &'static str> {
    Err("byhand")
}

/// The entry in a menu, or the button in the app's own window.
pub fn go(app: &AppHandle) {
    let shown = shown(app);
    match shown.state {
        "ready" if shown.working => {}
        "ready" => {
            app.state::<Updates>().with(|i| i.asked = Some(Instant::now()));
            bar::leave(app);
        }
        _ => shell::show_updates(app),
    }
}

pub fn choose(app: &AppHandle, by_itself: bool) {
    let shell = app.state::<shell::Shell>();
    shell.settings(|s| s.updates = Some(by_itself));
    shell.save();
    changed(app);
}

/// Something about the update or the agents is different now.
pub fn changed(app: &AppHandle) {
    let shown = shown(app);
    if QUIET && let Ok(folder) = app.path().app_config_dir() {
        let _ = std::fs::write(folder.join("state"), shown.state); // for the tests
    }
    crate::show_update(app, line(&shown));
    bar::show(app, &app.state::<Computer>().shown());
    shell::updates_changed(app, shown);
}

/// The system asks whether the app may quit. `yes` is the answer.
#[cfg(target_os = "macos")]
pub fn leaving(app: &AppHandle, yes: bool, computer_ends: bool) {
    let Some(updates) = app.try_state::<Updates>() else { return };
    updates.with(|i| {
        let asked = i.asked.take().is_some_and(|since| since.elapsed() < Duration::from_secs(5));
        (i.restart, i.computer_ends) = (yes && asked, computer_ends);
    });
}

/// The app is about to end. This is the only place where an update is installed, and only after the person has clicked
/// on "Restart". Quitting as usual changes nothing. `alone` means that the runner has
/// ended and no agent works, for sure. When the computer shuts down, the time could be too short.
pub fn finish(app: &AppHandle, alone: bool) {
    let Some(updates) = app.try_state::<Updates>() else { return };
    let (ready, restart, computer_ends) = updates.with(|i| (i.ready.take(), i.restart, i.computer_ends));
    let bundle = bundle();
    if let Some((update, bytes)) = ready.filter(|_| restart && alone && !computer_ends && place().is_ok()) {
        // Checks the signature once more, unpacks the app beside the old one, and swaps the two in one step.
        if let Err(e) = update.install(bytes) {
            eprintln!("the update wasn't installed: {e}");
            // Otherwise, somebody could click on "Restart" again and again.
            let shell = app.state::<shell::Shell>();
            shell.settings(|s| s.stuck = Some(update.version));
            shell.save();
        }
    }
    if let Some(bundle) = bundle.filter(|_| restart) {
        let how: &[&str] = if QUIET { &["-n", "-g"] } else { &["-n"] };
        if let Err(e) = std::process::Command::new("/usr/bin/open").args(how).arg(bundle).status() {
            eprintln!("the app didn't open again: {e}");
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn the_menus_offer_only_what_is_possible() {
        let with = |state, version: &str, working| line(&Shown { state, version: version.into(), working, ..Default::default() });
        assert_eq!(with("ready", "0.2.0", false), Some(("Restart to update to 0.2.0".into(), true)));
        assert_eq!(with("ready", "0.2.0", true), Some(("Updates when the agent has finished".into(), false)));
        assert_eq!(with("byhand", "0.2.0", true), Some(("Version 0.2.0 is there…".into(), true)));
        for state in ["off", "idle", "looking", "newest", "nonews", "unreachable", "refused"] {
            assert_eq!(with(state, "", false), None);
        }
    }

    #[test]
    fn a_build_without_a_key_has_no_updates() {
        let file = channel::of(include_str!("../update-key.pub"), include_str!("../update-key-beta.pub"), include_str!("../update-key-canary.pub"), "");
        assert_eq!(KEY.is_some(), file.lines().any(|line| !line.starts_with('#') && !line.trim().is_empty()));
        assert!(ADDRESS.starts_with("https://workngn.ai/") && PAGE.starts_with("https://workngn.ai/"));
    }

    /// Made once with sign-channel.mjs and a key that was thrown away. It signs betas and canaries without the tool of
    /// Tauri, so its form has to be the one that this app reads.
    #[test]
    fn a_signature_of_our_own_program_is_understood() {
        const OPEN: &str = "dW50cnVzdGVkIGNvbW1lbnQ6IG1pbmlzaWduIHB1YmxpYyBrZXk6IEFEREVGOEE0QTVFQjkyNDMKUldSRGt1dWxwUGplcmNWUmt5M0FvNGljMzYva252TVV6TVdOYUZ4OVdjU1c4OHZoSnYrR1ZJd2kK";
        const NEWS: &str = "dW50cnVzdGVkIGNvbW1lbnQ6IHNpZ25hdHVyZSBvZiBXb3JrbmduLUNhbmFyeS0wLjEuMC1jYW5hcnkuODEyLW5ld3MtbWFjb3MxNC4wClJVUkRrdXVscFBqZXJYKzFOU1RlVExIaHJkcWdNbXozSmh5Y2ZBOEpvWStFa2ZCMGxjS3l1NlI1ZU0zMXUrSWlHL3pKdGdydVdmRiswVkx5VUNmeVZlekUzbWNVOVhXUURBMD0KdHJ1c3RlZCBjb21tZW50OiB0aW1lc3RhbXA6MTc5ODI0Njc0NQlmaWxlOldvcmtuZ24tQ2FuYXJ5LTAuMS4wLWNhbmFyeS44MTItbmV3cy1tYWNvczE0LjAJdmVyc2lvbjowLjEuMC1jYW5hcnkuODEyCmRpcEhXWHJiT2Q5QnFnWjk5NXJtWnN2UDFOWWVTS214VkF1UlZiQTRRbm9EQUVoVTRhb0t4QjBwZ2VwSlpWRnU5Y2h5d1lOa3dkMnMvM0g3WW53Q0RBPT0K";
        let (signature, file) = signed(NEWS).unwrap();
        assert_eq!(file, "Workngn-Canary-0.1.0-canary.812-news-macos14.0");
        assert!(signature.trusted_comment().split('\t').any(|part| part == "version:0.1.0-canary.812"));
        let key = PublicKey::decode(&String::from_utf8(STANDARD.decode(OPEN).unwrap()).unwrap()).unwrap();
        assert!(key.verify(file.as_bytes(), &signature, false).is_ok());
        assert!(key.verify(b"Workngn-Canary-0.1.0-canary.813-news-macos14.0", &signature, false).is_err());
    }
}
