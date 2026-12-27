//! The Workngn app: a thin shell around the page of a team's own server.
#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

mod address;
mod bar;
mod channel;
mod coding;
mod computer;
mod folders;
mod key;
#[cfg(target_os = "linux")]
mod linux;
mod local;
mod notices;
mod picker;
mod placement;
mod quiet;
mod saving;
mod service;
mod settings;
mod setup;
mod shell;
mod shortcut;
mod updates;
#[cfg(target_os = "windows")]
mod windows;

use std::sync::{Mutex, OnceLock};
#[cfg(target_os = "linux")]
use linux as system;
#[cfg(target_os = "windows")]
use self::windows as system;
use tauri::{
    AppHandle, Manager, RunEvent, WindowEvent, Wry,
    menu::{AboutMetadata, Menu, MenuBuilder, MenuItem, MenuItemBuilder, Submenu, SubmenuBuilder},
};
#[cfg(not(target_os = "macos"))]
use tauri::Url;

/// The first menu, and its entry for an update that is there.
static OWN: OnceLock<(Submenu<Wry>, MenuItem<Wry>)> = OnceLock::new();
static OFFERED: Mutex<bool> = Mutex::new(false);

/// Shows the entry at the top, on the Mac below "About", or takes it away.
fn show_update(app: &AppHandle, line: Option<(String, bool)>) {
    let _ = app.run_on_main_thread(move || {
        let (Some((menu, entry)), Ok(mut offered)) = (OWN.get(), OFFERED.lock()) else { return };
        if let Some((text, possible)) = &line {
            let _ = entry.set_text(text);
            let _ = entry.set_enabled(*possible);
        }
        if line.is_some() != *offered {
            let _ = if line.is_some() { menu.insert(entry, usize::from(cfg!(target_os = "macos"))) } else { menu.remove(entry) };
            *offered = line.is_some();
        }
    });
}

/// These entries are there only for whoever uses Workngn on this computer. The one about the password needs more: our own
/// server runs, and has an account with a password.
const HERE_ENTRIES: [(&str, &str); 2] = [("backups", "Backups…"), ("forgotten", "Forgot Your Password…")];

fn show_here_entries(app: &AppHandle) {
    let handle = app.clone();
    let _ = app.run_on_main_thread(move || {
        let Some((menu, _)) = OWN.get() else { return };
        let here = handle.state::<shell::Shell>().is_here();
        let mut above = "computer";
        for (id, text) in HERE_ENTRIES {
            let wanted = here && (id != "forgotten" || handle.state::<local::Local>().helps());
            let Ok(items) = menu.items() else { return };
            let place = |id: &str| items.iter().position(|item| item.id() == id);
            let _ = match (wanted, place(id), place(above)) {
                (true, None, Some(above)) => MenuItemBuilder::with_id(id, text).build(&handle).and_then(|entry| menu.insert(&entry, above + 1)),
                (false, Some(there), _) => menu.remove_at(there).map(|_| ()),
                _ => Ok(()),
            };
            if wanted {
                above = id;
            }
        }
    });
}

/// For a test, which can't click in a menu: does what the entry does, if it is there.
fn click_forgotten(app: &AppHandle) {
    let handle = app.clone();
    let _ = app.run_on_main_thread(move || {
        if OWN.get().is_some_and(|(menu, _)| menu.get("forgotten").is_some()) {
            shell::show_forgotten(&handle);
        }
    });
}

