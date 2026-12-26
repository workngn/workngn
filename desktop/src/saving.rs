//! Files that a page offers, such as one in a message. The person decides about each one, in the system's own
//! window. The web engine wants an answer at once, so the app refuses the first request, asks, and after a yes
//! fetches the same file again. It comes to the chosen place only when all of it is there.
use crate::{
    address::{self, Way},
    computer::cut,
    picker,
};
use std::{
    collections::HashMap,
    fs, io,
    path::{Path, PathBuf},
    sync::Mutex,
    thread,
    time::{Duration, Instant, SystemTime},
};
use tauri::{AppHandle, Manager, Url, webview::DownloadEvent};

/// Behind the address of a file that the person wants. The server never sees this part.
const MARK: &str = "workngn-save-";
/// The same, if the server answers with an error. Otherwise its error page would become the file.
const NOT: &str = "workngn-not-";
const MINUTE: Duration = Duration::from_secs(60);
/// How long nothing may arrive, before the first piece and between two. After that, the person hears that it failed.
const PATIENCE: Duration = Duration::from_secs(if option_env!("WORKNGN_TEST_FOLDER").is_some() { 24 } else { 120 });
/// How often the app looks whether more has arrived.
const LOOKS: u32 = 24;
/// What a file is called while it's copied to another disk. A note in our own folder has the same name.
const BESIDE: &str = ".workngn-";

/// What the page's web engine saw right before it fetches the file.
#[derive(Debug, PartialEq)]
struct Seen {
    number: u32,
    /// How large the file is, if the server says so and the content can't change.
    size: Option<u64>,
    /// The server names the file. Then an answer with another name is something else, such as an error page.
    named: bool,
}

struct Save {
    window: String,
    address: Url,
    /// What the server called it when the person was asked.
    name: String,
    size: Option<u64>,
    /// Where it lies until it is complete.
    half: PathBuf,
    to: PathBuf,
    /// The person was asked about replacing the file that is there.
    replace: bool,
    since: Instant,
    begun: bool,
    /// The person has heard that it failed. If more arrives, it's only deleted.
    over: bool,
}

#[derive(Default)]
struct Inside {
    count: u32,
    /// The question is on the screen. There is never a second one.
    asking: bool,
    asked: Vec<Instant>,
    saves: HashMap<u32, Save>,
}

#[derive(Default)]
pub struct Saves(Mutex<Inside>);

impl Saves {
    fn with<T>(&self, change: impl FnOnce(&mut Inside) -> T) -> T {
        change(&mut self.0.lock().unwrap_or_else(|broken| broken.into_inner()))
    }
}

impl Inside {
    /// At most five questions in a minute, whatever a page offers.
    fn may_ask(&mut self, now: Instant) -> bool {
        self.asked.retain(|then| now.duration_since(*then) < MINUTE);
        let free = !self.asking && self.asked.len() < 5;
        if free {
            self.asked.push(now);
            self.asking = true;
        }
        free
    }

    /// Where a file goes that the person said yes to. A yes counts once, for this address, and not for long.
    fn begin(&mut self, seen: &Seen, address: &Url, now: Instant) -> Option<PathBuf> {
        let save = self.saves.get_mut(&seen.number)?;
        let right = !save.begun && save.address == *address && now.duration_since(save.since) < PATIENCE;
        if right {
            (save.begun, save.size) = (true, seen.size);
        }
        right.then(|| save.half.clone())
    }

    /// Whether the server now sends something else than it offered.
    fn other(&self, seen: &Seen, address: &Url, name: &str) -> bool {
        seen.named && self.saves.get(&seen.number).is_some_and(|save| save.address == *address && save.name != name)
    }

    /// It can fail before it begins, for example without a connection. It can't succeed then.
    fn end(&mut self, number: u32, address: &Url, success: bool) -> Option<Save> {
        let save = self.saves.get(&number)?;
        if save.address == *address && (save.begun || !success) { self.saves.remove(&number) } else { None }
    }

