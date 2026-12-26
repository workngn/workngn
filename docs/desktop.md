# The desktop app

One app that shows the workspace in its own window, tells people when something needs them, and keeps their computer connected. It's a thin shell around the page: [note 0007](decisions/0007-tauri.md) says why it uses Tauri.

**What works today, on a Mac:** choosing a server, signing in, staying signed in, links that open in the browser, saving files, `workngn://` links that open a page in the app, notifications, a number on the icon, a shortcut that brings the app to the front, connecting this computer, folders and rules for agents, and an icon in the menu bar. You can build an installer yourself. There is no download yet. The app can update itself, but this is switched off until our update key exists.

**On Linux** the same works, as a `.deb` package for Debian and Ubuntu, for x64 and ARM64. [More below](#on-linux).

**On Windows** there is an installer, but agents can't work there yet. Nobody has tried it on a real computer. [More below](#on-windows).

## The files

Everything is in `desktop/`. The Rust shell is in `src/`, the app's own small pages are in `pages/`, and the attacks on it are in `test/`.

| File | What it does |
|---|---|
| `src/address.rs` | Decides about every address: typed, clicked, in a link or in the settings file. It needs no window, so it has the most tests |
| `src/shell.rs` | The windows, what a page may do, and the requests |
| `src/settings.rs` | Remembers the server, the zoom and the shortcut |
| `src/computer.rs` | Starts, watches and stops the runner, and reads its messages |
| `src/local.rs` | Starts, watches and stops the server on this computer, for people who use Workngn alone |
| `src/folders.rs` | The folders for agents, the rules for each of them, and the limits for all. The runner checks and saves them |
| `src/setup.rs` | Whether Git and Claude Code are there |
| `src/key.rs` | Takes the person's API key for Claude Code, Kimi or OpenCode from the field to the runner, and has it deleted |
| `src/service.rs` | Which AI service answers OpenCode, and with which model. The runner checks and saves it |
| `src/coding.rs` | Which AI programs are on this computer, and which of them agents may use. The runner looks, asks and saves |
| `src/saving.rs`, `src/picker.rs` | Ask where to save a file, and which folder to use |
| `src/notices.rs` | Notifications: short, plain and at most five in a minute |
| `src/bar.rs` | The icon in the menu bar, and the question before quitting |
| `src/shortcut.rs` | The keys that bring the app to the front |
| `src/channel.rs` | What differs between Workngn, Workngn Beta and Workngn Canary |
| `src/updates.rs` | Looks for a new version, checks it, and installs it when the app quits |
| `update-key.pub`, `update-key-beta.pub`, `update-key-canary.pub` | The public half of the update key of each app. Without it, that app has no updates |
| `pack-update.mjs` | Packs an app into the file for updates |
| `update.mjs` | Signs the updates of a release |
| `sign-channel.mjs` | Signs the updates of a beta or a canary, in a job on GitHub |
| `src/quiet.rs` | Shows every window. In the test build, nobody sees them |
| `src/linux.rs` | Only on Linux: talks to the desktop over its bus, and keeps a second start from opening a second app |
| `src/windows.rs` | Only on Windows: keeps a second start from opening a second app, and opens the browser |
| `src/main.rs` | The menu, and what closing and quitting do |

The runner is a program of its own beside the app. It has the computer's key and starts the agents. [How the desktop app talks to the runner](architecture.md#how-the-desktop-app-talks-to-the-runner) lists their messages.

## What the page can ask

The page comes from the server that the person chose. Inside the app, `window.__TAURI_INTERNALS__` exists, and the page can make five requests with its `invoke`:

| Request | What it does | What it can't do |
|---|---|---|
| `about` | Answers `version`, `connected` (this computer belongs to this server), `canConnect` (show the button only then), `links` (the first part of the links that open this app) and `canSwitch` (the app knows `switch_server`) | Say anything about another server |
| `connect` | Answers `code` and `secondsLeft`, or fails with a sentence. The page enters the code for the signed-in person. Then the app's own window asks that person. Call it only after a click: the app allows five tries in 10 minutes | Say yes, or learn the answer. The page sees the computer in its list |
| `unread` with `{ count }` | Shows a number on the app's icon, at most 999. On Linux, only some desktops show it. 0 removes it, together with all notifications. Send it after every page load, and 0 when the person signs out. When they lose a channel, send 0, wait for the answer, then send the real number | Show a text there |
| `notify` with `{ title, text, page }` | Shows a notification: at most 80 characters for the title and 200 for the text, without formatting. A click opens `page`, which starts with `/w/`. The first one makes the Mac ask the person. It fails if they said no, or after five in a minute | Lead to another server |
| `switch_server` | Opens the list of servers in the app's own window, for "Switch server" in the menu behind the person's name. It fails if the person isn't using the page's window, or if the app's own window is open already | Learn what is in the list, or what the person does there |

The page's side is in [desktopApp.ts](../web/src/desktopApp.ts).

**A link into the app** is the page's address with `workngn://` in front instead of `https://`. Only addresses with `/w/` work, and only for the server chosen in the app. After a sign-in at a connected tool, the person's browser comes back with [such a link](architecture.md#how-an-owner-signs-in-to-a-tool).

## What the app protects

**What:** the person's sign-in, the key of their computer, their files, and the right to say yes for them.
**From whom:** a page from the server, also a hostile one. It may show anything, but it may not reach the computer. Then names that others choose, and `workngn://` links from any website.

**Two locks:** Tauri allows a request only for the right window and address (`capabilities/own.json`, and `add_capability` in `src/shell.rs`). Then the app looks again, in `page_of` and `is_own`. `build.rs` lists every request that exists.

| On a Mac | Where | Who can read it |
|---|---|---|
| Server, the servers from before, zoom, shortcut, the switch for updates | `~/Library/Application Support/ai.workngn.desktop/settings.json` | Nothing in it is secret. The address is checked again at every start |
| The sign-in, a cookie | `~/Library/WebKit/ai.workngn.desktop/`. Every server has a store of its own | The person's account on the Mac |
| The computer's key, the allowed folders and their rules | `~/Library/Application Support/workbench-runner/` | Only this person. The runner writes it, and the app never reads the key |

**A server can put a file on the computer in only one way:**

1. The app refuses the download and opens the Mac's own window for saving. It says which server offers the file and how its name ends. There is one question at a time, at most five in a minute, and none while the window is hidden.
2. After a yes, the app asks the server whether the file is there, so that an error page never becomes the file. Then the web engine fetches the same address again, with a number that counts once and for two minutes. If the server fails right between the two, the answer has another name or another size than the file. Then nothing is saved.
3. The file comes into `~/Library/Caches/ai.workngn.desktop/downloads/`, gets the Mac's mark for files from the internet, and only then moves to the chosen place. A half file is deleted. If nothing arrives for two minutes, the person hears that the file didn't come.
4. It replaces a file only if that one was already there when the person said yes. Otherwise it moves only to a free name, in one step. On another disk, a copy with the name `.workngn-…` lies beside the place first. A note in `downloads/` says where, so that the next start can remove it if the app ended in the middle.

## Rules

- **The page gets these five requests and no more.** A sixth needs a decision first, and goes into `test/attack.mjs`.
- **Never leave out `on_permission_request`.** Without it, Tauri gives a page the camera and the microphone.
- **No secrets in the app's own pages.** A page from a server can read them as text.
- **Nothing from a server can approve anything.** Connecting the computer, approving a folder and choosing rules and limits happen only in the app's own window.
- **The question about a folder shows everything:** project, workspace, server, the whole path, the folder until now, who else can use an agent on this computer, and that the project's own scripts can run with the person's rights. Never cut a path. Let it wrap, and refuse one that is too long to show. Put each part of a path in its own `<bdi>`, because otherwise Hebrew or Arabic names swap places. A yes counts only for the question on the screen, and only after a second.
- **The question about rules shows every choice in full, and below it what a yes exposes.** The words of the risks come from the runner. The button to save comes after all of them. What can't be shown exactly can't be saved.
- **The API key goes from its field to the runner and nowhere else.** The field is emptied when the key is sent and when the window shows something else. The key is never in `View`, in an error or in a log, and no button shows it. It counts only for the question on the screen, which says whether it is for Claude Code or Kimi, and only from the app's own window. What the runner says about costs and where the key lies is shown in full, or there is no form. Deleting asks first.
- **The AI service for OpenCode appears only if the runner can start OpenCode.** The question shows the address as the runner would save it, and all risks in full, or nothing can be saved. If the key of OpenAI or Google is missing, the form leads to the window for it. Then it opens again with what the person had typed.
- **A coding tool is connected only after its own question.** "Connect all" shows one question after the other. Each shows the name, the version, the problem and all risks in full, or that tool can't be connected. The list offers only what the runner calls `ready`. Disconnecting asks first. Going away from a question is no yes, and what already got one stays connected.
- **No product logic in Rust.** It belongs in the page, the server or the runner. Everything also works in a browser, except what needs the app by nature.
- **For a new window,** use `quiet::build` and `quiet::front`, never `show` or `set_focus`. Otherwise tests disturb whoever works at the computer.
- **No Tauri plugin where a small library is enough.** A plugin can add requests that a page could try. So the shortcut, the notifications and the icon in the menu bar use the system's own parts. The library for updates is Tauri's, but never registered as a plugin.
- **After every update of Tauri,** run `make desktop-check` and look at its two tests about quitting while an agent works, because we add our own answer to a part of Tauri's code. Then press Tab through the sign-in page with "Keyboard navigation" off in the Mac's settings. No automatic test covers that.
- **Follow Tauri's [security reports](https://github.com/tauri-apps/tauri/security/advisories),** and update soon after each one.

## Build and check it

You need a Mac (or [Linux](#on-linux) or [Windows](#on-windows)), Go, Rust 1.101.0 and Tauri's own tool. Together with what a build leaves behind, that takes about 2 GB. Nothing else in the project needs Rust.

1. Install Rust with [rustup](https://rustup.rs), the "minimal" profile. The scripts also find it in `~/.local/toolchains/rust`.
2. Get Tauri's tool: `cd desktop/tool && pnpm install --frozen-lockfile --ignore-workspace`

| Command | What it does |
|---|---|
| `make desktop-check` | The Rust tests, a build under another name, the attacks on it, connecting, allowing folders, choosing rules, saving an API key and choosing an AI service with a pretend runner, and updates. About 6 minutes. Two copies of the project can do this at the same time, because each has a test app with a name and settings of its own |
| `desktop/build.sh test` | Only the Rust tests |
| `desktop/build.sh app` | Builds the app into `desktop/target/release/bundle/macos/`. Without [our small Postgres](postgres.md#in-the-desktop-app), it lacks Workngn on this computer |
| `desktop/build.sh installer` | The same, always with Postgres, and packs it into one file in `desktop/target/installer/`. It's for the kind of Mac that builds it: `apple` for Apple's own processors, `intel` for the others |
| `desktop/build.sh attack && node --test desktop/test/attack.mjs` | Only the attacks |
| `desktop/check.sh front` | One test that works only in front. It takes the screen for some seconds |
| `node desktop/icons/make.mjs`, `node desktop/installer-background/make.mjs` | Draw the icons and the picture behind the installer again, after the logo changes |

Run `make desktop-check` after every change in `desktop/`, or to the colors, parts or fonts in `web/src/design/`. `make check` leaves it out, because it needs Rust. On GitHub, a pull request that can break the app builds it for one kind of Mac and one of Linux, and each night builds all. The Mac app of a pull request is put together quickly, so it's larger than the real one (`WORKNGN_QUICK`). The attacks on a Mac run only here, or when a maintainer starts "Desktop app" under "Actions" by hand.

**The attacks** start the real app, as "Workngn Test" with settings of its own, and let it open a hostile server on this computer. The page tries every request, files, the camera, new windows, other servers, and links that lead elsewhere, and reports what worked. Your own app and its sign-in aren't touched, and no browser opens.

**The tests don't disturb whoever works at the computer.** The test build only runs in the background: it has no icon, its windows are fully transparent, and clicks go through them. `test/watch.js` looks ten times a second which app is in front. If it's ever the test app, that is ended at once and the check fails. The switch is `WORKNGN_TEST_QUIET`. It counts only while the app is built, and `build.sh app` removes it.

**While the Mac's screen is locked,** no window goes away, whatever an app does. So the two tests that wait for that are skipped then, and say so with `NOT TESTED`. Run the check again with an open screen before a release.

**Only by hand:** the app follows the page's colors only while its window is in front. After a change of `keep_painted` in `src/shell.rs`, run `desktop/check.sh front`.

## Workngn, Workngn Beta and Workngn Canary

They are three apps from the same code, and can stand beside each other. **The ending of `WORKNGN_VERSION` alone decides which one a build makes**, so a number can never land in the wrong app:

| | Workngn | Workngn Beta | Workngn Canary |
|---|---|---|---|
| `WORKNGN_VERSION` | `0.1.0`, or `0.1.0-rc.1` to rehearse | `0.1.0-beta.3` | `0.1.0-canary.812` |
| Identifier, and so its settings and sign-in | `ai.workngn.desktop` | `ai.workngn.desktop.beta` | `ai.workngn.desktop.canary` |
| Links | `workngn://` | `workngn-beta://` | `workngn-canary://` |
| The runner's folder, with the computer's key, copies and limits | `workbench-runner` | `workbench-runner-beta` | `workbench-runner-canary` |
| The runner's program | `workngn-runner` | `workngn-runner-beta` | `workngn-runner-canary` |
| Installer for the Mac | `Workngn-…` | `Workngn-Beta-…` | `Workngn-Canary-…` |
| Installer for Windows | `Workngn_…` | `Workngn-Beta_…` | `Workngn-Canary_…` |
| Its folder on Windows, in `%LOCALAPPDATA%` | `Workngn` | `Workngn Beta` | `Workngn Canary` |
| Asks for updates at `workngn.ai` | `/desktop/updates.json` | `/desktop/beta/updates.json` | `/desktop/canary/updates.json` |

- **Each is a computer of its own** for the server, with limits of its own. An agent's work in one doesn't count in the other.
- **The test build of a pull request is a fourth app,** for example `Workngn Pull Request 549` from `0.1.0-pull.549`. Its windows and its menu show that name. It has its own identifier, links (`workngn-pull://`) and runner, and never touches the data of the others: [On one computer](architecture.md#workngn-on-one-computer). Two pull requests share the settings of the app and the runner, but neither what people wrote nor what the page remembers of it. It looks like Workngn Canary in the Dock, and never updates itself. Only the workflow "Test build" makes one: [Test builds](release.md#test-builds).
- **No agent reaches the folders of any of them.** Every build protects all four: `internal/runner/keyplaces`.
- **The number for the system:** Apple gets `100.812` as the number of the build of `0.1.0-canary.812`. It only grows: `0.2.0-beta.1` is `200.1`. In the package for Debian, `-` becomes `~`, because `0.1.0-beta.1` would count as newer than `0.1.0` there. Windows gets the whole version as text, which its list of apps shows. The number that Windows keeps for programs has room for digits and points only, so it's `0.1.0.0` for all of them.

## On this computer

**Only on a Mac so far.** The apps for Linux and Windows ask for a team's address, as before.

People can use Workngn alone, without a server of a team. The app starts the server program that is packed beside it, shows its page, and stops it when somebody quits. [local.rs](../desktop/src/local.rs) does that. The app starts `workngn-server local --app <Postgres folder>`, and both talk like the app and the runner: one JSON object on each line.

**What the first page does:**

- **One click on "Use it on this computer" is enough.** A new account gets the full name of the Mac's account. The app asks for a name only if there is none, if it's longer than 80 characters, or if a workspace was here before and now has no account. Tests take the name from a file, never the real one.
- **If a remembered address doesn't answer,** it stays remembered. One of this computer, such as `localhost`, leads to the first page with "Try again". A team's server keeps a page that says it can't be reached, with a button for the workspace on this computer. The app never switches by itself, because that would look as if all messages were gone.
- **"Switch Server…" in the menu** shows this computer and the servers that somebody has opened with this app. They are in `servers` in the settings, the latest first. Taking one out of the list only removes its address there: its data is on that server, and its sign-in stays in the store of that address.
- **The app never looks for a Workngn on this computer.** It opens only the server that it started itself, or an address that a person entered. Another program could answer at a port.

| From the server | Fields |
|---|---|
| `starting`, `stopping` | |
| `updating`: a new version changes the data first, which can take minutes. The app says so and waits | |
| `ready` | `address`, and `account`: `none`, `name` for one that only the app can open, or `password` |
| `signIn`: a page that signs this person in once | `link` |
| `nameAgain`, `signInFailed` | `text` for people |
| `passwordNeeded`: the account has a password by now, or none belongs to this computer | |
| `account`: the account got a password | `account` |
| `forgotten`: a page that opens the account or sets a new password, once | `link` |
| `notForgotten` | `reason`: `noAccount` if no account with a password belongs to this computer, and `text` for people |
| `opening`: a backup takes the place of the data. Then `backupOpened`, or `backupNotOpened` with a `text`, which the app shows before the workspace opens as it was | |
| `backups`, `backupSaved`, `backupNotSaved`, see [Architecture](architecture.md#how-the-desktop-app-talks-to-the-server-on-the-same-computer) | |
| `running`: somebody else has started it | `address`. The app opens it, and doesn't stop it. No other line follows |
| `ended`, otherwise always the last line | `reason`, and `text` for people |

- **To the server:** `{"kind":"signIn","name":"Ana"}` for a new account, the same without a name at every later start, and `{"kind":"stop"}`. For an account with a password, the app only opens the address. A closed input means stop too, so nothing is left over if the app crashes.
- **Reasons with words of their own in the app:** `diskFull`, `noRights`, `portsTaken`, `agentsWork`, `tooNew`, `broken` and `busy`, when the server from before still saves. For any other, the app says only that it didn't start, and shows the `text`. After `crashed`, or if a running server ends without a reason, the app says that it has stopped, and the next start repairs what is left.
- **After `stopping`, or when the server's output closes, the workspace's window is gone at once.** Another program could take the same address, and the open page would send it this person's sign-in. A new window comes only after a new `ready`.
- **A link can sign somebody in.** The app opens it only if it leads to the address from `ready`, and writes it down nowhere. The address must be `127.0.0.1` with a port. A page that another link asked for comes right after it.
- **At the very first start, no agent may be able to work here.** After `agentsWork`, the app stops its own runner if no agent works, tries once more, and starts the runner again after `ready`.
- **"Backups…" in the menu** is there only for whoever uses Workngn on this computer. The page saves a backup, shows where it is and lists all of them. To open one, the app asks first, stops the server and starts it once with that backup. It never does this while an agent works on this computer.
- **"Forgot Your Password…" in the menu** is there only while the server that the app started runs, and only for an account with a password. The app's own window then offers "Open my account" and "Choose a new password", and sends `{"kind":"openAccount"}` or `{"kind":"newPassword"}`. No page of a workspace can ask for either. The start of the app never does, so whoever signed out stays signed out. The app drops an answer that nobody asked for.
- **Quitting** waits up to 3 seconds. If the server needs longer to save, it goes on by itself. An update is installed only once it has ended.
- **What the app has inside for it:** the server with the page, beside the app's own program, and [our small Postgres](postgres.md) in `Contents/Resources/postgres`. They make it about 32 MB larger, 47 MB in all, and the download about 12 MB, 20 MB in all.
- **Two tests use the real server:** `test/packed.mjs` goes through the test app, from the name to quitting, with a made-up home folder. `test/packed-server.sh` starts the server inside a finished app, and on GitHub then the app itself, which has to open that Workngn signed in. It runs for each installer for the Mac, and again after a real signing. Only the click on "Use it on this computer" is left for a person to try. Both use Workngn's own port, 8470, so quit a Workngn that runs on this computer first.
- **To switch it on,** `build.sh` sets `WORKNGN_LOCAL` when it packs the server: `yes`, or `later` for a system where the app only says that it doesn't work yet. Without it, the app asks for a team's address, as before.

## On Linux

The package is for Debian and Ubuntu: Ubuntu 22.04, Debian 12 or something newer. There is none for other systems. The app draws the page with the system's own web engine, WebKitGTK 4.1.

| What | How it works | When the desktop can't do it |
|---|---|---|
| The icon in the panel | A click opens its menu: what this computer does, open, "This Computer…" and quit. It has a dot while an agent works | GNOME without an extension shows none. Then the first closing of the window asks "Keep running" or "Quit Workngn", and says if there are no notifications either. Opening the app again shows the window |
| Closing the window | Hides it, and agents go on | Without the desktop's bus, a second start couldn't find the first. So closing quits, and asks first while an agent works |
| Notifications | Through the desktop's own. A click opens the page | The app says so once, at the latest when the window is opened again. The page still shows everything in the inbox |
| The number on the icon | Ubuntu's dock and KDE show it | Other desktops ignore it. The page still shows the number |
| Saving a file, choosing a folder | Windows of GTK, with the whole question in them | |
| The keys that bring the app to the front | Only with X11 | With Wayland, the app's window says that they don't work there |

- **Every server has a folder of its own** for its sign-in, in `~/.local/share/ai.workngn.desktop/servers/`. Only this person can open it. The settings are in `~/.config/ai.workngn.desktop/`.
- **To build it,** you need a Linux computer with the packages that [the job on GitHub](../.github/workflows/desktop-linux.yml) installs. `desktop/build.sh installer` makes the `.deb`.
- **To check it,** run `desktop/check.sh` there. It brings its own screen, which exists only in memory, so nobody sees a window.
- **What was tried on 2026-12-25,** in containers with a screen in memory: on ARM64 the checks, and the package with a real server on Ubuntu 22.04, Ubuntu 24.04 and Debian 12. For x64, the package was only built, and its programs started. Not tried yet: a real desktop such as GNOME or KDE, Wayland, the page on x64 and the job on GitHub.
- **A hidden page stays awake:** after 8 minutes with the window closed, a notification came within 2 seconds.
- **For a release,** [the job that makes a version](release.md) builds the packages too. To try only them, start "Desktop app for Linux" under "Actions" on GitHub by hand. The packages then wait beside the run for 14 days.

## On Windows

The installer is for Windows 10 and 11 on x64. It installs the app only for the person who opens it, into `%LOCALAPPDATA%\Workngn`, and needs no administrator. The app draws the page with the system's WebView2. Microsoft's own setup for it is inside the installer, for a computer where it's missing.

**Agents can't work on Windows yet.** The runner is inside, but it refuses to connect the computer and says why, and "This Computer…" shows that sentence. Three things are missing: starting and ending an agent with everything it started, a sandbox around it, and the copies and records of its work.

| What | How it works |
|---|---|
| The icon beside the clock | A click opens the app, and the right button opens its menu. Windows may keep it behind the small arrow |
| Closing the window | Hides it. The first time, the app says so, and how to find it again |
| Notifications | Windows' own. A click opens the page, also after the app has ended |
| Unread messages | A dot on the app's icon in the taskbar. Windows has no place for a number |
| Pages of other servers | Tauri asks the app only where the page itself goes. So `src/windows.rs` also asks the web engine about frames and every document, before the first page loads |
| Saving a file | The file gets Windows' mark for files from the internet, so Windows warns before it opens a program |

- **Every server has a folder of its own** for its sign-in, in `%LOCALAPPDATA%\ai.workngn.desktop\servers\`. The settings are in `%APPDATA%\ai.workngn.desktop\`.
- **The job "Desktop app for Windows"** on GitHub builds the installer, looks into it, installs it, lets the installed app open a server and a link to another website, removes it, and runs the tests. It runs for each change of the app and every night, and somebody can start it by hand under "Actions". The tests take long, so a pull request runs them only if it changes what Windows alone uses. The installer and a picture of the app then wait beside the run for 14 days. A release doesn't have the Windows app yet.
- **To build or check it yourself,** you need Git Bash, Go, Node, Rust 1.101.0 and Microsoft's C++ Build Tools. `desktop/check.sh` shows its windows there, so run it on a computer that nobody uses.
- **Workngn Beta and Workngn Canary** are built in the same way, and [stand beside Workngn](#workngn-workngn-beta-and-workngn-canary). `canary.yml` and `beta.yml` start the same job for theirs. Nobody gets that installer yet: it isn't signed, so it only waits beside the run, and a fault in this job doesn't hold up the canary or the beta.
- **When the job runs the tests,** it builds a second app and keeps it installed and open the whole time: Workngn Canary, or Workngn Beta beside a canary. `test/install.ps1` checks that each link opens only its own app, and that installing and removing one leaves the other as it was.
- **It isn't signed.** Windows says "Windows protected your PC", and the person must choose "More info" and "Run anyway". Where Smart App Control is on, or in some companies, they can't open it at all.
- **Tried so far:** the code was checked against Windows' own interfaces on another system. Only the job on GitHub starts the app on a real Windows. By hand, nobody has tried the windows for files, the notifications, the shortcut, the icon beside the clock, or how it all looks.

## Sign the installer

This is for the Mac.


Without a certificate, the file ends with `-unsigned.dmg`, and the Mac blocks the app until the person allows it in the system settings. To sign it, you need a membership in Apple's Developer Program:

1. Make a "Developer ID Application" certificate in Xcode's settings under Accounts.
2. Let the keychain keep the sign-in for Apple's check. The command asks for everything else: `xcrun notarytool store-credentials workngn`
3. Build with both names:

   ```bash
   WORKNGN_SIGN_AS="Developer ID Application: …" WORKNGN_NOTARY=workngn desktop/build.sh installer
   ```

For a release, put `WORKNGN_VERSION=0.1.0` in front, so that the runner inside says its number too. The script stops if the app has another one.

The script then signs every program and library in the app, and the app itself, sends it to Apple for its automatic check, and attaches the answer. It does the same with the installer. At the end, `desktop/check-signed.sh` stops if a Mac would refuse the file. **This part has never run,** because the project has no certificate yet.

On GitHub, [a job of its own](release.md#sign-the-mac-app) signs the finished installer with `desktop/sign.sh`, and the runners that people download without the app with `desktop/sign-runners.sh`, so that the certificate never lies where the libraries of others are built.
## Updates

[Note 0008](decisions/0008-updates.md) says how updates work and why. The app looks at `https://workngn.ai/desktop/updates.json`, which doesn't exist yet. A beta and a canary have [their own address](#workngn-workngn-beta-and-workngn-canary) and their own key, and take only versions with their own ending. The build stops if two of the apps have the same key.

**The updates of a beta and a canary are signed on GitHub,** because those versions publish themselves. `desktop/build.sh installer` packs the file for updates beside the installer. A job then runs `desktop/sign-channel.mjs`, which uses only Node, signs the files of both kinds of Mac and writes the list. It signs only files with the checksums that the build gave, and only a version of this project. Both also have to end with the number of the run on GitHub, so nobody can choose it. It can't sign for Workngn. [How the owner makes the two keys](release.md#the-keys-of-beta-and-canary). The addresses of these two may send the app on to another https address, never to http.

**Without a key, updates are switched off:** the app asks nobody, and "Updates…" says that this build doesn't update itself.

**The key is made once, by the owner alone,** before the first download. No agent and no computer of GitHub ever gets the secret half.

1. Make it, and choose a long password: `node desktop/tool/node_modules/@tauri-apps/cli/tauri.js signer generate -w <a file outside this project>`
2. Keep copies of the file and the password in two safe places, and try once to sign something with a copy.
3. Put the one line of the `.pub` file into `desktop/update-key.pub`, and commit that.

**For each release,** the owner signs the updates on their own Mac: [Let the apps update themselves](release.md#let-the-apps-update-themselves). All three files belong to the release on GitHub, and our website shows a copy of `updates.json`.

**What the app can't do by itself, it says:**

| Where | What happens |
|---|---|
| Opened straight from the downloaded file | It asks to be moved to the Applications folder |
| In a folder where the person may not write | It links to the download page |
| An update that couldn't be installed | The old version stays, and the app links to the download page instead of trying again |
| A new version that needs a newer macOS | It links to the download page |
| Linux and Windows | It links to the download page |

**The tests** make a key for one build, update copies of the test app from a server on this computer, and delete the key: `test/updates.mjs`.

## What is missing before the first download

- A review of everything that a page from a server can reach in the app
- The signing, and the update key
- A place to keep an API key for Claude Code or Kimi. The app's window for them is ready and appears once the runner has a place, for Kimi also only once it can start Kimi
- A test on real Linux desktops, such as GNOME and KDE
- Windows: a try on a real computer, the signing, and agents