#[cfg(target_os = "macos")]
fn menu(app: &AppHandle) -> tauri::Result<Menu<tauri::Wry>> {
    let item = |id: &str, text: &str, keys: &str| MenuItemBuilder::with_id(id, text).accelerator(keys).build(app);
    let about = AboutMetadata { name: Some(channel::NAME.into()), ..Default::default() };
    let own = SubmenuBuilder::new(app, channel::NAME)
        .about(Some(about))
        .text("updates", "Updates…")
        .separator()
        .text("change-server", "Switch Server…")
        .text("computer", "This Computer…")
        .text("shortcut", "Keyboard Shortcut…")
        .text("licenses", "Licenses")
        .separator()
        .hide()
        .hide_others()
        .show_all()
        .separator()
        .quit()
        .build()?;
    let _ = OWN.set((own.clone(), MenuItemBuilder::with_id("update", "").build(app)?));
    let file = SubmenuBuilder::new(app, "File").close_window().build()?;
    let edit = SubmenuBuilder::new(app, "Edit").undo().redo().separator().cut().copy().paste().select_all().build()?;
    let view = SubmenuBuilder::new(app, "View")
        .item(&item("reload", "Reload", "CmdOrCtrl+R")?)
        .separator()
        .item(&item("zoom-normal", "Actual Size", "CmdOrCtrl+0")?)
        .item(&item("zoom-in", "Zoom In", "CmdOrCtrl+=")?)
        .item(&item("zoom-out", "Zoom Out", "CmdOrCtrl+-")?)
        .separator()
        .fullscreen()
        .build()?;
    let window = SubmenuBuilder::new(app, "Window").minimize().maximize().build()?;
    MenuBuilder::new(app).items(&[&own, &file, &edit, &view, &window]).build()
}

/// The bar inside the workspace's window. The library can't undo, hide or fill the screen on Linux.
#[cfg(not(target_os = "macos"))]
fn menu(app: &AppHandle) -> tauri::Result<Menu<tauri::Wry>> {
    let item = |id: &str, text: &str, keys: &str| MenuItemBuilder::with_id(id, text).accelerator(keys).build(app);
    let about = AboutMetadata { name: Some(channel::NAME.into()), version: Some(app.package_info().version.to_string()), copyright: app.config().bundle.copyright.clone(), ..Default::default() };
    let own = SubmenuBuilder::new(app, channel::NAME)
        .text("change-server", "Switch Server…")
        .text("computer", "This Computer…")
        .text("shortcut", "Keyboard Shortcut…")
        .text("licenses", "Licenses")
        .separator()
        .text("updates", "Updates…")
        .about(Some(about))
        .separator()
        .item(&item("close", "Close Window", "CmdOrCtrl+W")?)
        .item(&item("quit", "Quit", "CmdOrCtrl+Q")?)
        .build()?;
    let _ = OWN.set((own.clone(), MenuItemBuilder::with_id("update", "").build(app)?));
    let edit = SubmenuBuilder::new(app, "Edit").cut().copy().paste().select_all().build()?;
    let view = SubmenuBuilder::new(app, "View")
        .item(&item("reload", "Reload", "CmdOrCtrl+R")?)
        .separator()
        .item(&item("zoom-normal", "Actual Size", "CmdOrCtrl+0")?)
        .item(&item("zoom-in", "Zoom In", "CmdOrCtrl+=")?)
        .item(&item("zoom-out", "Zoom Out", "CmdOrCtrl+-")?)
        .build()?;
    MenuBuilder::new(app).items(&[&own, &edit, &view]).build()
}