    /// Gives up on a file that the server refuses, or still hasn't begun to send.
    fn give_up(&mut self, number: u32) -> bool {
        let waits = self.saves.get(&number).is_some_and(|save| !save.begun);
        if waits {
            self.saves.remove(&number);
        }
        waits
    }

    /// Gives up on a file that has stopped arriving, too. Nobody can stop the web engine, so the app remembers it.
    fn stop(&mut self, number: u32) -> bool {
        if self.give_up(number) {
            return true;
        }
        let runs = self.saves.get_mut(&number).filter(|save| !save.over);
        runs.map(|save| save.over = true).is_some()
    }

    /// Whether the file still comes, and has begun to.
    fn comes(&self, number: u32) -> Option<bool> {
        self.saves.get(&number).filter(|save| !save.over).map(|save| save.begun)
    }
}

/// The question's window is open as long as this exists.
struct Open(AppHandle);
impl Drop for Open {
    fn drop(&mut self) {
        self.0.state::<Saves>().with(|i| i.asking = false);
    }
}

/// Splits an address into the one of the file, and the number of the yes with what was seen, such as `3-1200-1`.
fn split(address: &Url, mark: &str) -> (Url, Option<Seen>) {
    let seen = address.fragment().and_then(|text| {
        let mut parts = text.strip_prefix(mark)?.split('-');
        let number = parts.next()?.parse().ok()?;
        Some(Seen { number, size: parts.next().and_then(|size| size.parse().ok()), named: parts.next() == Some("1") })
    });
    let mut file = address.clone();
    file.set_fragment(None);
    (file, seen)
}

/// Signs that look like nothing or like a space. They could push the end of a name out of sight.
fn empty(c: char) -> bool {
    c.is_whitespace()
        || matches!(c, '\u{34f}' | '\u{115f}' | '\u{1160}' | '\u{17b4}' | '\u{17b5}' | '\u{180b}'..='\u{180f}' | '\u{2800}' | '\u{3164}')
        || matches!(c, '\u{fe00}'..='\u{fe0f}' | '\u{ffa0}' | '\u{e0000}'..='\u{e0fff}')
}

/// A name that others chose, without hidden signs and folders.
fn name(suggested: &Path) -> String {
    let name = suggested.file_name().and_then(|name| name.to_str()).unwrap_or_default();
    let name: String = cut(name, 200).chars().map(|c| if matches!(c, '/' | ':' | '\\' | '\u{fffd}') || cfg!(target_os = "windows") && matches!(c, '<' | '>' | '"' | '|' | '?' | '*') { '_' } else { c }).collect();
    let name = name.split(empty).filter(|part| !part.is_empty()).collect::<Vec<_>>().join(" ");
    let name = name.trim_start_matches(['.', ' ']);
    if name.is_empty() { "file".into() } else { name.into() }
}

/// The window shows only the beginning of a long name, so the question says how it ends.
fn question(server: &str, name: &str) -> String {
    let end = Path::new(name).extension().and_then(|end| end.to_str()).filter(|end| end.len() < 20);
    let kind = end.map(|end| format!(".{end} ")).unwrap_or_default();
    format!("{server} offers this {kind}file. Save only what you expect.")
}

/// The web engine asks whether it may save something, or says how that ended.
pub fn happens(app: &AppHandle, window: &str, server: &Url, event: DownloadEvent) -> bool {
    match event {
        DownloadEvent::Requested { url, destination } => {
            if let (_, Some(refused)) = split(&url, NOT) {
                if app.state::<Saves>().with(|i| i.give_up(refused.number)) {
                    sorry(app, window);
                }
                return false;
            }
            let (file, seen) = split(&url, MARK);
            if address::way(&file, server) != Way::Stay {
                return false;
            }
            if let Some(seen) = seen {
                let name = name(destination);
                if app.state::<Saves>().with(|i| i.other(&seen, &file, &name) && i.give_up(seen.number)) {
                    sorry(app, window);
                    return false;
                }
                let half = app.state::<Saves>().with(|i| i.begin(&seen, &file, Instant::now()));
                let Some(half) = half else { return false };
                *destination = half;
                return true;
            }
            ask(app, window, server, file, name(destination));
            false
        }
        DownloadEvent::Finished { url, success, .. } => {
            let (file, seen) = split(&url, MARK);
            if let Some(save) = seen.and_then(|seen| app.state::<Saves>().with(|i| i.end(seen.number, &file, success))) {
                let app = app.clone();
                thread::spawn(move || finish(&app, &save, success));
            }
            false
        }
        _ => false,
    }
}

