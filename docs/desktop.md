# The desktop app

One app that shows the workspace in its own window, tells people when something needs them, and keeps their computer connected. It's a thin shell around the page: [note 0007](decisions/0007-tauri.md) says why it uses Tauri.

**On macOS 14 or newer:** switch servers, sign in and stay signed in, open outside HTTPS links in the browser and workspace links in the app, save files, get notifications and an unread count, set a shortcut, connect this computer and choose folders and rules for agents. The menu bar shows their status. The installer includes a server for one person. There's no public download yet. Updates are off until the app has its key.

**On Linux** there's a `.deb` for Debian and Ubuntu, x64 and ARM64. You need a server. The icon, notifications and shortcut depend on the desktop. [More below](#on-linux).

**On Windows** there's an installer for testing. You need a server and can't connect this computer for agents. [More below](#on-windows).

## The files

In `desktop/`, `src/` holds the Rust shell, `pages/` the app's own pages and `test/` the attacks and other checks.

| File | What it does |
|---|---|
| `src/address.rs` | Checks addresses, invitations, navigation and links. Names each server's store |
| `src/shell.rs` | The windows, what a page may do, and the requests |
| `src/settings.rs` | Remembers servers, local use, the window's place, zoom, shortcut, notices shown and update settings |
| `src/placement.rs` | Decides where the workspace's window fits on the screens that are there |
| `src/computer.rs` | Starts, watches and stops the runner, and reads its messages |
| `src/local.rs` | Starts, watches and stops the server on this computer, for people who use Workngn alone |
| `src/folders.rs` | The folders for agents, the rules for each of them, and the limits for all. The runner checks and saves them |
| `src/setup.rs` | Shows the runner's checks of programs, keys and AI service |
| `src/key.rs` | Passes keys for Claude Code, Kimi or OpenCode to the runner and requests deletion |
| `src/service.rs` | Which AI service answers OpenCode, and with which model. The runner checks and saves it |
| `src/coding.rs` | Which AI programs are on this computer, and which of them agents may use. The runner looks, asks and saves |
| `src/saving.rs`, `src/picker.rs` | The first checks and saves downloads. The second opens system dialogs for files and folders |
| `src/notices.rs` | Notifications: short, plain and at most five in a minute |
| `src/bar.rs` | The icon in the menu bar, and the question before quitting |
| `src/shortcut.rs` | The keys that bring the app to the front |
| `src/channel.rs` | What differs between Workngn, Workngn Beta and Workngn Canary |
| `src/updates.rs` | Checks for updates and installs one on a Mac when the person chooses to restart |
| `update-key.pub`, `update-key-beta.pub`, `update-key-canary.pub` | The public half of the update key of each app. Without it, that app has no updates |
| `pack-update.mjs` | Packs an app into the file for updates |
| `update.mjs` | Signs the updates of a release |
| `sign-channel.mjs` | Can sign Beta and Canary updates |
| `src/quiet.rs` | Builds and shows windows and keeps Mac tests in the background |
| `src/linux.rs` | Uses the desktop bus to pass links and second starts to the running app |
| `src/windows.rs` | Handles second starts, opens the browser, checks frame and document addresses and draws the unread dot |
| `src/main.rs` | Registers requests and handles menus, closing and quitting |
| `pages/index.html`, `pages/own.css`, `pages/own.js` | The app's forms and questions, their styles and the script that shows them and sends answers |

The runner beside the app holds the computer's key and manages agents. It connects on macOS and Linux. Only the Mac app of a version, a beta or a canary starts a coding tool, Claude Code. Your own builds and those of pull requests never do. [How the desktop app talks to the runner](architecture.md#how-the-desktop-app-talks-to-the-runner) lists their messages.

### Approving a ticket in the Codex pilot

In an experimental Mac build with the real Codex runner enabled, open **This Computer… → Check programs → Coding tools**. Connect Codex, allow it in the project’s rules and enter the ticket number. Before approving, check the workspace, server and who can start that ticket. The first approval opens the official sign-in in your browser. The desktop app receives no browser output. Start within 30 minutes. Charges may apply. See [the pilot requirements](architecture.md#trying-chatgpt-sign-in-in-a-development-build).

Choose **Forget Codex sign-in…** to revoke unused approvals and future feedback with that sign-in. Work already in progress continues. This option leaves separate ticket sign-ins alone.

Only the app’s own window can ask through the desktop bridge. The runner supplies a fresh challenge for each question, and the app returns it with the owner’s answer. This rejects stale replies. As with other local runner commands, programs running under the owner’s operating system account must be trusted.

## What the page can ask

Both pages use `window.__TAURI_INTERNALS__.invoke`. **Workspace** means only the chosen server in its workspace window. **App** means only the app's own page in its own window.

| Who | Request | What it does |
|---|---|---|
| Workspace | `about` | Returns `version`, `connected` for this server, `canConnect`, the link scheme `links` and `canSwitch`. Show Connect only if possible and disconnected |
| Workspace | `connect` | Returns `code` and `secondsLeft` or an error. The page enters the code. Only the app asks for approval. Request after a click, at most five new tries in ten minutes |
| Workspace | `unread` | Shows `count` up to 999 where supported, a dot on Windows. Send after load. Zero clears notifications too. Send zero at sign-out. After losing a channel, send zero and wait for the answer before restoring the count |
| Workspace | `notify` | Plain `title` (required, up to 80 characters) and `text` (up to 200), five per minute. A click opens `page` under `/w/` on this server. The Mac asks permission the first time |
| Workspace | `switch_server` | “Switch server” opens the list without returning it. The workspace must have focus and the app's own window must be closed |
| App | `own_view`, `own_shortcut`, `own_quit` | Reads the view, sets or clears the shortcut, or answers the quit question |
| App | `own_open`, `own_forget_server` | Opens an address or invite, or removes a previous address |
| App | `own_place`, `own_places` | Chooses local or team use, or returns to the choices |
| App | `own_name`, `own_again`, `own_change` | Submits a name, retries startup or edits the address |
| App | `own_answer`, `own_online`, `own_setup`, `own_help` | Answers the connection question, starts the runner, checks programs or opens help |
| App | `own_folders`, `own_choose`, `own_allow`, `own_forbid` | Shows or leaves folders, picks one, answers or revokes approval |
| App | `own_rules`, `own_typed`, `own_save` | Opens, submits and confirms project rules |
| App | `own_limits`, `own_save_limits` | Opens and submits computer limits |
| App | `own_key`, `own_save_key`, `own_delete_key` | Requests a key form, submits or deletes a key |
| App | `own_updates` | Shows or checks updates, changes automatic checks, restarts or opens the download page |
| App | `own_backups`, `own_open_backup` | Saves or locates a backup, or opens one |
| App | `own_forgotten` | Requests local account access or a password reset |
| App | `own_service`, `own_typed_service`, `own_save_service` | Opens, submits and confirms an OpenCode service |
| App | `own_remove_service`, `own_service_key` | Removes the service or asks for its key |
| App | `own_coding`, `own_connect_tool`, `own_answer_tool`, `own_disconnect_tool` | Lists tools, connects one or all, answers or disconnects |
| App | `own_codex` | In the development pilot, asks the owner to approve a ticket or forget a remembered sign-in. Only available for a connected Codex when the runner offers it |

The workspace uses [desktopApp.ts](../web/src/desktopApp.ts).

**A link into the app** replaces the server's scheme with [this build's scheme](#workngn-workngn-beta-and-workngn-canary), such as `workngn://`. Only paths starting with `/w/` on the chosen server work. After signing in to a connected tool, the browser returns by [such a link](architecture.md#how-an-owner-signs-in-to-a-tool).

## What the app protects

**What:** the person's sign-in, the key of their computer, their files, and the right to say yes for them.
**From whom:** a page from the server, also a hostile one. It may show anything, but it may not reach the computer. Then names that others choose, and `workngn://` links from any website.

**Two locks:** Tauri allows a request only for the right window and address (`capabilities/own.json`, and `add_capability` in `src/shell.rs`). Then the app looks again, in `page_of` and `is_own`. `build.rs` lists every request that exists.

| On a Mac | Where | Who can read it |
|---|---|---|
| Current and previous servers, local use, the window's place, zoom, shortcut, notices shown, automatic checks and failed update version | `~/Library/Application Support/ai.workngn.desktop/settings.json` | No secrets. The app checks addresses again before use |
| The sign-in, a cookie | `~/Library/WebKit/ai.workngn.desktop/`. Every server has a store of its own | The person's account on the Mac |
| The computer's key, the allowed folders and their rules | `~/Library/Application Support/workbench-runner/` | Only this person. The runner writes it, and the app never reads the key |

**Saving a download on a Mac:**

1. The app refuses the download and opens the Mac's save window. It names the host and, for extensions under 20 bytes, the extension. Only a visible window may ask, once at a time, at most five times a minute.
2. After a yes, the app checks the response headers. A failed HTTP status stops the save. The web engine fetches the address again with a number good once for two minutes. The app checks the offered name if the response named a file, and the size if it gave a length and an ETag without content encoding.
3. The file comes into `~/Library/Caches/ai.workngn.desktop/downloads/`, gets the Mac's mark for files from the internet, and only then moves to the chosen place. A half file is deleted. If the download stalls for two minutes, the person hears that the file didn't come.
4. It replaces a file only if that one was already there when the person said yes. Otherwise it moves only to a free name, in one step. On another disk, a copy with the name `.workngn-…` lies beside the place first. A note in `downloads/` says where, so that the next start can remove it if the app ended in the middle.

## Rules

- **The workspace page gets these five requests and no more.** A sixth needs a decision first, and goes into `test/attack.mjs`.
- **Never leave out `on_permission_request`.** Without it, Tauri gives a page the camera and the microphone.
- **No secrets in the app's own pages.** A page from a server can read them as text.
- **Nothing from a server can approve anything.** Connecting the computer, approving a folder and choosing rules and limits happen only in the app's own window.
- **The question about a folder shows everything:** project, workspace, server, the whole path, the folder until now, who else can use an agent on this computer, and that the project's own scripts can run with the person's rights. Never cut a path. Let it wrap, and refuse one that is too long to show. Put each part of a path in its own `<bdi>`, because otherwise Hebrew or Arabic names swap places. A yes counts only for the question on the screen, and only after a second.
- **The question about rules shows every choice in full, and below it what a yes exposes.** The words of the risks come from the runner. The button to save comes after all of them. What can't be shown exactly can't be saved.
- **The API key goes from its field to the runner and nowhere else.** The field is emptied when the key is sent and when the window shows something else. The key is never in `View`, in an error or in a log, and no button shows it. It counts only for the question on the screen, which says whether it is for Claude Code, Kimi or OpenCode (OpenAI or Google), and only from the app's own window. What the runner says about costs and where the key lies is shown in full, or there is no form. Deleting asks first.
- **The AI service for OpenCode appears only if the runner can start OpenCode.** The question shows the address as the runner would save it, and all risks in full, or nothing can be saved. If the key of OpenAI or Google is missing, the form leads to the window for it. Then it opens again with what the person had typed.
- **A coding tool is connected only after its own question.** "Connect all" shows one question after the other. Each shows the name, the version, the problem and all risks in full, or that tool can't be connected. Only tools the runner calls `ready` can be connected. Disconnecting asks first. Going away from a question is no yes, and what already got one stays connected.
- **No product logic in Rust.** It belongs in the page, the server or the runner. Everything also works in a browser, except what needs the app by nature.
- **For a new window,** use `quiet::build` and `quiet::front`, never `show` or `set_focus`. Otherwise tests disturb whoever works at the computer.
- **No Tauri plugin where a small library is enough.** A plugin can add requests that a page could try. So the shortcut, the notifications and the icon in the menu bar use system APIs or separate libraries. The library for updates is Tauri's, but never registered as a plugin.
- **After every update of Tauri,** run `make desktop-check` and look at the two tests about quitting while an agent works, because we add our own answer to a part of Tauri's code. Then press Tab through the sign-in page with "Keyboard navigation" off in the Mac's settings. No automatic test covers that.
- **Follow Tauri's [security reports](https://github.com/tauri-apps/tauri/security/advisories),** and update soon after each one.

## Build and check it

On a Mac, [Linux](#on-linux) or [Windows](#on-windows), use Go, Node, pnpm, Rust 1.101.0 and Tauri's tool.

1. Install Rust with [rustup](https://rustup.rs), the "minimal" profile. The scripts also find it in `~/.local/toolchains/rust`.
2. Get Tauri's tool: `cd desktop/tool && pnpm install --frozen-lockfile --ignore-workspace`, then return to the project folder.

| Command | What it does |
|---|---|
| `make desktop-check` | Rust tests, attacks on a separate test app, connection, folders, rules, keys, AI service and coding tools with a pretend runner, and updates. On a Mac it tests a pretend server too, and the real one with [Postgres](postgres.md#in-the-desktop-app) set up |
| `desktop/build.sh test` | Prepares the build and runs the Rust tests |
| `desktop/build.sh app` | On a Mac, builds the app into `desktop/target/release/bundle/macos/`. Without [our small Postgres](postgres.md#in-the-desktop-app), it lacks Workngn on this computer |
| `desktop/build.sh installer` | On a Mac, requires Postgres and writes a disk image to `desktop/target/installer/`. The host decides `apple` or `intel` unless building for Apple chips on Intel with `WORKNGN_FOR=apple` |
| `desktop/build.sh attack && node --test desktop/test/attack.mjs` | Only the attacks |
| `desktop/check.sh front` | One Mac test that works only in front. It takes the screen for some seconds |
| `node desktop/icons/make.mjs`, `node desktop/installer-background/make.mjs` | On a Mac with the page's test browser, redraw the icons and installer background |

Run `make desktop-check` after changes in `desktop/` or to colors, parts or fonts in `web/src/design/`. `make check` leaves it out. GitHub builds affected apps for one Mac (usually Intel), x64 Linux and x64 Windows on pull requests, and all targets nightly. Pull requests use a faster, larger Mac build (`WORKNGN_QUICK`). Mac attacks run locally or by hand under "Desktop app" in Actions.

**The attacks** start "Workngn Test" with its own identifier and settings. A hostile local page tries requests from both groups, files, the camera, new windows, other servers and links that lead elsewhere, and reports what worked.

**On a Mac, the quiet tests stay in the background.** The test build has no icon, its windows are fully transparent, and clicks go through them. `test/watch.js` looks ten times a second which app is in front. If it's ever the test app, that is ended at once and the check fails. The switch is `WORKNGN_TEST_QUIET`. It counts only while the app is built, and `build.sh app` removes it.

**With the Mac screen locked,** two tests skip with `NOT TESTED` and some window counts go unchecked. Run again unlocked before a release.

**Only by hand:** after changing `keep_painted` in `shell.rs`, run `desktop/check.sh front` on a Mac. The app checks the page's color every second while the workspace has focus.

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
| Update list | `https://workngn.ai/desktop/updates.json` | `https://workngn.ai/desktop/beta/updates.json` | `https://workngn.ai/desktop/canary/updates.json` |

- **Each is a computer of its own** for the server, with limits of its own. An agent's work in one doesn't count in the other.
- **The "Test build" workflow** can build a fourth app, such as `Workngn Pull Request 549` from `0.1.0-pull.549`. Its windows and menu show the number. It has its own identifier, links (`workngn-pull://`) and runner. Pull requests share app and runner settings but have separate [local data](architecture.md#workngn-on-one-computer) and page stores. It uses Canary's icon and never updates itself. [Test builds](release.md#test-builds).
- **No agent reaches the folders of any of them.** Every build protects all four: `internal/runner/keyplaces`.
- **System versions:** on a Mac, `0.1.0-canary.812` has build number `100.812`, and `0.2.0-beta.1` has `200.1`. Debian packages replace the first hyphen with a tilde so trial versions sort before the release. Windows lists the whole version as text.

## On this computer

**Only in Mac builds with the server.** Linux, Windows and other Mac builds ask for an address or invite link on first use.

The app starts the bundled server, shows its page and asks it to stop on quit. The stable app runs `workngn-server local --app <Postgres folder>`. Beta and Canary add `-beta` or `-canary` to the program name. Both sides send one JSON object per line.

**What the first page does:**

- **"Use it on this computer"** takes the Mac account's full name for a new account. The app asks for a name if it's empty, over 80 characters or rejected, or if a previous workspace now has no account. Quiet tests use a file.
- **If a remembered address doesn't answer,** it stays remembered. In builds with a local server, a loopback address such as `localhost` leads to the first page with "Try again". Otherwise the app shows why it couldn't connect and offers local use if available. It never switches by itself.
- **"Switch Server…"** lists the current team server (`server`), previous ones (`servers`, latest first) and this computer if available. Removing a previous address keeps its sign-in and server data.
- **The app doesn't scan ports.** It opens an address the person entered or one the bundled program reports, including a server already running.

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
| `notForgotten` | Optional `reason`: `noAccount` if no account with a password belongs to this computer, and `text` for people |
| `opening` | Then `backupOpened` or `backupNotOpened` with `reason` and `text`. On failure the person reads why before opening the unchanged workspace |
| `backups`, `backupSaved`, `backupNotSaved` | `kept` and `backups`, `backup`, or `reason` and `text`, respectively. See [Architecture](architecture.md#how-the-desktop-app-talks-to-the-server-on-the-same-computer) |
| `running`: somebody else has started it | `address`. The app opens it, and doesn't stop it. No other line follows |
| `ended`, otherwise always the last line | `reason`, and `text` for people |

- **To the server:** `{"kind":"signIn","name":"Ana"}` for a new account, `signIn` without a name for a name-only account. For a password account the app just opens the address. `backups` lists backups, `saveBackup` saves one. `{"kind":"stop"}` or closed input stops the server.
- **Faults with their own wording:** `diskFull`, `noRights`, `portsTaken`, `agentsWork`, `tooNew`, `broken`, `busy`, `signIn`, `notOpened`, `noAnswer` and `ended`. The last covers `crashed` and unexpected stops after `ready`. Other faults get a general message and the server's text.
- **When the app's server sends `stopping` or closes its output,** the app closes that workspace window. Another program could take the address. A server reported as `running` belongs to someone else and stays open.
- **A link can sign somebody in.** The app opens it only if it leads to the address from `ready`, and writes it down nowhere. The address must be `http://127.0.0.1` with a port. A page that another link asked for comes right after it.
- **On first start,** if `agentsWork` arrives within a minute, the app retries once if its idle runner stops within ten seconds. It restarts the runner after `ready` or a failed retry.
- **"Backups…"** is for local use. The app lists backups, saves one and shows it in Finder. Opening one requires confirmation and no working agent. The app stops its server and restarts it with `--open-backup` and the name. The server saves the current data first.
- **"Forgot Your Password…" in the menu** is there only while the server that the app started runs, and only for an account with a password. The app's own window then offers "Open my account" and "Choose a new password", and sends `{"kind":"openAccount"}` or `{"kind":"newPassword"}`. No page of a workspace can ask for either. The start of the app never does, so whoever signed out stays signed out. The app drops an answer that nobody asked for.
- **Quitting** waits up to three seconds for the server. It can finish saving on its own. An update needs a requested restart and both the server and the runner to stop.
- **Inside the Mac app:** the server with the page beside the app's program, and [our small Postgres](postgres.md) in `Contents/Resources/postgres`.
- **Two tests use the real server.** `test/packed.mjs` uses a temporary home and the test app on port 8470. Quit the local Workngn first. `test/packed-server.sh` starts the server inside a finished Mac app. With `app` on GitHub it also checks that the app opens signed in. [Each channel has its own port](architecture.md#workngn-on-one-computer).
- **Build switch:** `build.sh` sets `WORKNGN_LOCAL=yes` when packing the server. Only non-Mac test builds get `later`. Without it a fresh start asks for a team's address.

## On Linux

The package is for Debian and Ubuntu: Ubuntu 22.04, Debian 12 or something newer. There is none for other systems. The app draws the page with the system's own web engine, WebKitGTK 4.1.

| What | How it works | When the desktop can't do it |
|---|---|---|
| The icon in the panel | Its menu shows status, Open, "This Computer…" and Quit. A dot means an agent is working | Without an icon but with a way back, closing asks "Keep running" or "Quit Workngn" until you choose to keep running. It warns if notifications are missing too |
| Closing the workspace | Hides it and keeps the runner connected | If neither the icon nor the desktop bus can bring it back, closing quits and asks first if an agent is working |
| Notifications | Through the desktop's own. A click opens the page | The app explains a missed notification once. The page still shows everything in the inbox |
| The number on the icon | The app sends the count over the desktop bus | Only desktops that support it show it |
| Saving a file, choosing a folder | GTK dialogs. Linux adds no internet zone mark to downloads | |
| The keys that bring the app to the front | Only with X11 | With Wayland, the app's window says that they don't work there |

- **Every server has a folder of its own** for its sign-in, in `~/.local/share/ai.workngn.desktop/servers/`. Only this person can open it. The settings are in `~/.config/ai.workngn.desktop/`.
- **To build it,** you need a Linux computer with the packages that [the job on GitHub](../.github/workflows/desktop-linux.yml) installs. `desktop/build.sh installer` makes the `.deb`.
- **To check it,** run `desktop/check.sh` there. It brings its own screen, which exists only in memory, so nobody sees a window.
- **Checks:** GitHub runs them nightly on x64 and ARM64. The [Linux guide](guides/linux-app.md) records container tests. Real desktops such as GNOME and KDE and a Wayland session still need a try. With the workspace hidden, check notification timing too.
- **For a release,** [the job that makes a version](release.md) builds the packages too. To try only them, start "Desktop app for Linux" under "Actions" on GitHub by hand. The packages then wait beside the run for 14 days.

## On Windows

The installer targets Windows 10 and 11 on x64. It installs for the current user in `%LOCALAPPDATA%\Workngn`. It includes Microsoft's bootstrapper to download WebView2 if missing.

**Agents can't work on Windows yet.** The runner reports that this system is unsupported. "This Computer…" says "This version of the app can't connect it yet." Three things are missing: starting and ending an agent with everything it started, a sandbox around it, and the copies and records of its work.

| What | How it works |
|---|---|
| The icon beside the clock | A click opens the app, and the right button opens its menu. Windows may keep it behind the small arrow |
| Closing the window | Hides it. The first time, the app says so, and how to find it again |
| Notifications | Windows' own. A click opens the page, also after the app has ended |
| Unread messages | A dot on the app's icon in the taskbar |
| Pages of other servers | Before loading the workspace, the app sets up checks for frame navigation and document requests. The check of frames works in every version of WebView2 |
| Saving a file | The app writes Windows' internet zone mark |

- **Every server has a folder of its own** for its sign-in, in `%LOCALAPPDATA%\ai.workngn.desktop\servers\`. The settings are in `%APPDATA%\ai.workngn.desktop\`.
- **The job "Desktop app for Windows"** on GitHub builds the installer, looks into it, installs it, lets the installed app open a server and a link to another website, removes it, and runs the tests. It runs for shared app changes, Windows changes and nightly. Somebody can start it by hand under "Actions". The tests take long, so a pull request runs them only if it changes what Windows alone uses. The installer and a picture of the app then wait beside the run for 14 days. A release doesn't have the Windows app yet.
- **To build or check it yourself,** you need Git Bash, Go, Node, pnpm, Rust 1.101.0 and Microsoft's C++ Build Tools. `desktop/check.sh` shows its windows there, so run it on a computer that nobody uses.
- **Workngn Beta and Workngn Canary** are built in the same way, and [stand beside Workngn](#workngn-workngn-beta-and-workngn-canary). `canary.yml` and `beta.yml` start the same job for theirs. Nobody gets that installer yet: it isn't signed, so it only waits beside the run, and a fault in this job doesn't hold up the canary or the beta.
- **With the full checks enabled,** the job also builds Canary, or Beta beside a canary. `test/install.ps1` checks that links open the right app and that installing and removing one leaves the other alone.
- **It isn't signed.** Windows says "Windows protected your PC", and the person must choose "More info" and "Run anyway". Where Smart App Control is on, or in some companies, they can't open it at all.
- **Tried so far:** only the job on GitHub starts the app on a real Windows. By hand, nobody has tried the windows for files, the notifications, the shortcut or the icon beside the clock.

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

The script then signs every program and library in the app, and the app itself, sends it to Apple for its automatic check, and attaches the answer. It does the same with the installer. At the end, `desktop/check-signed.sh` checks the signature and Apple's approval. **Signing is still off** and has yet to run with a real certificate.

On GitHub, [a separate job](release.md#sign-the-mac-app) uses `desktop/sign.sh` to sign the Mac app and rebuild its installer. It signs standalone runners with `desktop/sign-runners.sh`. The certificate stays out of the build job.

## Updates

[Note 0008](decisions/0008-updates.md) explains the design. With a key, the app checks [its channel's address](#workngn-workngn-beta-and-workngn-canary) over HTTPS (including redirects) at startup and daily by default. It accepts only newer versions of its channel. The build rejects duplicate keys. On a Mac, choose "Restart and update" once agents finish. An ordinary quit installs nothing.

**Beta and Canary updates aren't published yet.** `desktop/build.sh installer` packs the Mac update beside the installer. `desktop/sign.sh` repacks it after signing the app. `desktop/sign-channel.mjs` can sign updates for both kinds of Mac and write the list, but the workflows don't call it yet. It checks the files' checksums, project version and run number and refuses stable versions. [How the owner makes the two keys](release.md#the-keys-of-beta-and-canary).

**Without a key, updates are switched off:** the app asks nobody, and "Updates…" says that this build doesn't update itself.

**Only the owner makes the stable update key** before the first download. No agent and no computer of GitHub ever gets the secret half.

1. Make it, and choose a long password: `node desktop/tool/node_modules/@tauri-apps/cli/tauri.js signer generate -w <a file outside this project>`
2. Keep copies of the file and the password in two safe places, and try once to sign something with a copy.
3. Put the one line of the `.pub` file into `desktop/update-key.pub`, and commit that.

**For each stable release,** the owner signs the updates on their Mac. [Let the apps update themselves](release.md#let-the-apps-update-themselves) explains how to publish the two archives and `updates.json`.

**For a newer version confirmed by signed release information:**

| Where | What happens |
|---|---|
| Opened straight from the downloaded file | It asks to be moved to the Applications folder |
| In a folder where the person may not write | It links to the download page |
| An update that couldn't be installed | The old version stays, and the app links to the download page instead of trying again |
| A new version that needs a newer macOS | It links to the download page |
| Linux and Windows | It links to the download page |

**The tests** use a temporary key and local server. Only Mac tests update copies of the test app. `check.sh` removes the test key after `test/updates.mjs`.

## What is missing before the first download

- A review of everything that a page from a server can reach in the app
- Mac signing and the stable update key
- Runner storage for API keys for Claude Code, Kimi and OpenCode. The app shows the forms only when the runner offers them
- Tests on real Linux desktops such as GNOME and KDE
