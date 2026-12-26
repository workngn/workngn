//! The system's notifications. The page of the server decides what deserves one and writes the text. The app
//! keeps it short and plain, allows only a few, and lets a click open nothing but a page of the same server.
use crate::{
    channel,
    address::{self, Link},
    computer::cut,
    shell,
};
use std::{
    collections::VecDeque,
    sync::Mutex,
    time::{Duration, Instant},
};
use tauri::{AppHandle, Url};

#[derive(Debug, PartialEq)]
pub struct Notice {
    title: String,
    text: String,
    /// A workngn:// link, so that a click is checked again like any other link.
    link: String,
}

impl Notice {
    pub fn read(title: &str, text: &str, page: &str, server: &Url) -> Result<Self, &'static str> {
        let line = |text: &str, most| cut(&text.split_whitespace().collect::<Vec<_>>().join(" "), most);
        let whole = server.as_str().trim_end_matches('/');
        let link = format!("{}{}{page}", channel::LINK, whole.trim_start_matches(server.scheme()));
        // The page must be a path. Something like "@evil.example/w/" would change where the link leads.
        if !page.starts_with("/w/") || !matches!(address::link(&link, server), Link::Page(_)) {
            return Err("This page can't be opened by a notification.");
        }
        let notice = Self { title: line(title, 80), text: line(text, 200), link };
        if notice.title.is_empty() { Err("A notification needs a title.") } else { Ok(notice) }
    }
}

/// At most five in a minute, whatever page asks.
#[derive(Default)]
pub struct Limit(Mutex<VecDeque<Instant>>);

impl Limit {
    pub fn allows(&self, now: Instant) -> bool {
        let mut shown = self.0.lock().unwrap_or_else(|broken| broken.into_inner());
        shown.retain(|then| now.duration_since(*then) < Duration::from_secs(60));
        let free = shown.len() < 5;
        if free {
            shown.push_back(now);
        }
        free
    }
}

/// The tests must not fill anybody's screen, so their build clicks on each notification at once instead of
/// showing it. The real app never has this.
const TEST: bool = option_env!("WORKNGN_TEST_NOTICES").is_some();

pub fn show(app: &AppHandle, notice: Notice) -> Result<(), &'static str> {
    if !TEST {
        #[cfg(target_os = "linux")]
        return linux::system(app, notice);
        #[cfg(not(target_os = "linux"))]
        return system(notice);
    }
    clicked(app, &notice.link);
    Ok(())
}

/// How often everything was cleared. A notification can wait for the person's yes to the system's question. If
/// they sign out meanwhile, it must not appear afterwards.
static CLEARED: Mutex<u64> = Mutex::new(0);

fn cleared() -> std::sync::MutexGuard<'static, u64> {
    CLEARED.lock().unwrap_or_else(|broken| broken.into_inner())
}

/// Takes all notifications off the screen and out of the system's list, because they can hold private messages.
/// Those that are still on their way never appear.
pub fn clear() {
    let mut count = cleared();
    *count += 1;
    #[cfg(target_os = "macos")]
    if !TEST && let Some(center) = mac::center() {
        center.removeAllPendingNotificationRequests();
        center.removeAllDeliveredNotifications();
    }
    #[cfg(target_os = "linux")]
    linux::clear();
    #[cfg(target_os = "windows")]
    if !TEST {
        windows::clear();
    }
}

/// Does it only if nothing was cleared since `before`, and holds back the next clearing until it is done.
fn unless_cleared(before: u64, add: impl FnOnce()) {
    let now = cleared();
    if *now == before {
        add();
    }
}

fn clicked(app: &AppHandle, link: &str) {
    if let Ok(link) = Url::parse(link) {
        let own = app.clone();
        let _ = app.run_on_main_thread(move || shell::follow(&own, &link));
    }
}

#[cfg(target_os = "macos")]
pub use mac::listen;
#[cfg(target_os = "macos")]
use mac::system;