/// In the background, because the web engine still waits for its answer.
fn ask(app: &AppHandle, window: &str, server: &Url, file: Url, name: String) {
    let (app, window) = (app.clone(), window.to_owned());
    let message = question(server.host_str().unwrap_or_default(), &name);
    thread::spawn(move || {
        let Some(shown) = app.get_webview_window(&window).filter(|shown| shown.is_visible().unwrap_or(false)) else { return };
        if !app.state::<Saves>().with(|i| i.may_ask(Instant::now())) {
            return;
        }
        let open = Open(app.clone());
        let _ = app.run_on_main_thread(move || {
            let (own, offered) = (shown.clone(), name.clone());
            let opened = picker::save(&shown, &message, &name, move |to| {
                if wanted(&open.0, own.label(), &file, offered, to.into()).is_none() {
                    failed(&own);
                }
            });
            if opened.is_none() {
                failed(&shown);
            }
        });
    });
}

/// The person said yes, so the file is fetched under a number of its own.
fn wanted(app: &AppHandle, window: &str, file: &Url, name: String, to: PathBuf) -> Option<()> {
    let folder = folder(app)?;
    fs::create_dir_all(&folder).ok()?;
    let replace = to.symlink_metadata().is_ok();
    let (number, half) = app.state::<Saves>().with(|i| {
        i.count += 1;
        let half = folder.join(i.count.to_string());
        let save = Save { window: window.into(), address: file.clone(), name, size: None, half: half.clone(), to, replace, since: Instant::now(), begun: false, over: false };
        i.saves.insert(i.count, save);
        (i.count, half)
    });
    let with = |mark: &str| {
        let mut marked = file.clone();
        marked.set_fragment(Some(&format!("{mark}{number}")));
        serde_json::Value::from(marked.as_str())
    };
    // Without an answer, the file itself shows what is wrong. If one comes after all, it needs the file's name.
    // Only the beginning of the answer counts, so it stops there. The size counts only for a content that never
    // changes, which is what an ETag stands for, and only if nobody packs it on the way.
    let look = format!(
        "{{ const stop = new AbortController();
        const save = (href) => Object.assign(document.createElement('a'), {{ href, download: '' }}).click();
        fetch({}, {{ signal: stop.signal, cache: 'no-store' }}).then((r) => {{
            stop.abort();
            if (!r.ok) return save({});
            const size = r.headers.get('ETag') && !r.headers.get('Content-Encoding') && r.headers.get('Content-Length');
            const named = /filename/i.test(r.headers.get('Content-Disposition') ?? '');
            save({} + `-${{size || ''}}-${{named ? 1 : 0}}`);
        }}, () => save({} + '--1')); }}",
        serde_json::Value::from(file.as_str()),
        with(NOT),
        with(MARK),
        with(MARK),
    );
    run(app, window, look);
    let (app, window) = (app.clone(), window.to_owned());
    thread::spawn(move || {
        let (mut before, mut quiet) = ((false, 0), 0);
        while quiet < LOOKS {
            thread::sleep(PATIENCE / LOOKS); // not a clock, which could go on while the computer sleeps
            let Some(begun) = app.state::<Saves>().with(|i| i.comes(number)) else { return };
            let now = (begun, halves(&half).iter().filter_map(|part| Some(fs::metadata(part).ok()?.len())).sum::<u64>());
            quiet = if now == before { quiet + 1 } else { 0 };
            before = now;
        }
        if app.state::<Saves>().with(|i| i.stop(number)) {
            remove(&half);
            sorry(&app, &window);
        }
    });
    Some(())
}

