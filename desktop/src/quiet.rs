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
