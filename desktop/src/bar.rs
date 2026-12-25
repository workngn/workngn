//! The icon in the Mac's menu bar, and the question before quitting stops an agent. Not Tauri's own icon,
//! because that part also adds requests that a page could try.
use crate::computer::Shown;
use tauri::AppHandle;

/// The first line of the icon's menu.
pub fn line(shown: &Shown) -> String {
    if !shown.work.is_empty() {
        return working(&shown.work);
    }
    match shown.state {
        "" | "connecting" | "question" => "Connecting this computer…",
        "online" => "This computer is online",
        "offline" => "No connection to the server",
        "stopped" => "This computer is offline",
        _ => "This computer isn't connected",
    }
    .into()
}

fn working(tickets: &[String]) -> String {
    let who = if tickets.len() == 1 { "An agent is" } else { "Agents are" };
    let more = if tickets.len() > 3 { format!(" and {} more", tickets.len() - 3) } else { String::new() };
    format!("{who} working on {}{more}", tickets[..tickets.len().min(3)].join(", "))
}

#[cfg(target_os = "macos")]
pub use mac::{quit, show, start};

#[cfg(not(target_os = "macos"))]
pub fn start(_: &AppHandle) {}
#[cfg(not(target_os = "macos"))]
pub fn show(_: &AppHandle, _: &Shown) {}
#[cfg(not(target_os = "macos"))]
pub fn quit(app: &AppHandle) {
    app.exit(0);
}

#[cfg(target_os = "macos")]
mod mac {
    use super::*;
    use crate::{computer::Computer, quiet::QUIET, shell};
    use objc2::{
        AnyThread, MainThreadMarker, class, define_class, ffi, msg_send,
        rc::Retained,
        runtime::{AnyObject, Bool, Imp, NSObject, NSObjectProtocol, Sel},
        sel,
    };
    use objc2_app_kit::{NSApplication, NSImage, NSMenu, NSMenuItem, NSStatusBar, NSStatusItem};
    use objc2_foundation::{NSData, NSSize, NSString};
    use std::{
        cell::RefCell,
        sync::{Mutex, OnceLock},
        time::{Duration, Instant},
    };
    use tauri::Manager;

    static APP: OnceLock<AppHandle> = OnceLock::new();
    /// When the person said that the agent may be stopped. It counts once and only for a moment, because the
    /// system can refuse to quit for another reason, for example while a window for choosing a folder is open.
    static AGREED: Mutex<Option<Instant>> = Mutex::new(None);

    /// The strokes of the logo, see web/src/design/svg/logo.svg. The system chooses the color.
    const SIGN: &str = r#"<path d="M1.5 5.8l4.4 10 3.6-7.6 3.6 7.6L18 2.9" fill="none" stroke="black" stroke-width="2.3" stroke-linecap="round" stroke-linejoin="round"/>"#;
    /// Beside it while an agent works.
    const DOT: &str = r#"<circle cx="23" cy="4" r="2.4" fill="black"/>"#;

    struct Parts {
        item: Retained<NSStatusItem>,
        line: Retained<NSMenuItem>,
        idle: Option<Retained<NSImage>>,
        busy: Option<Retained<NSImage>>,
    }

    thread_local! {
        static PARTS: RefCell<Option<Parts>> = const { RefCell::new(None) };
    }

    define_class!(
        #[unsafe(super(NSObject))]
        #[name = "WorkngnBar"]
        struct Clicks;

        unsafe impl NSObjectProtocol for Clicks {}

        impl Clicks {
            #[unsafe(method(open:))]
            fn open(&self, _: Option<&AnyObject>) {
                APP.get().map(shell::come_back);
            }

            #[unsafe(method(computer:))]
            fn computer(&self, _: Option<&AnyObject>) {
                APP.get().map(shell::show_computer);
            }
        }
    );