/// The files that the web engine writes until this one is complete. On Linux and Windows, they have names of their own
/// for a while, such as `1.wkdownload` or `Unconfirmed 123.crdownload`.
fn halves(half: &Path) -> Vec<PathBuf> {
    let (Some(own), Some(folder)) = (half.file_name().and_then(|name| name.to_str()), half.parent()) else { return vec![] };
    let ours = |name: &str| name == own || name.strip_prefix(own).is_some_and(|rest| rest.starts_with('.')) || name.starts_with("Unconfirmed ");
    fs::read_dir(folder).into_iter().flatten().flatten().filter(|one| one.file_name().to_str().is_some_and(ours)).map(|one| one.path()).collect()
}

/// Deletes what has arrived of one file, but not an unnamed one, which can belong to another.
fn remove(half: &Path) {
    for part in halves(half).iter().filter(|part| part.file_stem() == half.file_name()) {
        let _ = fs::remove_file(part);
    }
}

/// Lets the page's web engine fetch a file, because only that has the person's sign-in. The page could do the
/// same, so it gets nothing new.
pub fn fetch(app: &AppHandle, window: &str, file: Url) {
    run(app, window, click(&file));
}

fn click(file: &Url) -> String {
    let file = serde_json::Value::from(file.as_str());
    format!("Object.assign(document.createElement('a'), {{ href: {file}, download: '' }}).click();")
}

fn run(app: &AppHandle, window: &str, script: String) {
    let (app, window) = (app.clone(), window.to_owned());
    thread::spawn(move || {
        if let Some(window) = app.get_webview_window(&window) {
            let _ = window.eval(script);
        }
    });
}

fn finish(app: &AppHandle, save: &Save, success: bool) {
    let whole = || save.size.is_none_or(|size| fs::metadata(&save.half).is_ok_and(|half| half.len() == size));
    let moved = success && !save.over && whole() && warn_later(&save.half) && place(&save.half, &save.to, save.replace).is_ok();
    remove(&save.half);
    if !moved && !save.over {
        sorry(app, &save.window);
    }
}

fn sorry(app: &AppHandle, window: &str) {
    if let Some(window) = app.get_webview_window(window) {
        let _ = app.run_on_main_thread(move || failed(&window));
    }
}

fn failed(window: &tauri::WebviewWindow) {
    picker::say(window, "The file wasn't saved", "The server didn't send all of it, there is no space or right to write there, or another file has just taken this name. Try again.");
}

/// Marks the file as one from the internet. The Mac and Windows then ask before they open a program.
fn warn_later(file: &Path) -> bool {
    #[cfg(target_os = "macos")]
    {
        let now = SystemTime::now().duration_since(SystemTime::UNIX_EPOCH).map_or(0, |time| time.as_secs());
        let mark = format!("0081;{now:x};Workngn;");
        std::process::Command::new("/usr/bin/xattr").args(["-w", "com.apple.quarantine", &mark]).arg(file).status().is_ok_and(|end| end.success())
    }
    // Windows keeps it beside the file, under a second name. A disk that can't hold it loses it there.
    #[cfg(target_os = "windows")]
    {
        let mut mark = file.as_os_str().to_owned();
        mark.push(":Zone.Identifier");
        fs::write(mark, "[ZoneTransfer]\r\nZoneId=3\r\n").is_ok()
    }
    // Linux has no such mark. A saved file is never a program there, until the person makes it one.
    #[cfg(target_os = "linux")]
    {
        let _ = file;
        true
    }
}

/// Puts the whole file where the person wants it. It takes the place of another file only if they were asked.
fn place(half: &Path, to: &Path, replace: bool) -> io::Result<()> {
    let put = |from: &Path| if replace { fs::rename(from, to) } else { move_new(from, to) };
    match put(half) {
        Err(e) if e.kind() == io::ErrorKind::CrossesDevices => {
            let copy = Beside::copy(half, to)?;
            put(&copy.file)
        }
        end => end,
    }
}

/// A copy beside the chosen place. Only a whole one moves there, so a full disk can't cost the file from before. It
/// keeps the mark. A note says where it is, for the next start of the app if this one ends in the middle.
struct Beside {
    file: PathBuf,
    note: PathBuf,
}