#[cfg(target_os = "linux")]
pub use linux::{explain_missed, listen, work};

#[cfg(target_os = "windows")]
pub use windows::listen;
#[cfg(target_os = "windows")]
use windows::system;

/// Windows knows the app by the name that the installer gave to its entry in the start menu. A click opens the link,
/// also after the app has ended, and that comes back like every other link. See src/windows.rs.
#[cfg(target_os = "windows")]
mod windows {
    use super::*;
    use ::windows::{
        Data::Xml::Dom::XmlDocument,
        UI::Notifications::{NotificationSetting, ToastNotification, ToastNotificationManager},
        core::{HSTRING, Result},
    };
    use std::sync::OnceLock;

    static NAME: OnceLock<HSTRING> = OnceLock::new();

    pub fn listen(app: &AppHandle) {
        let _ = NAME.set(HSTRING::from(&app.config().identifier));
    }

    pub fn clear() {
        if let Some(name) = NAME.get() {
            let _ = ToastNotificationManager::History().and_then(|all| all.ClearWithId(name));
        }
    }

    pub fn system(notice: Notice) -> std::result::Result<(), &'static str> {
        let before = *cleared();
        let mut done = Ok(true);
        unless_cleared(before, || done = show(&notice));
        match done {
            Ok(true) => Ok(()),
            Ok(false) => Err("Notifications are turned off for this app in the system's settings."),
            Err(e) => {
                eprintln!("a notification wasn't shown: {e}");
                Err("The system doesn't show notifications of this app.")
            }
        }
    }

    /// False means that the person has turned them off.
    fn show(notice: &Notice) -> Result<bool> {
        let shower = ToastNotificationManager::CreateToastNotifierWithId(NAME.get().unwrap_or(&HSTRING::new()))?;
        if shower.Setting()? != NotificationSetting::Enabled {
            return Ok(false);
        }
        let page = XmlDocument::new()?;
        page.LoadXml(&HSTRING::from(written(notice)))?;
        shower.Show(&ToastNotification::CreateToastNotification(&page)?)?;
        Ok(true)
    }

    fn written(notice: &Notice) -> String {
        let plain = |text: &str| text.replace('&', "&amp;").replace('<', "&lt;").replace('>', "&gt;").replace('"', "&quot;");
        format!(
            r#"<toast activationType="protocol" launch="{}"><visual><binding template="ToastGeneric"><text>{}</text><text>{}</text></binding></visual></toast>"#,
            plain(&notice.link), plain(&notice.title), plain(&notice.text),
        )
    }

    #[test]
    fn a_name_cant_change_the_notification() {
        let notice = Notice { title: "</text><action a=\"b\"/>".into(), text: "a & b".into(), link: "workngn://a.example/w/1?a=1&b=\"2".into() };
        let page = XmlDocument::new().unwrap();
        page.LoadXml(&HSTRING::from(written(&notice))).unwrap();
        let all = page.GetElementsByTagName(&HSTRING::from("text")).unwrap();
        assert_eq!(all.Item(0).unwrap().InnerText().unwrap().to_string(), notice.title);
        assert_eq!(page.DocumentElement().unwrap().GetAttribute(&HSTRING::from("launch")).unwrap().to_string(), notice.link);
        assert_eq!(page.GetElementsByTagName(&HSTRING::from("action")).unwrap().Length().unwrap(), 0);
    }
}

#[cfg(target_os = "linux")]
mod linux {
    use super::*;
    use crate::{linux as desktop, picker};
    use gtk::{
        gio::{DBusCallFlags, DBusSignalFlags},
        glib::variant::{ToVariant, Variant},
    };
    use std::{collections::HashMap, sync::atomic::{AtomicBool, Ordering}};
    use tauri::Manager;

    const WHO: &str = "org.freedesktop.Notifications";
    const PATH: &str = "/org/freedesktop/Notifications";

