//! The Workngn app: a thin shell around the page of a team's own server.
#![cfg_attr(not(debug_assertions), windows_subsystem = "windows")]

mod address;
mod bar;
mod computer;
mod folders;
mod notices;
mod picker;
mod quiet;
mod saving;
mod settings;
mod setup;
mod shell;
mod shortcut;

use tauri::{
    AppHandle, Manager, RunEvent, WindowEvent,
    menu::{AboutMetadata, Menu, MenuBuilder, MenuItemBuilder, SubmenuBuilder},
};

fn menu(app: &AppHandle) -> tauri::Result<Menu<tauri::Wry>> {
    let item = |id: &str, text: &str, keys: &str| MenuItemBuilder::with_id(id, text).accelerator(keys).build(app);
    let about = AboutMetadata { name: Some("Workngn".into()), ..Default::default() };
    let own = SubmenuBuilder::new(app, "Workngn")
        .about(Some(about))
        .separator()
        .text("change-server", "Change Address…")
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

fn main() {
    let app = tauri::Builder::default()
        .invoke_handler(tauri::generate_handler![
            shell::about,
            shell::own_view,
            shell::own_open,
            shell::own_again,
            shell::own_change,
            shell::own_shortcut,
            shell::connect,
            shell::unread,
            shell::notify,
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
            shell::own_help
        ])
        .menu(menu)
        .on_menu_event(|app, event| match event.id().as_ref() {
            "change-server" => shell::change_server(app),
            "computer" => shell::show_computer(app),
            "shortcut" => shell::choose_shortcut(app),
            "licenses" => shell::open_licenses(app),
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
            app.manage(folders::Folders::default());
            app.manage(setup::Setup::default());
            app.manage(notices::Limit::default());
            app.manage(saving::Saves::default());
            saving::clean(app.handle());
            notices::listen(app.handle());
            bar::start(app.handle());
            computer::start(app.handle());
            shell::listen(app.handle());
            quiet::listen(app.handle());
            shell::start(app.handle());
            Ok(())
        })
        .on_window_event(|window, event| {
            let page = window.app_handle().get_webview_window(window.label());
            match (event, page) {
                // On a Mac, closing the workspace keeps the app and its connection. A click on its icon shows it again.
                (WindowEvent::CloseRequested { api, .. }, _) if window.label().starts_with("workspace-") => {
                    api.prevent_close();
                    let _ = window.hide();
                }
                // Destroyed, and not CloseRequested: a window can also end in other ways.
                (WindowEvent::Destroyed, _) if window.label() == "own" => shell::own_closed(window.app_handle()),
                (WindowEvent::Focused(true) | WindowEvent::ThemeChanged(_), Some(page)) => shell::paint(&page),
                _ => {}
            }
        })
        .build(tauri::generate_context!())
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
        RunEvent::Exit => computer::quit(app),
        _ => {}
    });
}