impl Beside {
    fn copy(half: &Path, to: &Path) -> io::Result<Beside> {
        let now = SystemTime::UNIX_EPOCH.elapsed().unwrap_or_default().as_nanos();
        let name = format!("{BESIDE}{}-{now}", std::process::id());
        let copy = Beside { file: to.with_file_name(&name), note: half.with_file_name(&name) };
        fs::write(&copy.note, copy.file.to_str().ok_or(io::ErrorKind::InvalidFilename)?)?;
        fs::copy(half, &copy.file)?;
        Ok(copy)
    }
}

/// Whether it has moved or not, nothing stays here.
impl Drop for Beside {
    fn drop(&mut self) {
        let _ = fs::remove_file(&self.file);
        let _ = fs::remove_file(&self.note);
    }
}

/// Moves a file to a name that is free, in one step. If somebody has taken the name, theirs stays.
fn move_new(from: &Path, to: &Path) -> io::Result<()> {
    match move_free(from, to) {
        Err(e) if !matches!(e.kind(), io::ErrorKind::AlreadyExists | io::ErrorKind::CrossesDevices) => Held::new(to)?.take(from),
        end => end,
    }
}

#[cfg(unix)]
fn move_free(from: &Path, to: &Path) -> io::Result<()> {
    use std::{ffi::CString, os::unix::ffi::OsStrExt};

    let (from, to) = (CString::new(from.as_os_str().as_bytes())?, CString::new(to.as_os_str().as_bytes())?);
    // Safe, because both texts live until it returns.
    #[cfg(target_os = "macos")]
    let end = unsafe { libc::renamex_np(from.as_ptr(), to.as_ptr(), libc::RENAME_EXCL) };
    #[cfg(target_os = "linux")]
    let end = unsafe { libc::renameat2(libc::AT_FDCWD, from.as_ptr(), libc::AT_FDCWD, to.as_ptr(), libc::RENAME_NOREPLACE) };
    if end == 0 { Ok(()) } else { Err(io::Error::last_os_error()) }
}

#[cfg(target_os = "windows")]
fn move_free(from: &Path, to: &Path) -> io::Result<()> {
    use ::windows::{Win32::Storage::FileSystem::{MOVE_FILE_FLAGS, MoveFileExW}, core::HSTRING};

    // Safe, because both texts live until it returns. Without a flag, it replaces nothing.
    unsafe { MoveFileExW(&HSTRING::from(from), &HSTRING::from(to), MOVE_FILE_FLAGS(0)) }.map_err(|_| io::Error::last_os_error())
}

/// Some disks, such as most USB sticks, can't move a file only to a free name. There, an empty file holds the name for
/// the moment before the move. Only one can create it, and only as long as it is still that one does it give way.
struct Held {
    name: PathBuf,
    own: fs::Metadata,
}

impl Held {
    fn new(name: &Path) -> io::Result<Held> {
        let own = fs::File::create_new(name)?.metadata()?;
        Ok(Held { name: name.into(), own })
    }

    fn ours(&self) -> bool {
        #[cfg(unix)]
        let same = |now: &fs::Metadata| {
            use std::os::unix::fs::MetadataExt;
            (now.dev(), now.ino()) == (self.own.dev(), self.own.ino())
        };
        #[cfg(not(unix))]
        let same = |now: &fs::Metadata| now.created().ok() == self.own.created().ok();
        self.name.symlink_metadata().is_ok_and(|now| now.is_file() && now.len() == 0 && same(&now))
    }

    fn take(self, from: &Path) -> io::Result<()> {
        if !self.ours() {
            return Err(io::ErrorKind::AlreadyExists.into());
        }
        let end = fs::rename(from, &self.name);
        if end.is_err() && self.ours() {
            let _ = fs::remove_file(&self.name);
        }
        end
    }
}

fn folder(app: &AppHandle) -> Option<PathBuf> {
    Some(app.path().app_cache_dir().ok()?.join("downloads"))
}