    static MISSED: AtomicBool = AtomicBool::new(false);
    /// The number that the desktop gave each notification, and where a click leads.
    static SHOWN: Mutex<Vec<(u32, String)>> = Mutex::new(Vec::new());

    fn shown() -> std::sync::MutexGuard<'static, Vec<(u32, String)>> {
        SHOWN.lock().unwrap_or_else(|broken| broken.into_inner())
    }

    fn call(method: &str, words: &Variant) -> Option<Variant> {
        desktop::call(WHO, PATH, WHO, method, words, DBusCallFlags::NONE, 2000)
    }

    /// Hears clicks, and what is gone from the screen. Only the program that shows them can send these.
    pub fn listen(app: &AppHandle) {
        let (Some(bus), app) = (desktop::bus(), app.clone()) else { return };
        let ears = bus.subscribe_to_signal(Some(WHO), Some(WHO), None, Some(PATH), None, DBusSignalFlags::NONE, move |heard| {
            let words = heard.parameters;
            match heard.signal_name {
                "ActivationToken" => {
                    if let Some((id, token)) = words.get::<(u32, String)>() && shown().iter().any(|(own, _)| *own == id) {
                        desktop::may_come_to_front(&app, &token);
                    }
                }
                "ActionInvoked" => {
                    let id = words.get::<(u32, String)>().map(|(id, _)| id);
                    let link = shown().iter().find(|(own, _)| Some(*own) == id).map(|(_, link)| link.clone());
                    if let Some(link) = link {
                        clicked(&app, &link);
                    }
                }
                "NotificationClosed" => {
                    if let Some((id, _)) = words.get::<(u32, u32)>() {
                        shown().retain(|(own, _)| *own != id);
                    }
                }
                _ => {}
            }
        });
        std::mem::forget(ears); // until the app ends
    }

    pub fn clear() {
        for (id, _) in std::mem::take(&mut *shown()) {
            std::thread::spawn(move || call("CloseNotification", &(id,).to_variant())); // nobody waits for a slow desktop
        }
    }

    pub fn system(app: &AppHandle, notice: Notice) -> Result<(), &'static str> {
        let before = *cleared();
        let Some((can,)) = call("GetCapabilities", &().to_variant()).and_then(|can| can.get::<(Vec<String>,)>()) else {
            nobody_shows_them(app);
            return Err("This desktop shows no notifications.");
        };
        // Some desktops read the text like a page, so a name such as <b> would change it.
        let marks = can.iter().any(|can| can == "body-markup");
        let text = if marks { notice.text.replace('&', "&amp;").replace('<', "&lt;").replace('>', "&gt;") } else { notice.text };
        let hints = HashMap::from([("desktop-entry", channel::ENTRY.trim_end_matches(".desktop").to_variant())]);
        let words = (channel::NAME, 0u32, channel::LINK, notice.title, text, vec!["default", "Open"], hints, -1i32).to_variant();
        let mut done = Ok(());
        unless_cleared(before, || match call("Notify", &words).and_then(|id| id.get::<(u32,)>()) {
            Some((id,)) => shown().push((id, notice.link)),
            None => done = Err("The system didn't answer."),
        });
        done
    }

    /// Whether this desktop has a program that shows notifications.
    pub fn work() -> bool {
        call("GetCapabilities", &().to_variant()).is_some()
    }

    /// If a notification was missed while no window was open, the person hears why as soon as they open this one.
    pub fn explain_missed(app: &AppHandle, window: &tauri::WebviewWindow) {
        if MISSED.swap(false, Ordering::Relaxed) {
            // Before this window is on the screen, the desktop could put the explanation behind it.
            let (app, window) = (app.clone(), window.clone());
            gtk::glib::timeout_add_once(Duration::from_millis(500), move || explain(&app, &window));
        }
    }

    /// Says it once, while the person looks at the app.
    fn explain(app: &AppHandle, window: &tauri::WebviewWindow) {
        if crate::shell::tell_once(app, "notifications") {
            picker::say(window, "No notifications on this desktop", "Your desktop has no program that shows them, so Workngn can't tell you about new messages. You find them all in your inbox. To get notifications, install such a program, for example dunst.");
        }
    }

    fn nobody_shows_them(app: &AppHandle) {
        let own = app.clone();
        let _ = app.run_on_main_thread(move || {
            let seen = own.webview_windows().into_values().find(|window| window.label().starts_with("workspace-") && window.is_visible().unwrap_or(false));
            match seen {
                Some(window) => explain(&own, &window),
                None => MISSED.store(true, Ordering::Relaxed),
            }
        });
    }
}