fn main() {
    let context = tauri::generate_context!();
    #[cfg(not(target_os = "macos"))]
    {
        let link = std::env::args().nth(1).and_then(|text| Url::parse(&text).ok());
        if !system::first(&context.config().identifier, link.as_ref()) {
            return;
        }
        link.iter().for_each(shell::early);
    }
    let app = tauri::Builder::default()
        .invoke_handler(tauri::generate_handler![
            shell::about,
            shell::own_view,
            shell::own_open,
            shell::own_place,
            shell::own_name,
            shell::own_places,
            shell::own_again,
            shell::own_change,
            shell::own_shortcut,
            shell::connect,
            shell::unread,
            shell::notify,
            shell::switch_server,
            shell::own_forget_server,
            shell::own_answer,
            shell::own_online,
            shell::own_folders,
            shell::own_choose,
            shell::own_allow,
            shell::own_forbid,
            shell::own_rules,
            shell::own_typed,
            shell::own_save,
            shell::own_limits,
            shell::own_save_limits,
            shell::own_quit,
            shell::own_setup,
            shell::own_help,
            shell::own_key,
            shell::own_save_key,
            shell::own_delete_key,
            shell::own_updates,
            shell::own_backups,
            shell::own_open_backup,
            shell::own_forgotten,
            shell::own_service,
            shell::own_service_key,
            shell::own_typed_service,
            shell::own_save_service,
            shell::own_remove_service,
            shell::own_coding,
            shell::own_connect_tool,
            shell::own_codex,
            shell::own_answer_tool,
            shell::own_disconnect_tool
        ])
        .menu(menu)
        .on_menu_event(|app, event| match event.id().as_ref() {
            "change-server" => shell::change_server(app),
            "computer" => shell::show_computer(app),
            "backups" => shell::show_backups(app),
            "forgotten" => shell::show_forgotten(app),
            "shortcut" => shell::choose_shortcut(app),
            "licenses" => shell::open_licenses(app),
            #[cfg(not(target_os = "macos"))]
            "open" => shell::come_back(app),
            #[cfg(not(target_os = "macos"))]
            "close" => shell::close(app),
            #[cfg(not(target_os = "macos"))]
            "quit" => bar::leave(app),
            "updates" => shell::show_updates(app),
            "update" => updates::go(app),
            "reload" => shell::reload(app),
            "zoom-normal" => shell::zoom(app, None),
            "zoom-in" => shell::zoom(app, Some(1)),
            "zoom-out" => shell::zoom(app, Some(-1)),
            _ => {}
        })
        .setup(|app| {
            let file = app.path().app_config_dir()?.join("settings.json");
            app.manage(shell::Shell::new(file));
            app.manage(computer::Computer::default());
            app.manage(local::Local::default());
            app.manage(folders::Folders::default());
            app.manage(setup::Setup::default());
            app.manage(key::Key::default());
            app.manage(service::Service::default());
            app.manage(coding::Coding::default());
            app.manage(notices::Limit::default());
            app.manage(saving::Saves::default());
            updates::start(app.handle());
            saving::clean(app.handle());
            #[cfg(not(target_os = "macos"))]
            system::listen(app.handle());
            notices::listen(app.handle());
            bar::start(app.handle());
            computer::start(app.handle());
            shell::listen(app.handle());
            quiet::listen(app.handle());
            show_here_entries(app.handle());
            shell::start(app.handle());
            Ok(())
        })
        .on_window_event(|window, event| {
            let page = window.app_handle().get_webview_window(window.label());
            match (event, page) {
                // Closing the workspace keeps the app and its connection. A click on its icon shows it again.
                (WindowEvent::CloseRequested { api, .. }, _) if window.label().starts_with("workspace-") => {
                    api.prevent_close();
                    #[cfg(target_os = "macos")]
                    let _ = window.hide();
                    #[cfg(not(target_os = "macos"))]
                    bar::close(window.app_handle(), window.label());
                }
                #[cfg(not(target_os = "macos"))]
                (WindowEvent::CloseRequested { .. }, _) if window.label() == "own" => bar::own_closes(window.app_handle()),
                // Destroyed, and not CloseRequested: a window can also end in other ways.
                (WindowEvent::Destroyed, _) if window.label() == "own" => shell::own_closed(window.app_handle()),
                (WindowEvent::Focused(true) | WindowEvent::ThemeChanged(_), Some(page)) => shell::paint(&page),
                _ => {}
            }
        })
        .build(context)
        .expect("the app didn't start");
    #[cfg(target_os = "macos")]
    let app = {
        let mut app = app;
        if quiet::QUIET {
            app.set_activation_policy(tauri::ActivationPolicy::Prohibited); // Tauri would make it a normal app again
        }
        app
    };
    app.run(|app, event| match event {
        // The hidden check closes its window, which must not end the app.
        RunEvent::ExitRequested { api, code: None, .. } => api.prevent_exit(),
        #[cfg(target_os = "macos")]
        RunEvent::Reopen { .. } => shell::come_back(app),
        #[cfg(target_os = "macos")]
        RunEvent::Opened { urls } => urls.iter().take(1).for_each(|link| shell::follow(app, link)),
        RunEvent::Exit => {
            let alone = computer::quit(app);
            let alone = local::quit(app) && alone; // after the runner, which still tells the server something
            updates::finish(app, alone);
        }
        _ => {}
    });
}
