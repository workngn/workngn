# 0007: Tauri for the desktop app

- **Status:** accepted on 2026-12-24. Replaces [note 0004](0004-electron.md)
- **Date:** 2026-12-24

## Context

The desktop app shows the same interface as the browser. It also includes the runner, sends notifications and keeps agents working when its window is closed. It must run on macOS, Windows and Linux.

Note 0004 chose Electron and planned to compare it with a lighter option before building. Before that, we decided for Tauri.

## Decision

Use Tauri as a thin shell around the web interface. The Go runner is included as a separate program that the app starts and stops. Tauri [supports this directly](https://v2.tauri.app/develop/sidecar/).

The backend stays entirely in Go. The shell needs a little Rust, and it holds no product logic: that belongs in the web interface, the server or the runner.

## Alternatives

| Option | For | Why not |
|---|---|---|
| Electron | The same browser engine on every system, and no third language | Every download contains a whole browser. It is larger, uses more memory, and needs a release for each security update of that browser |
| Wails | Like Tauri, but written in Go, which we already use | A smaller community, and the same differences between engines |
| Web only | Nothing extra to build | A desktop app is one of the main goals |

## Consequences

**What we gain**
- Smaller downloads, because the app uses the browser engine that the system already has.
- Security updates for that engine come with the system, not from us.
- A page [can't reach the computer](https://v2.tauri.app/security/capabilities/) unless we allow it, one permission at a time. A page that comes from a server gets nothing by default.
- Updates must be signed. This [can't be turned off](https://v2.tauri.app/plugin/updater/).

**What we give up**
- Rust is a third language, although only in the shell. Everyone who builds the desktop app needs its tools.
- The interface is drawn by [a different engine on each system](https://v2.tauri.app/reference/webview-versions/): WebKit on macOS and Linux, and one based on Chromium on Windows. On macOS and Linux, its version depends on the system. Our browser tests use only Chromium today, so they must run in WebKit too, before the app is built.
- Whoever loses the private key for updates can't update the installed apps any more. It needs a safe place before the first release.

**Decided since,** and described in [the desktop app](../desktop.md)
- Tauri version 2. Version 3 is still in an early test phase.
- The app loads the page from the team's own server, and that page may make only four requests to the app.

## Result on the Mac

Tried on 2026-12-24 with Tauri 2.13.1, on a Mac with Apple silicon, 16 GB and macOS 27.2.1. The Mac was busy with other work at the same time. **Nothing speaks against Tauri on the Mac.** On Windows, only the build was prepared: [what is untried](../desktop.md#on-windows). On Linux, the real interface was drawn correctly on 2026-12-25, after one small fix: [what works there](../desktop.md#on-linux).

| Question | Result | Good enough |
|---|---|---|
| Is the page drawn correctly? | Yes: sign in, chat, thread, reactions, members and computers, in light and dark, wide and narrow. One flaw, see below | Yes, with a small fix |
| Does typing work? | Yes: accents, Japanese, emoji, new line, sending with Enter, undo, select all, and Tab also through links. A screen reader finds the page's controls by name. Copy and paste, and a real screen reader, still need a person | As far as tried |
| Does Tab reach links and buttons? | Yes, all of them, also when "Keyboard navigation" is off in the Mac's settings, as it is on a new Mac. Tauri's library turns on WebKit's [`tabFocusesLinks`](https://developer.apple.com/documentation/webkit/wkpreferences/tabfocuseslinks) for us. Playwright's WebKit doesn't, so there our tests need Option+Tab | Yes |
| Does signing in last? | Yes, after closing and opening the app | Yes |
| Messages with the window closed? | 48 of 48 in 16 minutes, the slowest after 0.8 seconds | Yes |
| After the network was cut? | Cut for 40 seconds. The missed message was there 4 seconds after it was back | Yes |
| After the computer slept? | Not tried | Open |
| Size | 10.3 MB with the runner, 4.1 MB compressed | Yes, under 40 MB |
| Memory, all processes | 104 MB after start and 127 MB after 25 minutes and 75 messages, still growing. The same page grew in browsers without a window too: from 85 to 114 MB in Chromium and from 97 to 169 MB in WebKit. So the page is the likely cause, not the app | Only recorded. Look again before the first release |
| Quitting right after signing in | A sign-in is written to the disk after 2 seconds. Whoever quits or crashes sooner may have to sign in again: rare with a normal quit | Yes |
| Start | 20 starts, the sign-in page could be used after 0.3 to 0.5 seconds on a busy computer. The very first start after installing wasn't measured | Yes, under 2 seconds |
| Is the page kept out? | Yes. All 15 tries to use the app were refused, while the app's own page could use it. The page also couldn't leave its server | Yes |

**What the next task had to do.** All of it is done, except where it says otherwise.
- Use Tauri's transparent title bar. The normal one shows blurred remains of scrolled messages. The bar then needs the page's color, or a dark page gets a white bar.
- Add "Reload" and the zoom sizes to the menu. A browser has them, and the app has neither.
- Open links in the browser. In the try they did nothing, on purpose.
- Measure the memory over a whole working day, next to a browser, to see whether it stops growing. **Still open:** only 25 minutes were measured.
- Keep secrets out of the app's own pages. A page from a server can read them as text.

## What would change our mind

F7.1 now tests Tauri with our real interface on all three systems, before anything else is built on it. We talk about it again if the interface isn't drawn correctly somewhere and we can't fix that with reasonable work.

Changing later stays affordable as long as the shell stays thin.

## Since then

2026-12-26

The server's page has [five requests](../desktop.md#what-the-page-can-ask). The fifth opens “Switch server”. A Mac can also [run its own server](../desktop.md#on-this-computer). We run [selected browser tests in WebKit](../architecture.md#which-browser-tests-run-in-webkit-too). The [Windows installer](../desktop.md#on-windows) includes WebView2 setup and has automated checks. Agents still can't work there.
