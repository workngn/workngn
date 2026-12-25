# The desktop app

One app that shows the workspace in its own window, tells people when something needs them, and keeps their computer connected. It's a thin shell around the page: [note 0007](decisions/0007-tauri.md) says why it uses Tauri.

**What works today, on a Mac:** choosing a server, signing in, staying signed in, links that open in the browser, saving files, `workngn://` links that open a page in the app, notifications, a number on the icon, a shortcut that brings the app to the front, connecting this computer, folders and rules for agents, and an icon in the menu bar. You can build an installer yourself. There is no download yet. Windows and Linux aren't tried yet.

## The files

Everything is in `desktop/`. The Rust shell is in `src/`, the app's own small pages are in `pages/`, and the attacks on it are in `test/`.

| File | What it does |
|---|---|
| `src/address.rs` | Decides about every address: typed, clicked, in a link or in the settings file. It needs no window, so it has the most tests |
| `src/shell.rs` | The windows, what a page may do, and the requests |
| `src/settings.rs` | Remembers the server, the zoom and the shortcut |
| `src/computer.rs` | Starts, watches and stops the runner, and reads its messages |
| `src/folders.rs` | The folders for agents, the rules for each of them, and the limits for all. The runner checks and saves them |
| `src/setup.rs` | Whether Git and Claude Code are there |
| `src/saving.rs`, `src/picker.rs` | Ask where to save a file, and which folder to use |
| `src/notices.rs` | Notifications: short, plain and at most five in a minute |
| `src/bar.rs` | The icon in the menu bar, and the question before quitting |
| `src/shortcut.rs` | The keys that bring the app to the front |
| `src/quiet.rs` | Shows every window. In the test build, nobody sees them |
| `src/main.rs` | The menu, and what closing and quitting do |

The runner is a program of its own beside the app. It has the computer's key and starts the agents. [How the desktop app talks to the runner](architecture.md#how-the-desktop-app-talks-to-the-runner) lists their messages.

## What the page can ask

The page comes from the server that the person chose. Inside the app, `window.__TAURI_INTERNALS__` exists, and the page can make four requests with its `invoke`:

| Request | What it does | What it can't do |
|---|---|---|
| `about` | Answers `version`, `connected` (this computer belongs to this server) and `canConnect` (show the button only then) | Say anything about another server |
| `connect` | Answers `code` and `secondsLeft`, or fails with a sentence. The page enters the code for the signed-in person. Then the app's own window asks that person. Call it only after a click: the app allows five tries in 10 minutes | Say yes, or learn the answer. The page sees the computer in its list |
| `unread` with `{ count }` | Shows a number on the app's icon, at most 999. 0 removes it, together with all notifications. Send it after every page load, and 0 when the person signs out. When they lose a channel, send 0, wait for the answer, then send the real number | Show a text there |
| `notify` with `{ title, text, page }` | Shows a notification: at most 80 characters for the title and 200 for the text, without formatting. A click opens `page`, which starts with `/w/`. The first one makes the Mac ask the person. It fails if they said no, or after five in a minute | Lead to another server |

The page's side is in [desktopApp.ts](../web/src/desktopApp.ts).

**A link into the app** is the page's address with `workngn://` in front instead of `https://`. Only addresses with `/w/` work, and only for the server chosen in the app.

## What the app protects

**What:** the person's sign-in, the key of their computer, their files, and the right to say yes for them.
**From whom:** a page from the server, also a hostile one. It may show anything, but it may not reach the computer. Then names that others choose, and `workngn://` links from any website.

**Two locks:** Tauri allows a request only for the right window and address (`capabilities/own.json`, and `add_capability` in `src/shell.rs`). Then the app looks again, in `page_of` and `is_own`. `build.rs` lists every request that exists.

| On a Mac | Where | Who can read it |
|---|---|---|
| Server, zoom, shortcut | `~/Library/Application Support/ai.workngn.desktop/settings.json` | Nothing in it is secret. The address is checked again at every start |
| The sign-in, a cookie | `~/Library/WebKit/ai.workngn.desktop/`. Every server has a store of its own | The person's account on the Mac |
| The computer's key, the allowed folders and their rules | `~/Library/Application Support/workbench-runner/` | Only this person. The runner writes it, and the app never reads the key |

**A server can put a file on the computer in only one way:**

1. The app refuses the download and opens the Mac's own window for saving. It says which server offers the file and how its name ends. There is one question at a time, at most five in a minute, and none while the window is hidden.
2. After a yes, the app asks the server whether the file is there, so that an error page never becomes the file. Then the web engine fetches the same address again, with a number that counts once and for two minutes.
3. The file comes into `~/Library/Caches/ai.workngn.desktop/downloads/`, gets the Mac's mark for files from the internet, and only then moves to the chosen place. A half file is deleted. It replaces a file only if that one was already there when the person said yes.

## Rules

