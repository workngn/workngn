---

title: The Mac app
summary: Set up the app, choose folders for agents, and see what happens when you close it.
group: workspace
order: 10
---

::: without mac
**You can't download the app yet.** Developers can [build the app](https://github.com/workngn/workngn/blob/main/docs/desktop.md) from the public code on a Mac. Such an app never starts Claude Code.
::: with mac
**[Download the app](/download/) of version VERSION.**
:::

The app works on Macs with macOS 14 or newer. There is also [an app for Debian and Ubuntu](/docs/linux-app/). On any computer, you can also open a team's workspace in a browser.

## What it does

The app shows your workspace in a window of its own. It adds:

- **Notifications** from the Mac itself. A click opens the right page.
- **A number on its icon** that says how much waits in your inbox.
- **A shortcut** that brings Workngn to the front from any program. Choose the keys under "Keyboard Shortcut…" in the "Workngn" menu.
- **An icon in the menu bar** that shows whether this computer is online.
- **The program for agents.** You connect this computer and choose folders without a terminal.

::: with mac

## Install it

1. Choose the file for your Mac: one is for Apple chips (M1 or later), the other for Intel. "About This Mac" in the Apple menu says which you have.
2. Open the file, and move Workngn to the Applications folder.
3. Open Workngn from Applications. If macOS blocks it, Apple hasn't checked this version. The [notes of the version](https://github.com/workngn/workngn/releases) then say so near the end. Check the file with `SHA256SUMS` first, as they describe. Then close the message, open **Privacy & Security** in System Settings, and choose **Open Anyway** beside Workngn.

**Version 0.1 doesn't update itself yet.** Look at the [download page](/download/) from time to time. To update, quit Workngn, download the new version, and replace the app in Applications. Your workspace and your settings stay. Make a [backup](/docs/own-computer/) first if Workngn runs on this Mac.

Later versions will look for a new one when they open and once a day, and download it. They install nothing until you choose "Restart and update" under "Updates…" in the "Workngn" menu. There you will also be able to stop them from looking by themselves.
:::

## Set it up

For yourself alone, choose "Use it on this computer" and follow [Workngn on your own computer](/docs/own-computer/). The app uses your name from this Mac if it can. If the app asks for an address right away and has no "Back" button, it can only connect to another server.

1. For a team, choose "Connect to another server". At "Where is your workspace?" paste your invite link or enter the address from your browser. Choose "Continue". The app assumes HTTPS for a team server. It accepts HTTP only for this Mac, for example at `localhost`.
2. Sign in as in your browser. The app remembers the address. After 30 days without use, sign in again.
3. At the first notification, the Mac asks whether Workngn may show them. Allow it if you want them.

"Switch Server…" in the "Workngn" menu lists this computer and the servers that you have opened before, and you stay signed in on each. "Switch server" in the menu behind your name does the same. "Remove" only takes a server out of the list, and deletes nothing on it. You stay signed in there, so sign out first if others use this computer.

If you connected this Mac for agents and want to use them on another server, disconnect it on the "Computers" page first. It can belong to only one workspace.

If nothing answers at an address of this Mac any more, the app shows the first page again and says so.

## Connect this computer

You need this only for your own agents. "What is missing in this version" below says where they can't work yet.

1. In the app, open "Computers" in the workspace, choose "Connect a computer" and then "Connect this computer". If you see "Code" instead, check "This Computer…" before you try to connect again.
2. The app asks in its own window. Choose "Connect computer" only if it shows your own email address, or your own name if your account has only a name. If you said no by mistake, choose "Try again" in the workspace.

"This Computer…" in the "Workngn" menu shows the connection. "Check programs" there tells you whether the app found Git and Claude Code, and whether there is a key. "Add key" saves one in the Mac's Keychain.

"Coding tools" under "Check programs" lists the AI programs on this computer. Agents can use only the ones that you connect, and at first that's none, not even Claude Code. Choose "Connect…" beside it. Before each one, the app tells you which company reads your project and what a run can cost.

To disconnect, open "Computers" in the workspace, choose "Disconnect" beside your computer and confirm with "Disconnect". When you connect again, allow your folders and set their rules again. Your limits stay.

## Choose folders for agents