/// Removes what an app before this one left, for example when somebody quit in the middle.
pub fn clean(app: &AppHandle) {
    if let Some(folder) = folder(app) {
        let notes = clean_own(&folder);
        // Elsewhere, because a disk in the network can take long to answer.
        thread::spawn(move || notes.iter().for_each(|note| clean_beside(note)));
    }
}

/// Empties the app's own folder, except for the notes about copies on other disks.
fn clean_own(folder: &Path) -> Vec<PathBuf> {
    let (notes, halves): (Vec<_>, Vec<_>) =
        fs::read_dir(folder).into_iter().flatten().flatten().map(|one| one.path()).partition(|path| path.file_name().and_then(|name| name.to_str()).is_some_and(|name| name.starts_with(BESIDE)));
    for half in halves {
        let _ = fs::remove_file(half);
    }
    notes
}

/// Removes the copy that a note is about, and nothing else. If its folder isn't there, such as on a disk that isn't
/// connected now, the note waits for another start.
fn clean_beside(note: &Path) {
    let file = PathBuf::from(fs::read_to_string(note).unwrap_or_default());
    let ours = file.is_absolute() && file.file_name() == note.file_name();
    if ours && !file.parent().is_some_and(Path::is_dir) {
        return;
    }
    if ours && file.symlink_metadata().is_ok_and(|now| now.is_file()) && fs::remove_file(&file).is_err() {
        return;
    }
    let _ = fs::remove_file(note);
}

#[cfg(test)]
mod tests {
    use super::*;

    fn url(text: &str) -> Url {
        Url::parse(text).unwrap()
    }

    #[test]
    fn a_yes_counts_once_and_only_for_its_file() {
        let (now, file) = (Instant::now(), url("https://chat.example.com/a"));
        let mut inside = Inside::default();
        let save = |since| Save { window: "w".into(), address: file.clone(), name: "a.txt".into(), size: None, half: "/half".into(), to: "/to".into(), replace: false, since, begun: false, over: false };
        let seen = |number| Seen { number, size: Some(7), named: true };
        inside.saves.insert(1, save(now));
        inside.saves.insert(2, save(now));
        assert!(inside.end(1, &file, true).is_none(), "it hasn't begun");
        assert_eq!(inside.begin(&seen(3), &file, now), None);
        assert_eq!(inside.begin(&seen(1), &url("https://chat.example.com/b"), now), None);
        assert_eq!(inside.begin(&seen(1), &file, now), Some("/half".into()));
        assert_eq!(inside.begin(&seen(1), &file, now), None);
        assert_eq!(inside.begin(&seen(2), &file, now + PATIENCE), None);
        assert!(!inside.give_up(1) && inside.give_up(2) && !inside.give_up(2));
        assert!(inside.end(1, &file, true).is_some() && inside.end(1, &file, true).is_none());
        inside.saves.insert(4, save(now));
        assert!(inside.end(4, &url("https://chat.example.com/b"), false).is_none());
        assert!(inside.end(4, &file, false).is_some(), "the person must hear that it failed");
        assert_eq!(split(&url("https://chat.example.com/a?b#workngn-save-12-7-1"), MARK), (url("https://chat.example.com/a?b"), Some(seen(12))));
        assert_eq!(split(&url("https://chat.example.com/a#workngn-save-12--0"), MARK).1, Some(Seen { number: 12, size: None, named: false }));
        assert_eq!(split(&url("https://chat.example.com/a#c"), MARK).1, None);
    }

    #[test]
    fn a_file_that_stands_still_is_given_up_once() {
        let (now, file) = (Instant::now(), url("https://chat.example.com/a"));
        let mut inside = Inside::default();
        for number in [1, 2] {
            inside.saves.insert(number, Save { window: "w".into(), address: file.clone(), name: "a.txt".into(), size: None, half: "/half".into(), to: "/to".into(), replace: false, since: now, begun: false, over: false });
        }
        let seen = Seen { number: 1, size: None, named: true };
        assert!(inside.other(&seen, &file, "a.json") && !inside.other(&seen, &file, "a.txt") && !inside.other(&Seen { named: false, ..seen }, &file, "a.json"));
        inside.begin(&Seen { number: 1, size: None, named: true }, &file, now).unwrap();
        assert_eq!((inside.comes(1), inside.comes(2)), (Some(true), Some(false)));
        assert!(inside.stop(1) && !inside.stop(1) && inside.stop(2) && inside.comes(1).is_none());
        assert!(inside.end(1, &file, true).is_some_and(|save| save.over), "what arrives later is only deleted");
    }

