---
title: The app for Debian and Ubuntu
summary: Install the app, open your team's workspace, connect the computer, and see what happens when you close it.
group: workspace
order: 11
---

::: without linux
**You can't download the app yet.** Developers can [build the package](https://github.com/workngn/workngn/blob/main/docs/desktop.md#on-linux) from the public code.
::: with linux
**[Download the package](/download/) of version VERSION.**
:::

The app works on Ubuntu 22.04, Debian 12 and newer versions of both. **We tried it only in containers, not on a real desktop yet.** If something looks wrong or doesn't work, [tell us](https://github.com/workngn/workngn/issues/new/choose), with the name of your system and desktop. On any other Linux, open your team's workspace in a browser.

## What it does

The app shows your workspace in a window of its own. It adds:

- **Notifications** from your desktop. A click opens the right page.
- **An icon in the panel** that shows whether this computer is online. GNOME needs an extension for such icons. Ubuntu usually has it.
- **A number on its icon** in Ubuntu's dock and in KDE that says how much waits in your inbox.
- **The program for agents.** You connect this computer and choose folders without a terminal.

It can't run a Workngn for you alone, as [the Mac app](/docs/mac-app/) can. You need the address of a server.

::: with linux

## Install it

1. Choose the file for your computer: `amd64` for Intel and AMD, or `arm64` for ARM. `dpkg --print-architecture` says which you have.
2. Install it in the folder with the file. Replace the name with that of your file:

   ```
   sudo apt install ./Workngn_VERSION_amd64.deb
   ```

3. Open Workngn like any other app.
:::

## Set it up

1. At "Where is your workspace?" paste the invite link that somebody sent you, or enter the address that you open in your browser. It must start with `https`, unless the server runs on this computer, for example at `localhost`.
2. Sign in as you do in the browser. The app remembers the address and keeps you signed in.

"Switch Server…" in the "Workngn" menu at the top of the window lists the servers that you have opened before, and you stay signed in on each. "Switch server" in the menu behind your name does the same. "Remove" only takes a server out of the list, and deletes nothing on it. You stay signed in there, so sign out first if others use this computer.

If you connected this computer for agents and want to use them on another server, disconnect it on the "Computers" page first. It can belong to only one workspace.

**For keys that bring Workngn to the front,** choose "Keyboard Shortcut…" in the same menu. If your desktop uses Wayland, the app can't do that. Add a shortcut with the command `workngn` in your desktop's keyboard settings instead.

## Connect this computer

Agents can't work on Linux yet. You can already connect the computer and choose folders and rules for them:

1. In the app, open "Computers" in the workspace, choose "Connect a computer" and then "Connect this computer".
2. The app asks in its own window. Choose "Connect computer" only if it shows your own email address.
3. Choose "This Computer…" in the "Workngn" menu and then "Folders for agents". [The guide to the Mac app](/docs/mac-app/) explains the steps under "Choose folders for agents".

## When you close it

| What you do | What happens |
|---|---|
| Close the window | The app stays open, and this computer stays online. A click on the icon in the panel opens a menu with "Open Workngn". Opening the app again also brings the window back |
| Close it on a desktop without a place for the icon | The first time, the app asks "Keep running" or "Quit Workngn". If your desktop shows no notifications either, it says so |
| Quit the app | Notifications from the app stop, and this computer goes offline. Your folders, rules and limits stay saved |
| Restart the computer | Open the app again. It doesn't start by itself |

If the app can't be found again on your desktop, closing the window quits it.

## Update it or remove it

The app doesn't update itself. "Updates…" in the "Workngn" menu says when there is a new version and opens the download page. Install the new file as you did the first.

To remove the app:

```
sudo apt remove workngn
```

Your messages and tickets stay on the server. The app's settings stay in `~/.config/ai.workngn.desktop` and `~/.local/share/ai.workngn.desktop`.