    fn picture(width: f64, inside: &str) -> Option<Retained<NSImage>> {
        let text = format!(r#"<svg xmlns="http://www.w3.org/2000/svg" width="{width}" height="18" viewBox="0 0 {width} 18">{inside}</svg>"#);
        let image = NSImage::initWithData(NSImage::alloc(), &NSData::with_bytes(text.as_bytes()))?;
        image.setSize(NSSize::new(width, 18.0));
        image.setTemplate(true); // black or white, whatever the menu bar needs
        Some(image)
    }

    fn entry(menu: &NSMenu, text: &str, action: Option<Sel>, target: Option<&AnyObject>, main: MainThreadMarker) -> Retained<NSMenuItem> {
        let entry = NSMenuItem::new(main);
        entry.setTitle(&NSString::from_str(text));
        unsafe {
            entry.setAction(action);
            entry.setTarget(target);
        }
        menu.addItem(&entry);
        entry
    }

    /// Called once, on the main thread, after the system has started the app.
    pub fn start(app: &AppHandle) {
        let (Some(main), Ok(())) = (MainThreadMarker::new(), APP.set(app.clone())) else { return };
        ask_before_quitting(main);
        let clicks: Retained<Clicks> = unsafe { msg_send![Clicks::alloc(), init] };
        let menu = NSMenu::new(main);
        let line = entry(&menu, "", None, None, main); // without an action, the system shows it in gray
        menu.addItem(&NSMenuItem::separatorItem(main));
        entry(&menu, "Open Workngn", Some(sel!(open:)), Some(&clicks), main);
        entry(&menu, "This Computer…", Some(sel!(computer:)), Some(&clicks), main);
        menu.addItem(&NSMenuItem::separatorItem(main));
        entry(&menu, "Quit Workngn", Some(sel!(terminate:)), None, main); // the same as in the app's own menu
        std::mem::forget(clicks); // a menu doesn't keep whom it calls
        let item = NSStatusBar::systemStatusBar().statusItemWithLength(-1.0); // as wide as its picture
        if QUIET {
            item.setVisible(false);
        }
        item.setMenu(Some(&menu));
        PARTS.set(Some(Parts { item, line, idle: picture(20.0, SIGN), busy: picture(26.0, &format!("{SIGN}{DOT}")) }));
        draw(&app.state::<Computer>().shown());
    }

    /// Something changed about this computer or its agents.
    pub fn show(app: &AppHandle, shown: &Shown) {
        let shown = shown.clone();
        let _ = app.run_on_main_thread(move || draw(&shown));
    }

    fn draw(shown: &Shown) {
        let Some(main) = MainThreadMarker::new() else { return };
        PARTS.with_borrow(|parts| {
            let Some(parts) = parts else { return };
            let text = NSString::from_str(&line(shown));
            parts.line.setTitle(&text);
            let Some(button) = parts.item.button(main) else { return };
            let busy = !shown.work.is_empty();
            button.setImage(if busy { parts.busy.as_deref() } else { parts.idle.as_deref() });
            button.setAppearsDisabled(!busy && shown.state != "online"); // pale
            button.setToolTip(Some(&text));
            let name = NSString::from_str(&format!("Workngn. {}", line(shown)));
            let _: () = unsafe { msg_send![&button, setAccessibilityLabel: &*name] };
        });
    }

    /// The person said yes. This takes the same way as the menu, so that everything is saved as usual. The system
    /// calls it a moment later, and not Tauri: inside Tauri's own events, quitting would wait for itself for ever.
    pub fn quit(_: &AppHandle) {
        if let Ok(mut agreed) = AGREED.lock() {
            *agreed = Some(Instant::now());
        }
        unsafe {
            let own: Retained<AnyObject> = msg_send![class!(NSApplication), sharedApplication];
            let nobody: Option<&AnyObject> = None;
            let _: () = msg_send![&own, performSelectorOnMainThread: sel!(terminate:), withObject: nobody, waitUntilDone: false];
        }
    }

    /// Tauri isn't asked when somebody quits from the menu or the Dock, so the app gives the system the answer itself.
    fn ask_before_quitting(main: MainThreadMarker) {
        let own = NSApplication::sharedApplication(main);
        let Some(delegate) = own.delegate() else { return };
        let delegate: &AnyObject = (*delegate).as_ref();
        let class = std::ptr::from_ref(delegate.class()).cast_mut();
        let added = unsafe {
            let answer = std::mem::transmute::<extern "C-unwind" fn(&AnyObject, Sel, *mut AnyObject) -> usize, Imp>(may_quit);
            ffi::class_addMethod(class, sel!(applicationShouldTerminate:), answer, c"Q@:@".as_ptr())
        };
        if added == Bool::NO {
            eprintln!("the app can't ask before quitting");
        }
    }

    /// 1 means yes and 0 means no, see NSApplicationTerminateReply.
    extern "C-unwind" fn may_quit(_: &AnyObject, _: Sel, _: *mut AnyObject) -> usize {
        let Some(app) = APP.get() else { return 1 };
        let agreed = AGREED.lock().ok().and_then(|mut agreed| agreed.take());
        if agreed.is_some_and(|since| since.elapsed() < Duration::from_secs(5)) || app.state::<Computer>().shown().work.is_empty() || computer_ends() {
            return 1;
        }
        shell::ask_to_quit(app);
        0
    }

    /// Whether the person signs out, restarts or shuts down. A no would stop that for every other program too.
    fn computer_ends() -> bool {
        const REASON: u32 = u32::from_be_bytes(*b"why?"); // kAEQuitReason
        unsafe {
            let manager: Option<Retained<AnyObject>> = msg_send![class!(NSAppleEventManager), sharedAppleEventManager];
            let Some(manager) = manager else { return false };
            let event: Option<Retained<AnyObject>> = msg_send![&manager, currentAppleEvent];
            let Some(event) = event else { return false };
            let reason: Option<Retained<AnyObject>> = msg_send![&event, attributeDescriptorForKeyword: REASON];
            reason.is_some()
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn says_what_this_computer_does() {
        let with = |state, work: &[&str]| line(&Shown { state, work: work.iter().map(|t| t.to_string()).collect(), ..Default::default() });
        assert_eq!(with("online", &[]), "This computer is online");
        assert_eq!(with("none", &[]), "This computer isn't connected");
        assert_eq!(with("online", &["APP-1"]), "An agent is working on APP-1");
        // Without the server, an agent goes on for a while.
        assert_eq!(with("offline", &["APP-1", "WEB-2"]), "Agents are working on APP-1, WEB-2");
        assert_eq!(with("online", &["A-1", "A-2", "A-3", "A-4", "A-5"]), "Agents are working on A-1, A-2, A-3 and 2 more");
    }
}