    #[test]
    fn asks_one_after_the_other_and_not_without_end() {
        let (now, mut inside) = (Instant::now(), Inside::default());
        for _ in 0..5 {
            assert!(inside.may_ask(now) && !inside.may_ask(now));
            inside.asking = false;
        }
        assert!(!inside.may_ask(now) && inside.may_ask(now + MINUTE));
    }

    #[test]
    fn names_are_plain() {
        for (from, to) in [("/x/notes.txt", "notes.txt"), ("/x/.profile", "profile"), ("/x/a\u{202e}txt.command", "a_txt.command"), ("/x/a:b", "a_b"), ("/", "file"), ("/x/...", "file"),
            ("/x/invoice.pdf          .command", "invoice.pdf .command"), ("/x/a\u{3164}\u{2800} \u{fe0f}\u{e0041}b.txt", "a b.txt"), ("/x/\u{3164}.a", "a")] {
            assert_eq!(name(Path::new(from)), to);
        }
        assert_eq!(question("a.example", "x.pdf .command"), "a.example offers this .command file. Save only what you expect.");
        assert_eq!(question("a.example", "x"), "a.example offers this file. Save only what you expect.");
    }

    #[test]
    #[cfg(target_os = "macos")]
    fn a_full_disk_keeps_the_file_from_before() {
        let folder = std::env::temp_dir().join(format!("workngn-disk-{}", std::process::id()));
        fs::create_dir_all(&folder).unwrap();
        let (image, disk) = (folder.join("small.dmg"), folder.join("disk"));
        let tool = |words: &[&str]| assert!(std::process::Command::new("hdiutil").args(words).stdout(std::process::Stdio::null()).status().unwrap().success());
        let (image, disk_text) = (image.to_str().unwrap(), disk.to_str().unwrap());
        tool(&["create", "-size", "8m", "-fs", "ExFAT", "-volname", "small", image]);
        tool(&["attach", "-nobrowse", "-mountpoint", disk_text, image]);
        let (half, to) = (folder.join("1"), disk.join("a.txt"));
        fs::write(&to, "older").unwrap();
        fs::write(&half, vec![7; 9_000_000]).unwrap();
        let (full, new) = (place(&half, &to, true), place(&half, &disk.join("b.txt"), false));
        let kept = fs::read_to_string(&to);
        let names: Vec<_> = fs::read_dir(&disk).unwrap().map(|one| one.unwrap().file_name()).filter(|name| name.to_str().is_some_and(|name| name.ends_with(".txt") && !name.starts_with("._") || name.starts_with(".workngn"))).collect();
        fs::write(&half, "new").unwrap();
        let fits = place(&half, &to, true).map(|()| fs::read_to_string(&to).unwrap());
        // This disk can't move a file only to a free name.
        let free = place(&half, &disk.join("c.txt"), false).map(|()| fs::read_to_string(disk.join("c.txt")).unwrap());
        let copy = Beside::copy(&half, &to).unwrap();
        let taken = (move_free(&copy.file, &disk.join("d.txt")).is_err(), move_new(&copy.file, &to).is_err(), fs::read_to_string(&to).unwrap());
        drop(copy);
        // The Mac can still use the disk for a moment. The script tries again, for 30 seconds.
        assert!(std::process::Command::new(concat!(env!("CARGO_MANIFEST_DIR"), "/eject.sh")).arg(&disk).status().unwrap().success());
        fs::remove_dir_all(folder).unwrap();
        assert!(full.is_err() && new.is_err());
        assert_eq!((kept.unwrap().as_str(), names, fits.unwrap().as_str()), ("older", vec![std::ffi::OsString::from("a.txt")], "new"));
        assert_eq!((free.unwrap().as_str(), taken), ("new", (true, true, "new".into())));
    }

