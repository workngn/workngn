//! What only Windows needs. A second start of the app doesn't open a second one: it hands its link to the first,
//! which shows itself, and ends.
use crate::{quiet::QUIET, shell};
use std::{
    ffi::c_void,
    mem::size_of,
    sync::OnceLock,
    thread,
    time::{Duration, Instant},
};
use tauri::{AppHandle, Url, image::Image};
use windows::{
    Win32::{
        Foundation::{ERROR_ALREADY_EXISTS, GetLastError, HWND, LPARAM, LRESULT, WPARAM},
        System::{
            Com::{COINIT_APARTMENTTHREADED, COINIT_DISABLE_OLE1DDE, CoInitializeEx, CoUninitialize},
            DataExchange::COPYDATASTRUCT,
            LibraryLoader::GetModuleHandleW,
            Threading::CreateMutexW,
        },
        UI::{
            Shell::{SetCurrentProcessExplicitAppUserModelID, ShellExecuteW},
            WindowsAndMessaging::{
                AllowSetForegroundWindow, CreateWindowExW, DefWindowProcW, FindWindowExW, GetWindowThreadProcessId,
                HWND_MESSAGE, RegisterClassW, SMTO_ABORTIFHUNG, SW_SHOWNORMAL, SendMessageTimeoutW, WINDOW_EX_STYLE, WINDOW_STYLE,
                WM_COPYDATA, WNDCLASSW,
            },
        },
    },
    core::{HSTRING, PCWSTR, Result, w},
};

/// Marks our own messages, because other programs can send some of the same kind.
const OPEN: usize = 0x574b_474e;
const LONGEST: usize = 4096;

static APP: OnceLock<AppHandle> = OnceLock::new();

/// Whether this is the only running Workngn of this person. If not, the other one shows itself, with this link.
pub fn first(name: &str, link: Option<&Url>) -> bool {
    let name = HSTRING::from(name);
    unsafe {
        // The installer gives the same name to the entry in the start menu. So the taskbar and the notifications know the app.
        let _ = SetCurrentProcessExplicitAppUserModelID(&name);
        // Only for this person's session. It stays open until the app ends, whatever way that is.
        let mine = CreateMutexW(None, false, &HSTRING::from(format!("Local\\{name}")));
        if mine.is_ok() && GetLastError() == ERROR_ALREADY_EXISTS {
            hand_over(&name, link.map_or("", Url::as_str));
            return false;
        }
        if let Err(e) = ear(&name) {
            eprintln!("a second start won't find this one: {e}");
        }
    }
    true
}

/// A window that nobody sees. It only gets messages.
unsafe fn ear(name: &HSTRING) -> Result<()> {
    unsafe {
        let own = GetModuleHandleW(None)?.into();
        let class = WNDCLASSW { lpfnWndProc: Some(heard), hInstance: own, lpszClassName: PCWSTR(name.as_ptr()), ..Default::default() };
        if RegisterClassW(&class) == 0 {
            return Err(windows::core::Error::from_thread());
        }
        CreateWindowExW(WINDOW_EX_STYLE(0), name, w!(""), WINDOW_STYLE(0), 0, 0, 0, 0, Some(HWND_MESSAGE), None, Some(own), None)?;
    }
    Ok(())
}

unsafe fn hand_over(name: &HSTRING, link: &str) {
    let end = Instant::now() + Duration::from_secs(5);
    loop {
        // The other one may be so new that it has no window yet.
        if let Ok(other) = unsafe { FindWindowExW(Some(HWND_MESSAGE), None, name, None) } {
            let data = COPYDATASTRUCT { dwData: OPEN, cbData: link.len() as u32, lpData: link.as_ptr().cast_mut().cast::<c_void>() };
            unsafe {
                let mut program = 0;
                GetWindowThreadProcessId(other, Some(&mut program));
                // The person has just clicked on this start, so the other one may come to the front.
                let _ = AllowSetForegroundWindow(program);
                let heard = SendMessageTimeoutW(other, WM_COPYDATA, WPARAM(0), LPARAM(&raw const data as isize), SMTO_ABORTIFHUNG, 5000, None);
                if heard.0 == 0 {
                    eprintln!("Workngn is already open, but it doesn't answer.");
                }
            }
            return;
        }
        if Instant::now() > end {
            return eprintln!("Workngn is already open, but it can't be found.");
        }
        thread::sleep(Duration::from_millis(50));
    }
}

unsafe extern "system" fn heard(window: HWND, message: u32, from: WPARAM, what: LPARAM) -> LRESULT {
    if message != WM_COPYDATA || what.0 == 0 {
        return unsafe { DefWindowProcW(window, message, from, what) };
    }
    // Safe, because the system copies the data into this program and keeps it until this function returns.
    let data = unsafe { &*(what.0 as *const COPYDATASTRUCT) };
    let length = data.cbData as usize;
    if data.dwData != OPEN || length > LONGEST {
        return LRESULT(0);
    }
    let text = if length == 0 || data.lpData.is_null() { &[][..] } else { unsafe { std::slice::from_raw_parts(data.lpData.cast::<u8>(), length) } };
    // Every program of this person can send this, like a link on a website. So it's checked in the same way.
    opened(std::str::from_utf8(text).ok().and_then(|text| Url::parse(text).ok()));
    LRESULT(1)
}

pub fn listen(app: &AppHandle) {
    let _ = APP.set(app.clone());
}

fn opened(link: Option<Url>) {
    let Some(app) = APP.get().cloned() else {
        return link.iter().for_each(shell::early); // still starting, so its window comes anyway
    };
    // Later, because the other program waits until this one has answered.
    thread::spawn(move || {
        let own = app.clone();
        let _ = app.run_on_main_thread(move || match link {
            Some(link) => shell::follow(&own, &link),
            None => shell::come_back(&own),
        });
    });
}

/// Runs something in a thread of its own that may use the system's windows. They wait there for the person.
pub fn apart(work: impl FnOnce() + Send + 'static) {
    thread::spawn(move || unsafe {
        let ready = CoInitializeEx(None, COINIT_APARTMENTTHREADED | COINIT_DISABLE_OLE1DDE);
        work();
        if ready.is_ok() {
            CoUninitialize();
        }
    });
}

/// Opens an https address in the person's normal browser. The tests only want to hear it.
pub fn browse(to: &Url) {
    let to = to.to_string();
    if QUIET {
        return eprintln!("not opened in the browser: {to}");
    }
    open(to);
}

/// Opens an address or a file of ours in the program that the person chose for it.
pub fn open(to: String) {
    apart(move || {
        let end = unsafe { ShellExecuteW(None, w!("open"), &HSTRING::from(&to), None, None, SW_SHOWNORMAL) };
        if end.0 as usize <= 32 {
            eprintln!("not opened: {to}");
        }
    });
}

/// A dot for the app's icon in the taskbar. Windows has no place for a number there.
pub fn dot() -> Image<'static> {
    const SIZE: usize = 16;
    let mut colors = Vec::with_capacity(SIZE * SIZE * size_of::<u32>());
    for place in 0..SIZE * SIZE {
        let from_middle = |at: usize| at as f64 - (SIZE - 1) as f64 / 2.0;
        let far = from_middle(place % SIZE).hypot(from_middle(place / SIZE));
        let color = if far < 5.5 { [0x23, 0x29, 0x3a] } else { [255; 3] }; // white around it, for every taskbar
        colors.extend(color);
        colors.push(((8.0 - far).clamp(0.0, 1.0) * 255.0) as u8);
    }
    Image::new_owned(colors, SIZE as u32, SIZE as u32)
}