#[cfg(target_os = "macos")]
mod mac {
    use super::*;
    use block2::{DynBlock, RcBlock};
    use objc2::{define_class, msg_send, rc::Retained, runtime::{Bool, NSObject, NSObjectProtocol, ProtocolObject}, AnyThread};
    use objc2_foundation::{NSBundle, NSError, NSString};
    use objc2_user_notifications::*;
    use std::{
        ptr::NonNull,
        sync::{OnceLock, atomic::{AtomicU64, Ordering}, mpsc},
        time::SystemTime,
    };

    static APP: OnceLock<AppHandle> = OnceLock::new();

    define_class!(
        #[unsafe(super(NSObject))]
        #[name = "WorkngnNotices"]
        struct Ears;

        unsafe impl NSObjectProtocol for Ears {}

        unsafe impl UNUserNotificationCenterDelegate for Ears {
            /// The page has already decided that the person should see it, also while the app is in front.
            #[unsafe(method(userNotificationCenter:willPresentNotification:withCompletionHandler:))]
            fn present(&self, _: &UNUserNotificationCenter, _: &UNNotification, done: &DynBlock<dyn Fn(UNNotificationPresentationOptions)>) {
                done.call((UNNotificationPresentationOptions::Banner | UNNotificationPresentationOptions::List,));
            }

            #[unsafe(method(userNotificationCenter:didReceiveNotificationResponse:withCompletionHandler:))]
            fn clicked(&self, _: &UNUserNotificationCenter, response: &UNNotificationResponse, done: &DynBlock<dyn Fn()>) {
                let id = response.notification().request().identifier().to_string();
                if let (Some(app), Some((_, link))) = (APP.get(), id.split_once(' ')) {
                    super::clicked(app, link);
                }
                done.call(());
            }
        }
    );

    /// Without a bundle, for example in a test, asking the system for its notifications would end the program.
    pub fn center() -> Option<Retained<UNUserNotificationCenter>> {
        NSBundle::mainBundle().bundleIdentifier()?;
        Some(UNUserNotificationCenter::currentNotificationCenter())
    }

    /// Hears clicks, also one that started the app. This doesn't ask the person for anything.
    pub fn listen(app: &AppHandle) {
        let (Some(center), Ok(())) = (center(), APP.set(app.clone())) else { return };
        let ears: Retained<Ears> = unsafe { msg_send![Ears::alloc(), init] };
        center.setDelegate(Some(ProtocolObject::from_ref(&*ears)));
        std::mem::forget(ears); // the system doesn't keep it, and it is needed until the app ends
    }

