//! The keys that bring the app to the front from any program. Off until the person chooses some.
use global_hotkey::{
    GlobalHotKeyEvent, GlobalHotKeyManager, HotKeyState,
    hotkey::{Code, HotKey, Modifiers},
};
use std::cell::RefCell;
use tauri::AppHandle;

thread_local! {
    // The system wants all of this on the main thread. Tauri runs our requests and the setup there.
    static KEYS: RefCell<Option<(GlobalHotKeyManager, HotKey)>> = const { RefCell::new(None) };
}

/// Reads keys such as "Control+Alt+KeyK". The error is a sentence for the person.
pub fn read(text: &str) -> Result<HotKey, &'static str> {
    const UNCLEAR: &str = "Press a letter, a number, an F key, an arrow or Space together with the other keys.";
    let mut held = Modifiers::empty();
    let mut keys = text.split('+').collect::<Vec<_>>();
    let key = keys.pop().unwrap_or_default();
    for name in keys {
        held |= match name {
            "Control" => Modifiers::CONTROL,
            "Alt" => Modifiers::ALT,
            "Shift" => Modifiers::SHIFT,
            "Super" => Modifiers::META,
            _ => return Err(UNCLEAR),
        };
    }
    // Volume and media keys would make macOS ask for the right to watch every key. So only these.
    let number = |start: &str| key.strip_prefix(start).and_then(|n| n.parse::<u8>().ok());
    let letter = key.strip_prefix("Key").is_some_and(|k| k.len() == 1 && k.as_bytes()[0].is_ascii_uppercase());
    let arrow = matches!(key, "ArrowUp" | "ArrowDown" | "ArrowLeft" | "ArrowRight" | "Space");
    if !(letter || arrow || number("Digit").is_some_and(|n| n < 10) || number("F").is_some_and(|n| (1..=12).contains(&n))) {
        return Err(UNCLEAR);
    }
    // With one of them alone, everyday keys such as Command+C would stop working everywhere.
    if held.bits().count_ones() < 2 {
        return Err(if cfg!(target_os = "macos") { "Hold at least two of Control, Option, Shift and Command." } else if cfg!(target_os = "windows") { "Hold at least two of Control, Alt, Shift and the Windows key." } else { "Hold at least two of Control, Alt, Shift and Super." });
    }
    Ok(HotKey::new(Some(held), key.parse::<Code>().map_err(|_| UNCLEAR)?))
}

/// Listens for these keys from now on, instead of the ones before. None turns it off.
pub fn listen(app: &AppHandle, text: Option<&str>) -> Result<(), &'static str> {
    let new = text.map(read).transpose()?;
    KEYS.with_borrow_mut(|keys| {
        if new.is_some() && new == keys.as_ref().map(|(_, old)| *old) {
            return Ok(());
        }
        let Some(new) = new else {
            *keys = None; // dropping the manager ends it
            return Ok(());
        };
        // Such a desktop never tells the app about the keys, and the library wouldn't notice.
        #[cfg(target_os = "linux")]
        if std::env::var_os("WAYLAND_DISPLAY").is_some() || std::env::var_os("DISPLAY").is_none() {
            return Err(crate::channel::of(
                "Your desktop doesn't let apps choose such keys. In its keyboard settings, add a shortcut of your own with the command workngn.",
                "Your desktop doesn't let apps choose such keys. In its keyboard settings, add a shortcut of your own with the command workngn-beta.",
                "Your desktop doesn't let apps choose such keys. In its keyboard settings, add a shortcut of your own with the command workngn-canary.",
                "Your desktop doesn't let apps choose such keys. In its keyboard settings, add a shortcut of your own with the command workngn-pull.",
            ));
        }
        const FAILED: &str = "These keys can't be used. Another program may have them already.";
        let manager = GlobalHotKeyManager::new().map_err(|_| FAILED)?;
        manager.register(new).map_err(|_| FAILED)?;
        *keys = Some((manager, new));
        let app = app.clone();
        GlobalHotKeyEvent::set_event_handler(Some(move |event: GlobalHotKeyEvent| {
            if event.state() == HotKeyState::Pressed {
                crate::shell::come_back(&app);
            }
        }));
        Ok(())
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn accepts_only_keys_that_nobody_needs_every_day() {
        for fine in ["Control+Alt+KeyK", "Alt+Shift+Space", "Shift+Super+Digit0", "Control+Alt+Shift+Super+F12", "Control+Alt+ArrowUp"] {
            assert!(read(fine).is_ok(), "{fine}");
        }
        for refused in [
            "Super+KeyC", "KeyA", "Shift+Shift+KeyA", "", "Control+Alt", "Control+Alt+Tab", "Control+Alt+AudioVolumeUp",
            "Control+Alt+Keyk", "Control+Alt+Key", "Control+Alt+F13", "Control+Alt+Digit10", "Fn+Alt+KeyA",
        ] {
            assert!(read(refused).is_err(), "{refused}");
        }
    }
}
