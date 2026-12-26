# 0008: How the desktop app updates itself

- **Status:** accepted on 2026-12-26
- **Date:** 2026-12-25

## Context

People should get new versions without a new download. A run must never be interrupted, and nobody but the owner may send people a program. An app that can't update itself can never learn it later, so this has to be in the very first download.

## Decision

**What a person sees**
- The app looks for a new version when it opens, and then once a day. It downloads it in the background, and no window opens by itself.
- The menus then say "Restart to update to 0.2.0". That click is the yes. Without it, nothing is ever installed, also not when the person quits.
- While an agent works, the menus say "Updates when the agent has finished".
- "Updates…" in the app's menu has "Look now", and a switch that stops looking by itself. It says what our website sees.

**Who can send an update.** Every update is signed with one key, which only the owner has. The app contains the other half and refuses everything that doesn't fit it, also from our own website. The signature contains the version, so an old version can't come back under a new number. The signed name of the file says which Macs it is for, so nobody gets one that doesn't open. The app never installs an older version: a bad release is repaired by a newer one. Trial versions such as 0.2.0-rc.1 are never offered.

**Beta and canary.** They are apps of their own, with their own keys and addresses. Their keys may lie where a job can use them, because those versions publish themselves. So they must never open the way into Workngn itself: it refuses their keys, and any version with an ending, whoever signed it. A beta takes only betas, and a canary only canaries.

**Where it comes from.** From `workngn.ai`, never from a team's server. A small file there names the newest version and says where it lies, beside the release on GitHub. The address of the small file is fixed in every installed app, so it has to work forever and never changes. A missing file, an error page or anything else that isn't such a list is no news, and nobody sees an error. Nobody has to trust the address, because only the signature counts. Whoever breaks into the website can stop updates, but the app installs nothing from them.

**When the app can't install a version,** it only says that there is one, and links to our download page. It does that only for a version that our key has signed as existing, together with the macOS that it needs. Otherwise, a false list could send people there. The page itself is as safe as our website is: what somebody downloads there by hand, this key can't protect.

**When it's installed.** In one place only: when the app restarts after the person's click, and after the runner has ended. An answer to a question in a channel counts as work too. If the app isn't sure that nobody works, it opens again without the update. When the computer shuts down, it installs nothing, because the time could be too short.

**The library** is [tauri-plugin-updater](https://crates.io/crates/tauri-plugin-updater), from the makers of Tauri. It checks the signature and swaps the old app for the new one in one step. As a plugin, it would add four requests that a page could try. So the app only uses its functions and never registers it, and the requests don't exist.

**Linux.** The app comes as a `.deb` package for Debian and Ubuntu, and can't replace itself. It says that a new version is there, with a link to it. The same counts for Windows until somebody has tried it there.

## Alternatives

| Option | For | Why not |
|---|---|---|
| Write it ourselves with Go's own library | Nothing new to download | Replacing a running app has many traps. This would be new code in the most dangerous place |
| Only say that a new version is there | Very simple | Most people would stay on old versions, also on ones with known holes |
| Updates from the team's server | Works without our website | A bad server could send a program to everybody in the team |

## Consequences

- Whoever loses the secret key can't update the installed apps any more. Whoever steals it can send a program to everyone. It needs a safe place and copies before the first download.
- Our website sees the internet address of every computer that looks, and GitHub the address of every computer that downloads.
- The app looks by itself from the start, until the person turns the switch off. It's one line: `BY_ITSELF` in `desktop/src/updates.rs`.
- A version that is ready stays in memory only. Whoever doesn't install it downloads it again the next time they open the app.

## Since then

2026-12-26

[Updates](../desktop.md#updates) stay off in builds without an update key. With automatic checks on, the app normally looks daily but [tries again after an hour](../../desktop/src/updates.rs) if it can't reach the website, can't read the answer or refuses an update. A Mac app opened from a read-only disk may ask to move to Applications. The app also [waits for its local server to stop](../desktop.md#on-this-computer) before installing.
