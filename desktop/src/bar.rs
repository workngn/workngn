//! The icon in the Mac's menu bar, and the question before quitting stops an agent. Not Tauri's own icon,
//! because that part also adds requests that a page could try.
use crate::{channel, computer::Shown};
use tauri::AppHandle;

/// The first line of the icon's menu.
pub fn line(shown: &Shown) -> String {
    if shown.preparing {
        return format!("Preparing the project for {}", shown.work.join(", "));
    }
    if !shown.work.is_empty() {
        return working(&shown.work);
    }
    match shown.state {
        "" | "connecting" | "question" => "Connecting this computer…",
        "online" => "This computer is online",
        "waiting" => "Waiting for the other runner",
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
pub use mac::{leave, quit, show, start};

#[cfg(not(target_os = "macos"))]
pub use panel::{close, leave, own_closes, show, start};
#[cfg(target_os = "linux")]
pub use panel::unread;

#[cfg(not(target_os = "macos"))]
pub fn quit(app: &AppHandle) {
    use tauri::Manager;
    app.state::<crate::shell::Shell>().save_window(true);
    app.exit(0);
}

/// The icon in the panel on Linux, and beside the clock on Windows.
#[cfg(not(target_os = "macos"))]
mod panel {
    use super::*;
    #[cfg(target_os = "linux")]
    use crate::linux as system;
    use crate::{computer::Computer, picker, shell, updates};
    #[cfg(target_os = "linux")]
    use gtk::{
        gdk_pixbuf::Pixbuf,
        gio::DBusCallFlags,
        glib::variant::{ToVariant, Variant},
    };
    use std::cell::RefCell;
    #[cfg(target_os = "linux")]
    use std::collections::HashMap;
    use tauri::Manager;
    use tray_icon::{Icon, TrayIcon, TrayIconBuilder, menu::{Menu, MenuItem, PredefinedMenuItem}};

    /// Which program the number belongs to. The package installs this file.
    #[cfg(target_os = "linux")]
    fn file() -> String {
        format!("application://{}", channel::ENTRY)
    }

    struct Parts {
        icon: TrayIcon,
        menu: Menu,
        line: MenuItem,
        /// Below the line, but only while there is a new version.
        update: MenuItem,
        offered: bool,
        shown: (bool, bool),
    }

    thread_local! {
        static PARTS: RefCell<Option<Parts>> = const { RefCell::new(None) };
    }

    /// The app's icon, with a dot while an agent works, and pale without a connection.
    fn picture(busy: bool, online: bool) -> Option<Icon> {
        let (mut colors, width, height) = colors(busy)?;
        if !busy && !online {
            colors.iter_mut().skip(3).step_by(4).for_each(|clear| *clear /= 2);
        }
        Icon::from_rgba(colors, width, height).ok()
    }

    #[cfg(target_os = "linux")]
    fn colors(busy: bool) -> Option<(Vec<u8>, u32, u32)> {
        let file: &[u8] = if busy { channel::ICON_BUSY } else { channel::ICON };
        let image = Pixbuf::from_read(file).ok()?;
        Some((image.read_pixel_bytes().to_vec(), image.width().try_into().ok()?, image.height().try_into().ok()?))
    }

    #[cfg(target_os = "windows")]
    fn colors(busy: bool) -> Option<(Vec<u8>, u32, u32)> {
        // This macro takes only a written path, so it can't put the app's folder into it.
        let image = match (channel::of("", "beta", "canary", "canary"), busy) {
            ("beta", false) => tauri::include_image!("./icons/beta/tray.png"),
            ("beta", true) => tauri::include_image!("./icons/beta/tray-busy.png"),
            ("canary", false) => tauri::include_image!("./icons/canary/tray.png"),
            ("canary", true) => tauri::include_image!("./icons/canary/tray-busy.png"),
            (_, false) => tauri::include_image!("./icons/tray.png"),
            (_, true) => tauri::include_image!("./icons/tray-busy.png"),
        };
        Some((image.rgba().to_vec(), image.width(), image.height()))
    }

    /// Without this library there is no icon, and asking for one would end the app.
    #[cfg(target_os = "linux")]
    fn can_have_icon() -> bool {
        ["libayatana-appindicator3.so.1", "libappindicator3.so.1"].into_iter().any(|name| unsafe { libloading::Library::new(name) }.map(std::mem::forget).is_ok())
    }

    pub fn start(app: &AppHandle) {
        #[cfg(target_os = "linux")]
        if !can_have_icon() {
            return;
        }
        // On Windows, a click opens the app, and the other button opens the menu.
        #[cfg(target_os = "windows")]
        {
            use tray_icon::{MouseButton, MouseButtonState, TrayIconEvent};
            let own = app.clone();
            TrayIconEvent::set_event_handler(Some(move |event| {
                if let TrayIconEvent::Click { button: MouseButton::Left, button_state: MouseButtonState::Up, .. } = event {
                    shell::come_back(&own);
                }
            }));
        }
        let shown = app.state::<Computer>().shown();
        let menu = Menu::new();
        let line = MenuItem::new(line(&shown), false, None);
        // main.rs hears these names, like those of the window's menu.
        let made = menu.append_items(&[
            &line,
            &PredefinedMenuItem::separator(),
            &MenuItem::with_id("open", &format!("Open {}", channel::NAME), true, None),
            &MenuItem::with_id("computer", "This Computer…", true, None),
            &PredefinedMenuItem::separator(),
            &MenuItem::with_id("quit", &format!("Quit {}", channel::NAME), true, None),
        ]);
        let Some(first) = picture(false, false) else { return };
        match (made, TrayIconBuilder::new().with_id("workngn").with_menu(Box::new(menu.clone())).with_menu_on_left_click(cfg!(target_os = "linux")).with_icon(first).build()) {
            (Ok(()), Ok(icon)) => {
                let update = MenuItem::with_id("update", "", true, None);
                PARTS.set(Some(Parts { icon, menu, line, update, offered: false, shown: (false, false) }));
            }
            (_, Err(e)) => eprintln!("no icon in the panel: {e}"),
            (Err(e), _) => eprintln!("no menu for the icon in the panel: {e}"),
        }
        draw(&shown, None);
    }

    /// Something changed about this computer, its agents or a new version.
    pub fn show(app: &AppHandle, shown: &Shown) {
        let (shown, update) = (shown.clone(), updates::line(&updates::shown(app)));
        let _ = app.run_on_main_thread(move || draw(&shown, update));
    }

    fn draw(now: &Shown, update: Option<(String, bool)>) {
        PARTS.with_borrow_mut(|parts| {
            let Some(parts) = parts else { return };
            parts.line.set_text(line(now));
            if let Some((text, possible)) = &update {
                parts.update.set_text(text);
                parts.update.set_enabled(*possible);
            }
            if update.is_some() != parts.offered {
                parts.offered = update.is_some();
                let _ = if parts.offered { parts.menu.insert(&parts.update, 1) } else { parts.menu.remove(&parts.update) };
            }
            #[cfg(target_os = "windows")]
            let _ = parts.icon.set_tooltip(Some(format!("Workngn. {}", line(now)).chars().take(120).collect::<String>()));
            let look = (!now.work.is_empty(), now.state == "online");
            if look != parts.shown && let Some(picture) = picture(look.0, look.1) {
                parts.shown = look;
                let _ = parts.icon.set_icon(Some(picture));
            }
        });
    }

    /// Whether the person can see the icon. Some desktops show none, for example GNOME without an extension.
    #[cfg(target_os = "linux")]
    fn in_panel() -> bool {
        const WHO: &str = "org.kde.StatusNotifierWatcher";
        let ask = (WHO, "IsStatusNotifierHostRegistered").to_variant();
        PARTS.with_borrow(Option::is_some)
            && system::call(WHO, "/StatusNotifierWatcher", "org.freedesktop.DBus.Properties", "Get", &ask, DBusCallFlags::NO_AUTO_START, 500)
                .and_then(|answer| answer.get::<(Variant,)>()?.0.get::<bool>())
                .unwrap_or(false)
    }

    /// Windows may keep it behind the small arrow, and the person hears that once.
    #[cfg(target_os = "windows")]
    fn in_panel() -> bool {
        PARTS.with_borrow(Option::is_some)
    }

    /// The person closes the workspace. The app goes on, and they hear once how to find it again.
    #[cfg(target_os = "windows")]
    pub fn close(app: &AppHandle, name: &str) {
        let Some(window) = app.get_webview_window(name) else { return };
        if !shell::tell_once(app, "closed") {
            let _ = window.hide();
            return;
        }
        let text = "You still get notifications. To see this window again, click on Workngn's icon beside the clock, perhaps behind the small arrow, or open Workngn like any other app. To quit, click on the icon with the right button.";
        picker::windows_say(&window.clone(), "Workngn keeps running", text, move || drop(window.hide()));
    }

    /// The person closes the workspace. The app goes on only if they can find it again, and know how.
    #[cfg(target_os = "linux")]
    pub fn close(app: &AppHandle, name: &str) {
        let Some(window) = app.get_webview_window(name) else { return };
        if in_panel() {
            let _ = window.hide();
        } else if !system::comes_back() {
            leave(app);
        } else if shell::was_told(app, "closed") {
            let _ = window.hide();
        } else {
            let own = app.clone();
            picker::ask(
                &window.clone(),
                "Workngn keeps running",
                if crate::notices::work() {
                    "You still get notifications, and agents can go on working here. Your desktop has no place for Workngn's icon. To see this window again, open Workngn like any other app."
                } else {
                    "Agents can go on working here. But your desktop shows no notifications and has no place for Workngn's icon, so you won't hear about new messages. To see this window again, open Workngn like any other app."
                },
                (&format!("Quit {}", channel::NAME), "Keep running"),
                move |keep| {
                    if keep {
                        shell::tell_once(&own, "closed");
                        let _ = window.hide();
                    } else {
                        leave(&own);
                    }
                },
            );
        }
    }

    /// The person closes the app's own window. Nothing would be left to see if there is no workspace yet.
    pub fn own_closes(app: &AppHandle) {
        if !shell::has_workspace(app) && !in_panel() && app.state::<Computer>().shown().work.is_empty() {
            super::quit(app);
        }
    }

    /// Quits, but asks first if that stops an agent.
    pub fn leave(app: &AppHandle) {
        if app.state::<Computer>().shown().work.is_empty() { super::quit(app) } else { shell::ask_to_quit(app) }
    }

    /// Shows a number on the app's icon in the dock. Ubuntu's and KDE's do, and the others don't listen.
    #[cfg(target_os = "linux")]
    pub fn unread(count: u32) {
        let what = HashMap::from([("count", i64::from(count).to_variant()), ("count-visible", (count > 0).to_variant())]);
        if let Some(bus) = system::bus() {
            let _ = bus.emit_signal(None, "/ai/workngn/desktop", "com.canonical.Unity.LauncherEntry", "Update", Some(&(file(), what).to_variant()));
        }
    }
}

#[cfg(target_os = "macos")]
mod mac {
    use super::*;
    use crate::{computer::Computer, quiet::QUIET, shell, updates};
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
        update: Retained<NSMenuItem>,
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

            #[unsafe(method(update:))]
            fn update(&self, _: Option<&AnyObject>) {
                APP.get().map(updates::go);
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
        let update = entry(&menu, "", None, Some(&clicks), main);
        update.setHidden(true);
        menu.addItem(&NSMenuItem::separatorItem(main));
        entry(&menu, &format!("Open {}", channel::NAME), Some(sel!(open:)), Some(&clicks), main);
        entry(&menu, "This Computer…", Some(sel!(computer:)), Some(&clicks), main);
        menu.addItem(&NSMenuItem::separatorItem(main));
        entry(&menu, &format!("Quit {}", channel::NAME), Some(sel!(terminate:)), None, main); // the same as in the app's own menu
        std::mem::forget(clicks); // a menu doesn't keep whom it calls
        let item = NSStatusBar::systemStatusBar().statusItemWithLength(-1.0); // as wide as its picture
        if QUIET {
            item.setVisible(false);
        }
        item.setMenu(Some(&menu));
        PARTS.set(Some(Parts { item, line, update, idle: picture(20.0, SIGN), busy: picture(26.0, &format!("{SIGN}{DOT}")) }));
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
            let update = APP.get().and_then(|app| updates::line(&updates::shown(app)));
            parts.update.setHidden(update.is_none());
            if let Some((text, possible)) = update {
                parts.update.setTitle(&NSString::from_str(&text));
                unsafe { parts.update.setAction(possible.then_some(sel!(update:))) }; // without one, it's gray
            }
            let Some(button) = parts.item.button(main) else { return };
            let busy = !shown.work.is_empty();
            button.setImage(if busy { parts.busy.as_deref() } else { parts.idle.as_deref() });
            button.setAppearsDisabled(!busy && shown.state != "online"); // pale
            button.setToolTip(Some(&text));
            let name = NSString::from_str(&format!("{}. {}", channel::NAME, line(shown)));
            let _: () = unsafe { msg_send![&button, setAccessibilityLabel: &*name] };
        });
    }

    /// The person said yes. This takes the same way as the menu, so that everything is saved as usual. The system
    /// calls it a moment later, and not Tauri: inside Tauri's own events, quitting would wait for itself for ever.
    pub fn quit(app: &AppHandle) {
        if let Ok(mut agreed) = AGREED.lock() {
            *agreed = Some(Instant::now());
        }
        leave(app);
    }

    /// Quits like the menu does. If an agent has just started, the person is asked first.
    pub fn leave(_: &AppHandle) {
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
        let ends = computer_ends();
        let yes = agreed.is_some_and(|since| since.elapsed() < Duration::from_secs(5)) || app.state::<Computer>().shown().work.is_empty() || ends;
        updates::leaving(app, yes, ends);
        // Once, the app was told to quit and nothing followed. The next time, these lines say how far it came.
        eprintln!("the system asks whether the app may quit: {}, tickets in work: {}, {}", if yes { "yes" } else { "no" }, app.state::<Computer>().shown().work.len(), agreed.map_or("the person hasn't agreed".into(), |since| format!("the person agreed {:?} ago", since.elapsed())));
        if yes {
            if !ends {
                app.state::<shell::Shell>().save_window(true);
            }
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
        assert_eq!(line(&Shown { preparing: true, work: vec!["APP-1".into()], ..Default::default() }), "Preparing the project for APP-1");
        let with = |state, work: &[&str]| line(&Shown { state, work: work.iter().map(|t| t.to_string()).collect(), ..Default::default() });
        assert_eq!(with("online", &[]), "This computer is online");
        assert_eq!(with("waiting", &[]), "Waiting for the other runner");
        assert_eq!(with("offline", &[]), "No connection to the server");
        assert_eq!(with("none", &[]), "This computer isn't connected");
        assert_eq!(with("online", &["APP-1"]), "An agent is working on APP-1");
        // Without the server, an agent goes on for a while.
        assert_eq!(with("offline", &["APP-1", "WEB-2"]), "Agents are working on APP-1, WEB-2");
        assert_eq!(with("online", &["A-1", "A-2", "A-3", "A-4", "A-5"]), "Agents are working on A-1, A-2, A-3 and 2 more");
    }
}
