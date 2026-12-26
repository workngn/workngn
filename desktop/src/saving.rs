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
/// How long the server may take until it begins to send. After that, the person hears that it failed.
const PATIENCE: Duration = Duration::from_secs(120);

struct Save {
    window: String,
    address: Url,
    /// Where it lies until it is complete.
    half: PathBuf,
    to: PathBuf,
    /// The person was asked about replacing the file that is there.
    replace: bool,
    since: Instant,
    begun: bool,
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
    fn begin(&mut self, number: u32, address: &Url, now: Instant) -> Option<PathBuf> {
        let save = self.saves.get_mut(&number)?;
        let right = !save.begun && save.address == *address && now.duration_since(save.since) < PATIENCE;
        save.begun |= right;
        right.then(|| save.half.clone())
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
}

/// The question's window is open as long as this exists.
struct Open(AppHandle);
impl Drop for Open {
    fn drop(&mut self) {
        self.0.state::<Saves>().with(|i| i.asking = false);
    }
}

/// Splits an address into the one of the file and the number of the yes.
fn number(address: &Url, mark: &str) -> (Url, Option<u32>) {
    let number = address.fragment().and_then(|text| text.strip_prefix(mark)?.parse().ok());
    let mut file = address.clone();
    file.set_fragment(None);
    (file, number)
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
            if let (_, Some(refused)) = number(&url, NOT) {
                if app.state::<Saves>().with(|i| i.give_up(refused)) {
                    sorry(app, window);
                }
                return false;
            }
            let (file, number) = number(&url, MARK);
            if address::way(&file, server) != Way::Stay {
                return false;
            }
            if let Some(number) = number {
                let half = app.state::<Saves>().with(|i| i.begin(number, &file, Instant::now()));
                let Some(half) = half else { return false };
                *destination = half;
                return true;
            }
            ask(app, window, server, file, name(destination));
            false
        }
        DownloadEvent::Finished { url, success, .. } => {
            let (file, number) = number(&url, MARK);
            if let Some(save) = number.and_then(|number| app.state::<Saves>().with(|i| i.end(number, &file, success))) {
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
            let own = shown.clone();
            let opened = picker::save(&shown, &message, &name, move |to| {
                if wanted(&open.0, own.label(), &file, to.into()).is_none() {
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
fn wanted(app: &AppHandle, window: &str, file: &Url, to: PathBuf) -> Option<()> {
    let folder = folder(app)?;
    fs::create_dir_all(&folder).ok()?;
    let replace = to.symlink_metadata().is_ok();
    let number = app.state::<Saves>().with(|i| {
        i.count += 1;
        let half = folder.join(i.count.to_string());
        let save = Save { window: window.into(), address: file.clone(), half, to, replace, since: Instant::now(), begun: false };
        i.saves.insert(i.count, save);
        i.count
    });
    let with = |mark: &str| {
        let mut marked = file.clone();
        marked.set_fragment(Some(&format!("{mark}{number}")));
        click(&marked)
    };
    // Only the beginning of the answer counts, so it stops there. Without an answer, the file itself shows what is wrong.
    let look = format!(
        "{{ const stop = new AbortController(); fetch({}, {{ signal: stop.signal, cache: 'no-store' }}).then((r) => {{ stop.abort(); return r.ok; }}, () => true).then((there) => {{ if (there) {{ {} }} else {{ {} }} }}); }}",
        serde_json::Value::from(file.as_str()), with(MARK), with(NOT),
    );
    run(app, window, look);
    let (app, window) = (app.clone(), window.to_owned());
    thread::spawn(move || {
        thread::sleep(PATIENCE);
        if app.state::<Saves>().with(|i| i.give_up(number)) {
            sorry(&app, &window);
        }
    });
    Some(())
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
    let moved = success && warn_later(&save.half) && place(&save.half, &save.to, save.replace).is_ok();
    let _ = fs::remove_file(&save.half);
    if !moved {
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
/// Otherwise, an empty file holds the name first, and only one can create it.
fn place(half: &Path, to: &Path, replace: bool) -> io::Result<()> {
    if !replace {
        fs::File::create_new(to)?;
    }
    let end = match fs::rename(half, to) {
        Err(e) if e.kind() == io::ErrorKind::CrossesDevices => from_other_disk(half, to),
        end => end,
    };
    if end.is_err() && !replace {
        let _ = fs::remove_file(to);
    }
    end
}

/// Copies it beside the chosen place first, so that a full disk can't cost the file from before. The copy keeps
/// the mark.
fn from_other_disk(half: &Path, to: &Path) -> io::Result<()> {
    let now = SystemTime::UNIX_EPOCH.elapsed().unwrap_or_default().as_nanos();
    let beside = to.with_file_name(format!(".workngn-{}-{now}", std::process::id()));
    let end = fs::copy(half, &beside).and_then(|_| fs::rename(&beside, to));
    if end.is_err() {
        let _ = fs::remove_file(&beside);
    }
    end
}

fn folder(app: &AppHandle) -> Option<PathBuf> {
    Some(app.path().app_cache_dir().ok()?.join("downloads"))
}

/// Removes what an app before this one left there, for example when somebody quit in the middle.
pub fn clean(app: &AppHandle) {
    if let Some(folder) = folder(app) {
        let _ = fs::remove_dir_all(folder);
    }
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
        let save = |since| Save { window: "w".into(), address: file.clone(), half: "/half".into(), to: "/to".into(), replace: false, since, begun: false };
        inside.saves.insert(1, save(now));
        inside.saves.insert(2, save(now));
        assert!(inside.end(1, &file, true).is_none(), "it hasn't begun");
        assert_eq!(inside.begin(3, &file, now), None);
        assert_eq!(inside.begin(1, &url("https://chat.example.com/b"), now), None);
        assert_eq!(inside.begin(1, &file, now), Some("/half".into()));
        assert_eq!(inside.begin(1, &file, now), None);
        assert_eq!(inside.begin(2, &file, now + PATIENCE), None);
        assert!(!inside.give_up(1) && inside.give_up(2) && !inside.give_up(2));
        assert!(inside.end(1, &file, true).is_some() && inside.end(1, &file, true).is_none());
        inside.saves.insert(4, save(now));
        assert!(inside.end(4, &url("https://chat.example.com/b"), false).is_none());
        assert!(inside.end(4, &file, false).is_some(), "the person must hear that it failed");
        assert_eq!(number(&url("https://chat.example.com/a?b#workngn-save-12"), MARK), (url("https://chat.example.com/a?b"), Some(12)));
        assert_eq!(number(&url("https://chat.example.com/a#c"), MARK).1, None);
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
        tool(&["detach", "-force", disk_text]);
        fs::remove_dir_all(folder).unwrap();
        assert!(full.is_err() && new.is_err());
        assert_eq!((kept.unwrap().as_str(), names, fits.unwrap().as_str()), ("older", vec![std::ffi::OsString::from("a.txt")], "new"));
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
