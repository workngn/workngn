//! The system's notifications. The page of the server decides what deserves one and writes the text. The app
//! keeps it short and plain, allows only a few, and lets a click open nothing but a page of the same server.
use crate::{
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
        let link = format!("workngn{}{page}", whole.trim_start_matches(server.scheme()));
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

#[cfg(not(target_os = "macos"))]
pub fn listen(_: &AppHandle) {}
#[cfg(not(target_os = "macos"))]
fn system(_: Notice) -> Result<(), &'static str> {
    Err("This version of the app can't show notifications yet.")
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
        assert_eq!(notice.link, "workngn://chat.example.com:8443/w/1/c/2?x=1");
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
