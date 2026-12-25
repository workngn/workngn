---

title: The Mac app
summary: Your workspace in a window of its own, with the program for agents inside. There is no download yet.
group: workspace
order: 10
---

**You can't download the app yet.** The app needs macOS 14 or newer. You can open your workspace in a browser on Windows, Linux or Mac.

## Open your workspace

1. The app asks "Where is your workspace?". Enter the address that you open in your browser. Use `https` unless you connect through `localhost` or a loopback address such as `127.0.0.1`.
2. Sign in as you do there. The app remembers the address and keeps you signed in.

"Change Address…" in the "Workngn" menu leads to another server.

## What it adds

- **Notifications** from the Mac itself. A click opens the right page.
- **A number on its icon** says how much waits in your inbox.
- **A shortcut** that brings Workngn to the front from any program. Choose the keys under "Keyboard Shortcut…" in the "Workngn" menu.
- **An icon in the menu bar** that shows whether this computer is online.

## Connect this computer

The program for agents is part of the app, so you need no terminal for this. Open "Computers" in the workspace, choose "Connect a computer" and then "Connect this computer". The app asks in its own window. Choose "Connect computer" only if it shows your own email address.

"This Computer…" in the "Workngn" menu shows the connection. "Check programs" tells you whether it found Git and Claude Code. This version can't start Claude Code yet.

## Folders, rules and limits for agents

Agents can't work yet, but you can already decide what they may do. Choose "This Computer…" and then "Folders for agents":

- **A folder for each project.** "Choose folder…" picks it, and the app shows what this allows before you choose "Allow folder".
- **Rules for each folder.** "Rules…" sets which commands an agent may run, whether people may read the changed code, and whether it may ask you for one more command.
- **Limits for this computer.** "Limits…" sets how long one run may work, what it may cost, and what all runs of a day may cost together.

You can also remove a folder from the approved list on the agent's page. To approve a folder or change rules or limits, use the app's own windows or the runner in a terminal.

The app can't save an API key for Claude Code yet. [Agents](/docs/agents/) says more.