    /// Hands it to the system. The first one makes the system ask the person, and appears after their yes.
    pub fn system(notice: Notice) -> Result<(), &'static str> {
        const NO: &str = "Notifications are turned off for this app in the system's settings.";
        let before = *cleared();
        let center = center().ok_or(NO)?;
        let (send, wait) = mpsc::channel();
        let answer = RcBlock::new(move |settings: NonNull<UNNotificationSettings>| {
            let _ = send.send(unsafe { settings.as_ref() }.authorizationStatus());
        });
        center.getNotificationSettingsWithCompletionHandler(&answer);
        match wait.recv_timeout(Duration::from_secs(5)) {
            Ok(UNAuthorizationStatus::NotDetermined) => {
                let notice = Mutex::new(Some(notice));
                let answer = RcBlock::new(move |yes: Bool, error: *mut NSError| {
                    if let Some(error) = unsafe { error.as_ref() } {
                        eprintln!("the system doesn't allow notifications: {}", error.localizedDescription());
                    }
                    let notice = notice.lock().ok().and_then(|mut notice| notice.take());
                    if let (true, Some(notice)) = (yes.as_bool(), notice) {
                        unless_cleared(before, || add(&notice));
                    }
                });
                center.requestAuthorizationWithOptions_completionHandler(UNAuthorizationOptions::Alert | UNAuthorizationOptions::Badge, &answer);
                Ok(())
            }
            Ok(UNAuthorizationStatus::Denied) => Err(NO),
            Err(_) => Err("The system didn't answer."),
            Ok(_) => {
                unless_cleared(before, || add(&notice));
                Ok(())
            }
        }
    }

    fn add(notice: &Notice) {
        static COUNT: AtomicU64 = AtomicU64::new(0);
        let Some(center) = center() else { return };
        let content = UNMutableNotificationContent::new();
        content.setTitle(&NSString::from_str(&notice.title));
        content.setBody(&NSString::from_str(&notice.text));
        // The same name would replace an older notification, also one from before a restart.
        let now = SystemTime::UNIX_EPOCH.elapsed().unwrap_or_default().as_millis();
        let id = format!("{now}-{} {}", COUNT.fetch_add(1, Ordering::Relaxed), notice.link);
        let request = UNNotificationRequest::requestWithIdentifier_content_trigger(&NSString::from_str(&id), &content, None);
        let done = RcBlock::new(|error: *mut NSError| {
            if let Some(error) = unsafe { error.as_ref() } {
                eprintln!("a notification wasn't shown: {}", error.localizedDescription());
            }
        });
        center.addNotificationRequest_withCompletionHandler(&request, Some(&done));
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_notice_is_short_and_plain_and_leads_only_to_a_page_of_the_server() {
        let server = Url::parse("https://chat.example.com:8443/").unwrap();
        let read = |title: &str, text: &str, page: &str| Notice::read(title, text, page, &server);
        let notice = read(" Ana\nmentioned  you ", "a\u{202e}b", "/w/1/c/2?x=1").unwrap();
        assert_eq!((notice.title.as_str(), notice.text.as_str()), ("Ana mentioned you", "a\u{fffd}b"));
        assert_eq!(notice.link, format!("{}://chat.example.com:8443/w/1/c/2?x=1", channel::LINK));
        let long = read(&"a".repeat(500), &"b".repeat(500), "/w/1").unwrap();
        assert_eq!((long.title.chars().count(), long.text.chars().count()), (81, 201));
        for page in ["", "/", "/settings", "/w/../settings", "w/1", "//evil.example/w/1", "@evil.example/w/1", ".evil.example/w/1", "https://evil.example/w/1", "/w\\1"] {
            assert!(read("a", "", page).is_err(), "{page}");
        }
        assert!(read(" \n", "text", "/w/1").is_err());
    }

    #[test]
    fn what_waits_while_everything_is_cleared_never_appears() {
        let mut shown = 0;
        let before = *cleared();
        unless_cleared(before, || shown += 1);
        clear();
        unless_cleared(before, || shown += 1);
        assert_eq!(shown, 1);
    }

    #[test]
    fn only_a_few_in_a_minute() {
        let (limit, now) = (Limit::default(), Instant::now());
        assert_eq!((0..20).filter(|_| limit.allows(now)).count(), 5);
        assert!(!limit.allows(now + Duration::from_secs(59)));
        assert!(limit.allows(now + Duration::from_secs(61)));
    }
}