You decide where agents may work, and what they may do. Choose "This Computer…" and then "Folders for agents". The list shows the projects that you can see. If the app can't load them, it shows only folders you already allowed. Check the connection and reopen the list.

1. Choose "Choose folder…" beside a project, and pick the top folder of its Git project.
2. Read what the app shows. Agents work in a copy of the folder, but **programs from the project can do everything on this computer that you can do.** The app also names who else can use an agent here.
3. Choose "Allow folder" if you agree. Look for the path beside the project. If you see a problem instead, check the path and choose the top folder again.

Then you can set:

- **Rules for each folder.** "Rules…" sets which commands an agent may run, whether people may read the changed code, and whether it may ask you for one more command. Choose "Continue", review the rules and choose "Save rules".
- **Limits for this computer.** "Limits…" sets minutes and estimated cost per run, and estimated cost per day across projects. Your bill can differ. Choose "Save limits".

If somebody changes these in a terminal while the window is open, saving doesn't replace them. The window shows what counts now, and you decide again.

"Remove folder…" asks first. Choose "Remove folder" to take back your approval. The folder itself stays as it is. You can also remove it on the agent's page. To allow a folder or change rules or limits, use the app's own windows or [the runner](/docs/runner/) in a terminal. A page from the server can't do it.

[Agents](/docs/agents/) says more about keys and costs, and [the runner](/docs/runner/) says what to know about Kimi before a later version can use it.

## When you close it

| What you do       | What happens                                                                                                                         |
| ----------------- | ------------------------------------------------------------------------------------------------------------------------------------ |
| Close the window  | The app stays open. Notifications still come, and this computer stays online. A click on the icon in the Dock brings the window back |
| Quit the app      | Notifications from the app stop, and this computer goes offline. Your folders, rules and limits stay saved                           |
| Let the Mac sleep | This computer goes offline until the Mac wakes up |
| Restart the Mac   | Open the app again. It doesn't start by itself                                                                                       |

If an agent is working when you quit, the app asks first. Quitting then stops the agent and keeps what it has done so far. If you shut down or restart the Mac, the app doesn't ask.

## What is missing in this version

- **Agents beside your own Workngn.** They work only on a Mac that has no Workngn of its own.
- **A key for Kimi.** The app can save one only for Claude Code. Never paste a key anywhere else in Workngn.
::: without mac
- **A download.** It comes once Apple has checked the app. If you build the app yourself, another Mac may ask you to allow it in System Settings.
- **Updates.** The app that you build doesn't update itself. "Updates…" in the "Workngn" menu says so.
:::

## When something goes wrong

| What you see                                              | What to do                                                                                                                               |
| --------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------- |
| "Nothing answers at this address"                         | Check the address and your internet connection. If the workspace doesn't open in your browser either, ask the person who runs the server |
| "Something answers at this address, but it isn't Workngn" | Compare the address with the one in your browser                                                                                         |
| "Can't open your workspace"                               | Choose "Try again". If the server has moved, choose "Change address". What you wrote on that server stays there                          |
| "Workngn no longer runs at …"                             | Start the Workngn that ran at that address of this Mac, and choose "Try again". Or choose one of the two ways below it                   |
| "This link leads to another server"                       | The app opens only links to the server you chose. Open the link in your browser                                                          |
| No notifications                                          | Allow them for Workngn in the Mac's System Settings, under "Notifications"                                                               |
| "Waiting for the other runner"                            | Wait for the last agent's work to finish saving. If you started the runner in a terminal, stop it there                                  |
| "No connection to the server"                             | Wait. The app keeps trying to bring this computer online                                                                                 |
| "This computer is offline"                                | Read the reason below it, then choose "Try again"                                                                                        |
| "This computer went online somewhere else"                | If you don't know why, disconnect it under "Computers"                                                                                   |
| "This app and the server don't understand each other"     | Update the older one                                                                                                                     |
| "The runner is already open on this computer"             | Stop the runner in the terminal with Ctrl+C, then choose "Try again"                                                                     |
| "You don't see any projects yet"                          | Create a project in the workspace first                                                                                                  |
| "Git isn't installed"                                     | Choose "Open instructions", install Git, then choose "Check again"                                                                       |