- **The page gets these four requests and no more.** A fifth needs a decision first, and goes into `test/attack.mjs`.
- **Never leave out `on_permission_request`.** Without it, Tauri gives a page the camera and the microphone.
- **No secrets in the app's own pages.** A page from a server can read them as text.
- **Nothing from a server can approve anything.** Connecting the computer, approving a folder and choosing rules and limits happen only in the app's own window.
- **The question about a folder shows everything:** project, workspace, server, the whole path, the folder until now, who else can use an agent on this computer, and that the project's own scripts can run with the person's rights. Never cut a path. Let it wrap, and refuse one that is too long to show. Put each part of a path in its own `<bdi>`, because otherwise Hebrew or Arabic names swap places. A yes counts only for the question on the screen, and only after a second.
- **The question about rules shows every choice in full, and below it what a yes exposes.** The words of the risks come from the runner. The button to save comes after all of them. What can't be shown exactly can't be saved.
- **No product logic in Rust.** It belongs in the page, the server or the runner. Everything also works in a browser, except what needs the app by nature.
- **For a new window,** use `quiet::build` and `quiet::front`, never `show` or `set_focus`. Otherwise tests disturb whoever works at the computer.
- **No Tauri plugin where a small library is enough.** A plugin can add requests that a page could try. So the shortcut, the notifications and the icon in the menu bar use the system's own parts.
- **After every update of Tauri,** run `make desktop-check` and look at its two tests about quitting while an agent works, because we add our own answer to a part of Tauri's code. Then press Tab through the sign-in page with "Keyboard navigation" off in the Mac's settings. No automatic test covers that.
- **Follow Tauri's [security reports](https://github.com/tauri-apps/tauri/security/advisories),** and update soon after each one.

## Build and check it

You need a Mac, Go, Rust 1.101.0 and Tauri's own tool. Together with what a build leaves behind, that takes about 2 GB. Nothing else in the project needs Rust.

1. Install Rust with [rustup](https://rustup.rs), the "minimal" profile. The scripts also find it in `~/.local/toolchains/rust`.
2. Get Tauri's tool: `cd desktop/tool && pnpm install --frozen-lockfile --ignore-workspace`

| Command | What it does |
|---|---|
| `make desktop-check` | The Rust tests, a build under another name, the attacks on it, and connecting, allowing folders and choosing rules with a pretend runner. About 4 minutes. Only one at a time on a computer, because every copy uses the same test app |
| `desktop/build.sh test` | Only the Rust tests |
| `desktop/build.sh app` | Builds the app into `desktop/target/release/bundle/macos/` |
| `desktop/build.sh installer` | The same, and packs it into one file in `desktop/target/installer/`. It's for the kind of Mac that builds it: `apple` for Apple's own processors, `intel` for the others |
| `desktop/build.sh attack && node --test desktop/test/attack.mjs` | Only the attacks |
| `desktop/check.sh front` | One test that works only in front. It takes the screen for some seconds |
| `node desktop/icons/make.mjs`, `node desktop/installer-background/make.mjs` | Draw the icons and the picture behind the installer again, after the logo changes |

Run `make desktop-check` after every change in `desktop/`, or to the colors, parts or fonts in `web/src/design/`. `make check` leaves it out, because it needs a Mac and Rust. On GitHub, a maintainer starts "Desktop app" under "Actions" by hand.

**The attacks** start the real app, as "Workngn Test" with settings of its own, and let it open a hostile server on this computer. The page tries every request, files, the camera, new windows, other servers, and links that lead elsewhere, and reports what worked. Your own app and its sign-in aren't touched, and no browser opens.

**The tests don't disturb whoever works at the computer.** The test build only runs in the background: it has no icon, its windows are fully transparent, and clicks go through them. `test/watch.js` looks ten times a second which app is in front. If it's ever the test app, that is ended at once and the check fails. The switch is `WORKNGN_TEST_QUIET`. It counts only while the app is built, and `build.sh app` removes it.

**Only by hand:** the app follows the page's colors only while its window is in front. After a change of `keep_painted` in `src/shell.rs`, run `desktop/check.sh front`.

## Sign the installer

Without a certificate, the file ends with `-unsigned.dmg`, and the Mac blocks the app until the person allows it in the system settings. To sign it, you need a membership in Apple's Developer Program:

1. Make a "Developer ID Application" certificate in Xcode's settings under Accounts.
2. Let the keychain keep the sign-in for Apple's check. The command asks for everything else: `xcrun notarytool store-credentials workngn`
3. Build with both names:

   ```bash
   WORKNGN_SIGN_AS="Developer ID Application: …" WORKNGN_NOTARY=workngn desktop/build.sh installer
   ```

For a release, put `WORKNGN_VERSION=0.1.0` in front, so that the runner inside says its number too. The script stops if the app has another one.

The script then signs the app and the file, sends the file to Apple for its automatic check, and attaches the answer. **This part has never run,** because the project has no certificate yet.

## What is missing before the first download

- A review of everything that a page from a server can reach in the app
- The signing, and updates that install themselves
- A place to keep an API key for Claude Code
- Windows and Linux