    /// A folder of its own for one test.
    fn place_for(test: &str) -> PathBuf {
        let folder = std::env::temp_dir().join(format!("workngn-{test}-{}", std::process::id()));
        fs::create_dir_all(&folder).unwrap();
        folder
    }

    #[test]
    fn a_file_that_somebody_saved_meanwhile_stays() {
        let folder = place_for("meanwhile");
        let (half, to) = (folder.join("1"), folder.join("a.txt"));
        fs::write(&half, "new").unwrap();
        let copy = Beside::copy(&half, &to).unwrap(); // as if it was for another disk
        assert!(!to.exists(), "no empty file holds the name for so long");
        fs::write(&to, "").unwrap(); // even an empty one is theirs
        assert!(move_new(&copy.file, &to).is_err());
        assert_eq!(fs::read_to_string(&to).unwrap(), "");
        drop(copy);
        fs::remove_file(&to).unwrap();
        // On a disk that needs the empty file, it gives way only while it is ours.
        let held = Held::new(&to).unwrap();
        fs::write(folder.join("theirs"), "theirs").unwrap();
        fs::rename(folder.join("theirs"), &to).unwrap();
        assert!(held.take(&half).is_err());
        assert_eq!(fs::read_to_string(&to).unwrap(), "theirs");
        fs::remove_file(&to).unwrap();
        assert!(Held::new(&to).unwrap().take(&folder.join("missing")).is_err() && !to.exists());
        assert!(Held::new(&to).unwrap().take(&half).is_ok());
        assert_eq!(fs::read_to_string(&to).unwrap(), "new");
        assert_eq!(fs::read_dir(&folder).unwrap().count(), 1);
        fs::remove_dir_all(folder).unwrap();
    }

    #[test]
    fn the_next_start_removes_only_what_the_app_left() {
        let (own, there) = (place_for("own"), place_for("there"));
        fs::write(own.join("1"), "half").unwrap();
        let copy = Beside::copy(&own.join("1"), &there.join("a.txt")).unwrap();
        let file = copy.file.clone();
        std::mem::forget(copy); // the app ended in the middle
        fs::write(there.join(".workngn-other"), "theirs").unwrap();
        fs::write(there.join("b.txt"), "theirs").unwrap();
        fs::write(own.join(".workngn-1"), there.join("b.txt").to_str().unwrap()).unwrap(); // no note of ours
        let gone = own.join(".workngn-2"); // on a disk that isn't connected
        fs::write(&gone, there.join("disk/.workngn-2").to_str().unwrap()).unwrap();
        assert!(file.exists());
        clean_own(&own).iter().for_each(|note| clean_beside(note));
        assert!(!file.exists() && there.join(".workngn-other").exists() && there.join("b.txt").exists());
        assert_eq!(fs::read_dir(&own).unwrap().map(|one| one.unwrap().path()).collect::<Vec<_>>(), [gone]);
        fs::remove_dir_all(own).unwrap();
        fs::remove_dir_all(there).unwrap();
    }

    #[test]
    fn a_whole_file_replaces_the_one_before() {
        let folder = std::env::temp_dir().join(format!("workngn-saving-{}", std::process::id()));
        fs::create_dir_all(&folder).unwrap();
        let (half, to) = (folder.join("1"), folder.join("a.txt"));
        fs::write(&to, "older").unwrap();
        fs::write(&half, "new").unwrap();
        assert!(place(&half, &to, false).is_err(), "nobody was asked about replacing it");
        assert_eq!(fs::read_to_string(&to).unwrap(), "older");
        assert!(place(&half, &to, true).is_ok() && !half.exists());
        assert_eq!(fs::read_to_string(&to).unwrap(), "new");
        assert!(place(&half, &folder.join("b.txt"), false).is_err() && !folder.join("b.txt").exists());
        fs::remove_dir_all(folder).unwrap();
    }
}
