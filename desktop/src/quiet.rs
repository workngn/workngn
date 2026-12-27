//! The tests must never disturb whoever works at this computer. Their build has windows that are open but can't
//! be seen or clicked, no sign in the menu bar, and it never comes to the front. On Windows, they can be seen, so the
//! tests run there only on a computer that nobody uses. It is decided when the app is
//! built, so nobody can switch it on in the real one. test/app.mjs watches that it is true.
use crate::{shell, updates};
use std::{fs, thread, time::Duration};
use tauri::{AppHandle, Manager, WebviewWindow, WebviewWindowBuilder, Wry, utils::config::BackgroundThrottlingPolicy};

pub const QUIET: bool = option_env!("WORKNGN_TEST_QUIET").is_some();

/// Makes a window. Every window of the app that a person could see comes from here.
pub fn build(builder: WebviewWindowBuilder<'_, Wry, AppHandle>, visible: bool) -> tauri::Result<WebviewWindow> {
    // Otherwise Tauri takes everything that is dropped, and the page hears nothing: no card moves on the board, and no
    // file arrives in a message. A file beside the box can't open in the page's place: on_navigation refuses it.
    let builder = builder.disable_drag_drop_handler();
    if !QUIET {
        return builder.visible(visible).build();
    }
    // The Mac slows down a page that nobody sees, and then the tests' clicks would come late.
    let window = builder.visible(false).focused(false).background_throttling(BackgroundThrottlingPolicy::Disabled).build()?;
    // On Linux, a page opens a new window only after a person's click, and the tests' clicks come from the page.
    #[cfg(target_os = "linux")]
    window.with_webview(|view| {
        use webkit2gtk::{SettingsExt, WebViewExt};
        if let Some(settings) = view.inner().settings() {
            settings.set_javascript_can_open_windows_automatically(true);
        }
    })?;
    if visible {
        front(&window)?;
    }
    Ok(window)
}

/// Shows a window and brings it to the front.
pub fn front(window: &WebviewWindow) -> tauri::Result<()> {
    if !QUIET {
        return window.show().and_then(|()| window.set_focus());
    }
    #[cfg(target_os = "macos")]
    {
        let own = window.clone();
        window.run_on_main_thread(move || clear(&own))?; // comes before the next line, also from another thread
    }
    window.show()
}

/// The file "slow" makes a new window of the workspace late, so a test can let something happen meanwhile.
pub fn slow(app: &AppHandle) {
    if QUIET && app.path().app_config_dir().is_ok_and(|folder| fs::remove_file(folder.join("slow")).is_ok()) {
        thread::sleep(Duration::from_millis(1500));
    }
}

/// The name of the account on this computer. A test takes the one from the file "person" and never the real one.
pub fn person(app: &AppHandle) -> String {
    let folder = app.path().app_config_dir().ok().filter(|_| QUIET);
    folder.and_then(|folder| fs::read_to_string(folder.join("person")).ok()).unwrap_or_default()
}

/// A test can't click on the red button of a window that nobody sees, or in a menu. It writes a file instead:
/// "close", "look" for updates, "update" for the entry in the menu, "show" for the page about updates, "backups" for that page, "switch" for the list of servers, or "forgotten" for the entry about the password.
pub fn listen(app: &AppHandle) {
    let Ok(folder) = app.path().app_config_dir() else { return };
    if !QUIET {
        return;
    }
    let app = app.clone();
    thread::spawn(move || loop {
        thread::sleep(Duration::from_millis(100));
        #[cfg(not(target_os = "macos"))] // the Mac's own way to quit works for the tests, too
        if fs::remove_file(folder.join("quit")).is_ok() {
            let own = app.clone();
            let _ = app.run_on_main_thread(move || crate::bar::leave(&own));
        }
        for (name, act) in [("look", updates::look_soon as fn(&AppHandle)), ("update", updates::go), ("show", shell::show_updates), ("backups", shell::show_backups), ("switch", shell::change_server), ("forgotten", crate::click_forgotten)] {
            if fs::remove_file(folder.join(name)).is_ok() {
                act(&app);
            }
        }
        #[cfg(target_os = "macos")]
        if let Ok(what) = fs::read_to_string(folder.join("drop")) {
            let _ = fs::remove_file(folder.join("drop"));
            for window in app.webview_windows().into_values().filter(|window| window.is_visible().unwrap_or(false)) {
                let what = what.clone();
                let _ = window.with_webview(move |view| drops::over(view.inner().cast(), &what));
                // The page answers from a process of its own, so its yes comes a moment later.
                for step in [drops::stay, drops::let_go] {
                    thread::sleep(Duration::from_millis(400));
                    let _ = window.with_webview(move |view| step(view.inner().cast()));
                }
            }
        }
        if fs::remove_file(folder.join("close")).is_ok() {
            for (name, window) in app.webview_windows() {
                if name.starts_with("workspace-") {
                    let _ = window.close(); // takes the same way as the button
                }
            }
        }
    });
}

