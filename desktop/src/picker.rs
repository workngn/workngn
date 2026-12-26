//! The system's own windows for choosing a folder and for saving a file. They use libraries that Tauri brings along anyway.
use tauri::WebviewWindow;

/// The test app can't click in the system's window, so its build names a folder. The real one never has this.
const TEST: Option<&str> = option_env!("WORKNGN_TEST_FOLDER");

/// Calls `chosen` with the full path. If the person cancels, nothing happens. The error is a sentence for them.
pub fn folder(window: &WebviewWindow, message: &str, chosen: impl FnOnce(String) + Send + 'static) -> Result<(), &'static str> {
    if let Some(folder) = TEST {
        chosen(folder.into());
        return Ok(());
    }
    #[cfg(target_os = "macos")]
    return mac(window, message, chosen).ok_or("The window for choosing a folder didn't open. Quit Workngn, open it again and try once more.");
    #[cfg(target_os = "linux")]
    return linux_choose(window, message, None, chosen).ok_or("The window for choosing a folder didn't open. Quit Workngn, open it again and try once more.");
    #[cfg(target_os = "windows")]
    return windows_choose(window, message, None, chosen).ok_or("The window for choosing a folder didn't open. Quit Workngn, open it again and try once more.");
}

#[cfg(target_os = "macos")]
fn mac(window: &WebviewWindow, message: &str, chosen: impl FnOnce(String) + 'static) -> Option<()> {
    use objc2::{ClassType, MainThreadMarker, msg_send, rc::Retained};
    use objc2_app_kit::{NSModalResponse, NSModalResponseOK, NSOpenPanel, NSWindow};
    use objc2_foundation::NSString;
    use std::cell::Cell;

    MainThreadMarker::new()?;
    let parent = window.ns_window().ok()?;
    // Not NSOpenPanel::openPanel, which ends the app when there is no panel. That can happen after the app
    // was replaced by a newer version while it was open.
    let panel: Option<Retained<NSOpenPanel>> = unsafe { msg_send![NSOpenPanel::class(), openPanel] };
    let panel = panel?;
    panel.setCanChooseFiles(false);
    panel.setCanChooseDirectories(true);
    panel.setAllowsMultipleSelection(false);
    panel.setMessage(Some(&NSString::from_str(message)));
    panel.setPrompt(Some(&NSString::from_str("Choose")));
    let (own, chosen) = (panel.clone(), Cell::new(Some(chosen)));
    let done = block2::RcBlock::new(move |answer: NSModalResponse| {
        let path = (answer == NSModalResponseOK).then(|| own.URLs().firstObject()?.path()).flatten();
        if let (Some(path), Some(chosen)) = (path, chosen.take()) {
            chosen(path.to_string());
        }
    });
    // Safe, because Tauri's window is an NSWindow and lives until this function returns. The system keeps it afterwards.
    let parent = unsafe { &*parent.cast::<NSWindow>() };
    panel.beginSheetModalForWindow_completionHandler(parent, &done);
    Some(())
}

/// Asks where to save a file. `chosen` gets the full path, and nobody calls it if the person cancels. It is
/// dropped as soon as the window is gone. The system itself asks before a file is replaced.
pub fn save(window: &WebviewWindow, message: &str, name: &str, chosen: impl FnOnce(String) + Send + 'static) -> Option<()> {
    if TEST.is_some() {
        return test_save(window, name, chosen);
    }
    #[cfg(target_os = "macos")]
    return mac_save(window, message, name, chosen);
    #[cfg(target_os = "linux")]
    return linux_choose(window, message, Some(name), chosen);
    #[cfg(target_os = "windows")]
    return windows_choose(window, message, Some(name), chosen);
}

/// With a name, it asks where to save a file, and otherwise for a folder. The system's window waits in a thread of
/// its own, so that the app goes on.
#[cfg(target_os = "windows")]
fn windows_choose(window: &WebviewWindow, message: &str, name: Option<&str>, chosen: impl FnOnce(String) + Send + 'static) -> Option<()> {
    use ::windows::Win32::Foundation::{ERROR_CANCELLED, HWND};

    let parent = window.hwnd().ok()?.0 as usize;
    let (own, message, name) = (window.clone(), message.to_owned(), name.map(str::to_owned));
    crate::windows::apart(move || {
        let answer = unsafe { windows_ask(HWND(parent as *mut _), &message, name.as_deref()) };
        let app = own.clone();
        let _ = app.run_on_main_thread(move || match answer {
            Ok(path) => chosen(path),
            Err(e) if e.code() == ERROR_CANCELLED.to_hresult() => drop(chosen),
            Err(e) => {
                drop(chosen);
                eprintln!("the system's window failed: {e}");
                say(&own, "This didn't work", "The system's window for files didn't open, or this place can't be used. Try again.");
            }
        });
    });
    Some(())
}

#[cfg(target_os = "windows")]
unsafe fn windows_ask(parent: ::windows::Win32::Foundation::HWND, message: &str, name: Option<&str>) -> ::windows::core::Result<String> {
    use ::windows::{
        Win32::{
            System::Com::{CLSCTX_INPROC_SERVER, CoCreateInstance, CoTaskMemFree},
            UI::Shell::{
                Common::COMDLG_FILTERSPEC, FOLDERID_Downloads, FOS_FORCEFILESYSTEM, FOS_OVERWRITEPROMPT, FOS_PICKFOLDERS, FileOpenDialog, FileSaveDialog,
                IFileDialog, IFileDialogCustomize, IShellItem, KF_FLAG_DEFAULT, SHGetKnownFolderItem, SIGDN_FILESYSPATH,
            },
        },
        core::{HSTRING, Interface, w},
    };

    unsafe {
        let kind = if name.is_some() { &FileSaveDialog } else { &FileOpenDialog };
        let panel: IFileDialog = CoCreateInstance(kind, None, CLSCTX_INPROC_SERVER)?;
        let rules = if name.is_some() { FOS_OVERWRITEPROMPT } else { FOS_PICKFOLDERS };
        panel.SetOptions(panel.GetOptions()? | rules | FOS_FORCEFILESYSTEM)?;
        // The title can be cut off, so the whole sentence stands inside.
        panel.cast::<IFileDialogCustomize>()?.AddText(1, &HSTRING::from(message))?;
        if let Some(name) = name {
            panel.SetTitle(w!("Save File"))?;
            panel.SetFileTypes(&[COMDLG_FILTERSPEC { pszName: w!("All files"), pszSpec: w!("*.*") }])?;
            panel.SetFileName(&HSTRING::from(name))?;
            if let Ok(folder) = SHGetKnownFolderItem::<IShellItem>(&FOLDERID_Downloads, KF_FLAG_DEFAULT, None) {
                let _ = panel.SetDefaultFolder(&folder);
            }
        } else {
            panel.SetTitle(w!("Choose a Folder"))?;
            panel.SetOkButtonLabel(w!("Choose"))?;
        }
        panel.Show(Some(parent))?;
        let path = panel.GetResult()?.GetDisplayName(SIGDN_FILESYSPATH)?;
        let text = path.to_string();
        CoTaskMemFree(Some(path.0.cast()));
        Ok(text?)
    }
}

/// Says something, and goes on after the person has read it.
#[cfg(target_os = "windows")]
pub fn windows_say(window: &WebviewWindow, title: &str, text: &str, read: impl FnOnce() + Send + 'static) {
    use ::windows::{
        Win32::{Foundation::HWND, UI::WindowsAndMessaging::{MB_ICONINFORMATION, MB_OK, MessageBoxW}},
        core::HSTRING,
    };

    let Ok(parent) = window.hwnd() else { return };
    let (parent, title, text) = (parent.0 as usize, HSTRING::from(title), HSTRING::from(text));
    crate::windows::apart(move || {
        unsafe { MessageBoxW(Some(HWND(parent as *mut _)), &text, &title, MB_OK | MB_ICONINFORMATION) };
        read();
    });
}

/// With a name, it asks where to save a file, and otherwise for a folder.
#[cfg(target_os = "linux")]
fn linux_choose(window: &WebviewWindow, message: &str, name: Option<&str>, chosen: impl FnOnce(String) + 'static) -> Option<()> {
    use gtk::{FileChooserAction, FileChooserDialog, Label, ResponseType, prelude::*};
    use std::cell::Cell;

    let parent = window.gtk_window().ok()?;
    let (title, action, yes) = if name.is_some() { ("Save File", FileChooserAction::Save, "Save") } else { ("Choose a Folder", FileChooserAction::SelectFolder, "Choose") };
    let panel = FileChooserDialog::with_buttons(Some(title), Some(&parent), action, &[("Cancel", ResponseType::Cancel), (yes, ResponseType::Accept)]);
    // The desktop's own chooser has no place for a sentence, and a title can be cut off.
    let text = Label::new(Some(message));
    text.set_line_wrap(true);
    text.show();
    panel.set_extra_widget(&text);
    panel.set_default_response(ResponseType::Accept);
    panel.set_modal(true);
    panel.set_destroy_with_parent(true);
    panel.set_do_overwrite_confirmation(true);
    if let Some(name) = name {
        panel.set_current_name(name);
        if let Some(folder) = gtk::glib::user_special_dir(gtk::glib::UserDirectory::Downloads) {
            panel.set_current_folder(folder);
        }
    }
    let chosen = Cell::new(Some(chosen));
    panel.connect_response(move |panel, answer| {
        let chosen = chosen.take(); // also gone after a no
        let path = (answer == ResponseType::Accept).then(|| panel.filename()).flatten();
        unsafe { panel.destroy() }; // safe, because nobody uses it afterwards
        if let (Some(path), Some(chosen)) = (path.and_then(|path| path.into_os_string().into_string().ok()), chosen) {
            chosen(path);
        }
    });
    panel.show();
    Some(())
}

/// Asks something with two buttons, no and yes. Closing the question calls nothing.
#[cfg(target_os = "linux")]
pub fn ask(window: &WebviewWindow, title: &str, text: &str, (no, yes): (&str, &str), answered: impl FnOnce(bool) + 'static) {
    use gtk::{ButtonsType, DialogFlags, MessageDialog, MessageType, ResponseType, prelude::*};
    use std::cell::Cell;

    let Ok(parent) = window.gtk_window() else { return };
    let question = MessageDialog::new(Some(&parent), DialogFlags::MODAL | DialogFlags::DESTROY_WITH_PARENT, MessageType::Info, ButtonsType::None, title);
    question.set_secondary_text(Some(text));
    if !no.is_empty() {
        question.add_button(no, ResponseType::No);
    }
    question.add_button(yes, ResponseType::Yes);
    question.set_default_response(ResponseType::Yes);
    let answered = Cell::new(Some(answered));
    question.connect_response(move |question, answer| {
        unsafe { question.destroy() }; // safe, because nobody uses it afterwards
        if let (ResponseType::Yes | ResponseType::No, Some(answered)) = (answer, answered.take()) {
            answered(answer == ResponseType::Yes);
        }
    });
    question.show();
}

/// Writes down the question, and says no to names that start with "no".
fn test_save(window: &WebviewWindow, name: &str, chosen: impl FnOnce(String)) -> Option<()> {
    use std::io::Write;
    use tauri::Manager;
    let folder = window.app_handle().path().app_config_dir().ok()?.join("saved");
    std::fs::create_dir_all(&folder).ok()?;
    let mut asked = std::fs::OpenOptions::new().create(true).append(true).open(folder.join("asked")).ok()?;
    writeln!(asked, "{name}").ok()?;
    if !name.starts_with("no") {
        chosen(folder.join(name).to_str()?.into());
    }
    Some(())
}

#[cfg(target_os = "macos")]
fn mac_save(window: &WebviewWindow, message: &str, name: &str, chosen: impl FnOnce(String) + 'static) -> Option<()> {
    use objc2::{ClassType, MainThreadMarker, msg_send, rc::Retained};
    use objc2_app_kit::{NSModalResponse, NSModalResponseOK, NSSavePanel, NSWindow};
    use objc2_foundation::NSString;
    use std::cell::Cell;

    MainThreadMarker::new()?;
    let parent = window.ns_window().ok()?;
    // As above, there may be no panel.
    let panel: Option<Retained<NSSavePanel>> = unsafe { msg_send![NSSavePanel::class(), savePanel] };
    let panel = panel?;
    panel.setMessage(Some(&NSString::from_str(message)));
    panel.setNameFieldStringValue(&NSString::from_str(name));
    panel.setExtensionHidden(false); // the end of a name says whether it is a program
    let (own, chosen) = (panel.clone(), Cell::new(Some(chosen)));
    let done = block2::RcBlock::new(move |answer: NSModalResponse| {
        let chosen = chosen.take(); // also gone after a no
        let path = (answer == NSModalResponseOK).then(|| own.URL()?.path()).flatten();
        if let (Some(path), Some(chosen)) = (path, chosen) {
            chosen(path.to_string());
        }
    });
    // Safe for the same reason as above.
    let parent = unsafe { &*parent.cast::<NSWindow>() };
    panel.beginSheetModalForWindow_completionHandler(parent, &done);
    Some(())
}

/// Says something in a small window of the system.
pub fn say(window: &WebviewWindow, title: &str, text: &str) {
    if TEST.is_some() {
        use tauri::Manager;
        if let Ok(folder) = window.app_handle().path().app_config_dir() {
            let _ = std::fs::write(folder.join("said"), format!("{title}\n{text}"));
        }
        return;
    }
    #[cfg(target_os = "macos")]
    if let (Some(main), Ok(parent)) = (objc2::MainThreadMarker::new(), window.ns_window()) {
        let alert = objc2_app_kit::NSAlert::new(main);
        alert.setMessageText(&objc2_foundation::NSString::from_str(title));
        alert.setInformativeText(&objc2_foundation::NSString::from_str(text));
        // Safe for the same reason as above.
        let parent = unsafe { &*parent.cast::<objc2_app_kit::NSWindow>() };
        alert.beginSheetModalForWindow_completionHandler(parent, None);
    }
    #[cfg(target_os = "linux")]
    ask(window, title, text, ("", "OK"), |_| {});
    #[cfg(target_os = "windows")]
    windows_say(window, title, text, || {});
}