/// The window stays open for the app and for the system, so the rules about visible windows are tested for real.
#[cfg(target_os = "macos")]
fn clear(window: &WebviewWindow) {
    if let Ok(window) = window.ns_window() {
        // Safe, because Tauri's window is an NSWindow and lives until this function returns.
        let window = unsafe { &*window.cast::<objc2_app_kit::NSWindow>() };
        window.setAlphaValue(0.0);
        window.setIgnoresMouseEvents(true);
    }
}

/// A test can't drag anything over a window that nobody sees. It writes the file "drop" instead: how far from the left
/// and from the top, in points, and then the path of a file or some words. The page's view gets the same calls as from
/// the Mac.
#[cfg(target_os = "macos")]
mod drops {
    use std::cell::RefCell;
    use objc2::{AnyThread, DefinedClass, define_class, msg_send, rc::Retained, runtime::{AnyObject, Bool, NSObject}};
    use objc2_app_kit::{NSPasteboard, NSPasteboardTypeFileURL, NSPasteboardTypeString, NSView};
    use objc2_foundation::{NSInteger, NSPoint, NSString, NSURL};

    struct Held {
        at: NSPoint,
        board: Retained<NSPasteboard>,
    }

    define_class!(
        // Safe, because an NSObject asks nothing of its subclasses, and this one has no Drop.
        #[unsafe(super(NSObject))]
        #[name = "WorkngnTestDrag"]
        #[ivars = Held]
        struct Drag;

        impl Drag {
            #[unsafe(method(draggingLocation))]
            fn location(&self) -> NSPoint { self.ivars().at }
            #[unsafe(method(draggedImageLocation))]
            fn image(&self) -> NSPoint { self.ivars().at }
            #[unsafe(method_id(draggingPasteboard))]
            fn board(&self) -> Retained<NSPasteboard> { self.ivars().board.clone() }
            #[unsafe(method_id(draggingSource))]
            fn source(&self) -> Option<Retained<AnyObject>> { None }
            #[unsafe(method_id(draggingDestinationWindow))]
            fn window(&self) -> Option<Retained<AnyObject>> { None }
            #[unsafe(method(draggingSourceOperationMask))]
            fn allowed(&self) -> usize { 1 | 16 } // to copy and to move
            #[unsafe(method(draggingSequenceNumber))]
            fn number(&self) -> NSInteger { 1 }
            #[unsafe(method(numberOfValidItemsForDrop))]
            fn items(&self) -> NSInteger { 1 }
            #[unsafe(method(setNumberOfValidItemsForDrop:))]
            fn set_items(&self, _: NSInteger) {}
            #[unsafe(method(draggingFormation))]
            fn formation(&self) -> NSInteger { 0 }
            #[unsafe(method(setDraggingFormation:))]
            fn set_formation(&self, _: NSInteger) {}
            #[unsafe(method(animatesToDestination))]
            fn animates(&self) -> Bool { Bool::NO }
            #[unsafe(method(setAnimatesToDestination:))]
            fn set_animates(&self, _: Bool) {}
            // Only for files that don't exist yet, such as a picture out of another browser.
            #[unsafe(method(enumerateDraggingItemsWithOptions:forView:classes:searchOptions:usingBlock:))]
            fn promised(&self, _: usize, _: *const AnyObject, _: *const AnyObject, _: *const AnyObject, _: *const AnyObject) {}
        }
    );

    thread_local!(static HELD: RefCell<Option<Retained<Drag>>> = const { RefCell::new(None) });

    pub fn over(view: *const NSView, what: &str) {
        let mut parts = what.splitn(3, ' ');
        let (Some(Ok(x)), Some(Ok(y)), Some(thing)) = (parts.next().map(str::parse), parts.next().map(str::parse), parts.next()) else { return };
        // Safe, because Tauri's view is an NSView and lives until this function returns, on the main thread.
        let view = unsafe { &*view };
        let at = view.convertPoint_toView(NSPoint::new(x, if view.isFlipped() { y } else { view.bounds().size.height - y }), None);
        let board = NSPasteboard::pasteboardWithUniqueName(); // never the person's own
        let (text, kind) = if thing.starts_with('/') {
            (NSURL::fileURLWithPath(&NSString::from_str(thing)).absoluteString(), unsafe { NSPasteboardTypeFileURL })
        } else {
            (Some(NSString::from_str(thing)), unsafe { NSPasteboardTypeString })
        };
        board.clearContents();
        if let Some(text) = text {
            board.setString_forType(&text, kind);
        }
        let drag = Drag::alloc().set_ivars(Held { at, board });
        let drag: Retained<Drag> = unsafe { msg_send![super(drag), init] };
        let _: usize = unsafe { msg_send![view, draggingEntered: &*drag] };
        HELD.set(Some(drag));
    }

    pub fn stay(view: *const NSView) {
        HELD.with_borrow(|drag| {
            let Some(drag) = drag else { return };
            let _: usize = unsafe { msg_send![&*view, draggingUpdated: &**drag] };
        });
    }

    pub fn let_go(view: *const NSView) {
        let Some(drag) = HELD.take() else { return };
        let ready: Bool = unsafe { msg_send![&*view, prepareForDragOperation: &*drag] };
        let done: Bool = unsafe { msg_send![&*view, performDragOperation: &*drag] };
        eprintln!("the test dropped something: {}, {}", ready.as_bool(), done.as_bool());
    }
}
