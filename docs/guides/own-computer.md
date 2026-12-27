---
title: Workngn on your own computer
summary: Start with just your name on a Mac, make your first ticket and keep a backup.
group: start
order: 3
---

On a Mac with macOS 14 or newer, you can work alone with just your name. Use a Mac app that includes the server and database. You don't set up either one. On Windows and Linux this doesn't work yet.

| Who will use it? | What to choose |
| --- | --- |
| Just you, on one Mac | In [the Mac app](/docs/mac-app/), choose "Use it on this computer" |
| People on different computers | Choose "Connect to another server" with an [invite link](/docs/first-steps/), or [set up a server for your team](/docs/first-day/) |

## Start on your Mac

::: without mac
**There isn't a public Mac download yet.** You need a [Mac app built with the database included](https://github.com/workngn/workngn/blob/main/docs/desktop.md).
::: with mac
[Download the Mac app](/download/) of version VERSION and put Workngn in Applications.
:::

1. Open Workngn. At "Where do you want to use Workngn?" choose "Use it on this computer". You don't need an email address or a password.
2. Leave the app open at "Getting your workspace ready…". The first start can take half a minute. The app uses your name from this Mac if it can. If asked, enter a name of up to 80 characters and choose "Start". You can [change it](/docs/first-steps/) later.
3. Under "Create a workspace", give your workspace a name and choose "Create workspace". If the server doesn't answer, reload Home and check for the workspace before you try again.
4. The example opens. You can try "Accept result" or "Send back" before you start your own work.

## Make your first ticket

1. In the example, choose "Create project". If you already left the example, choose "All projects" and then "Create project".
2. Name the project App, keep the prefix APP and choose `# general` under "Home channel". Choose "Create project".
3. Choose "Create ticket", give it a title and choose "Create ticket" again. Your first ticket is APP-1.

## Agents beside it

You can connect this Mac and [prepare an agent](/docs/agents/). [The Mac app](/docs/mac-app/) says how. **On a Mac with a Workngn of its own, agents can't work yet.** They do on another Mac that joins a team's workspace.

Your messages lie on the same Mac as the agent. So once agents can work here, Claude Code and all its commands run in a closed area here:

- **What stays closed:** the folder and the page of your Workngn, the files of other people on this Mac and other disks. The agent writes only in its own copy of the project. Before each start, Workngn tries whether the area holds. If it doesn't, nothing starts.
- **What the area needs:** Node and the program Sandbox Runtime in version 0.0.84. As on every other computer, running Claude Code through Workngn requires a key, and being signed in to Claude Code, for example with a subscription, isn't enough.
- **What the agent can't read:** PDFs, because nobody can say before what one will cost. Give it the text, or pictures of the pages. Pictures count toward the cost limit before they're sent, so a run with many can stop a little early.
- **What the area doesn't close:** a command can change what Claude Code remembers of this ticket, and can ask the AI itself, which counts toward the cost limit. As on every Mac, it can also read the start settings of your other programs, and keys sometimes stand there.

If your company has settings for Claude Code on this Mac, it doesn't start beside your Workngn.

## Where your work stays

Workngn keeps your messages, tickets, uploaded files and backups in `~/Library/Application Support/Workngn Local`. In Finder, press Shift-Command-G and paste that path to see the folder.

- **Close the window** and Workngn keeps running. Click its icon in the Dock to come back.
- **Quit Workngn** and its server and database stop. Saving can take a little longer. Open the app again to carry on.
- **Let the Mac sleep** and work pauses until it wakes up. The time asleep counts toward an agent's time limit. If that is reached, the run ends, its work stays, and you can continue if the branch is still there and the agent is on the same computer.

Only this Mac can reach the workspace. Nobody can join over the network, even with an invite link.

## Add an email address and a password

With only a name, the app signs you in each time it starts. Anyone who can open the app under your Mac account can open your work. Lock your Mac when you leave it.

To sign in yourself, for example in a browser on this Mac, choose your name at the bottom of the menu and then "Add an email and a password". Enter your email address and a password of at least 12 characters. Choose "Add email and password". Your work stays on this Mac.

From then on, the app no longer signs you in by itself. Sign in again after 30 days without use. If you forget the password, choose "Forgot Your Password…" in the Workngn menu at the top of the screen. "Open my account" lets you in without it. "Choose a new password" replaces it. That signs you out everywhere and disconnects your computers, so connect this Mac and allow your folders again afterwards if you use agents.

## Save a backup

In the Workngn menu, choose "Backups…" and then "Save a backup". You can keep working. You'll find the backup under "Saved by you". It stays until you delete it.

It holds all messages and tickets, and the uploaded files that are still in Workngn's folder. If a file had gone missing there before, this backup doesn't have it either, and the app says how many are missing. Perhaps an older one has them, so don't delete that one too soon.

Workngn doesn't save backups on a schedule. By itself it saves one only before it changes all your data: before some updates, before it opens another backup, and before it goes back to an older version.

**A backup on the same Mac won't help if you lose the Mac.** Right after saving, choose "Show in Finder" and copy the file to a separate drive. Keep it somewhere safe and repeat this regularly. The backup includes private messages and isn't encrypted. On another computer you need to enter the keys of connected tools and AI services again.

## Open a backup

If your copy is on another drive, copy it back into `~/Library/Application Support/Workngn Local/backups`. Keep its original name. On a new Mac, make this folder first if it isn't there, put the backup in, then open Workngn. Reopen "Backups…" to refresh the list. If you see no "Open…" beside it, check whether the file is damaged or needs a newer app.

Wait for any working agent to finish. In "Backups…", find the date you want and choose "Open…". At "Open this backup?" choose "Open backup". Leave Workngn open.

Workngn saves today's work first. It closes the workspace and opens it as it was on that date. **Later changes are only in the copy it just saved.** To return to them, open that copy under "Saved by Workngn", marked "Before you opened another backup". Workngn keeps these copies until you delete them.

Your email address and password are those of that date too. If you had none yet, the app signs you in by itself again.

## When an update changes your data

At "Updating your data…" leave Workngn open. With a lot of data, this can take ten minutes. Workngn saves and checks a backup first. It changes a copy and uses it only if the update succeeds. If a new version doesn't have to change your data, it makes no backup.

Workngn keeps the last three backups from before updates and the last three from before going back to an older version.

### Go back to an older version

You need this only if a new version doesn't work for you. Quit Workngn and install the older version in Applications. If it opens your workspace, you're done. If it says "This app is too old for your data", quit it again. There's no button for the next step. On macOS, run this in Terminal with the older Workngn.app in Applications:

```bash
/Applications/Workngn.app/Contents/MacOS/workngn-server local-back /Applications/Workngn.app/Contents/Resources/postgres
```

Workngn saves your current work first, then brings back the newest backup from before an update that the older version can open. **What you wrote after that update isn't there any more.** It's only in the backup that was just saved. If Workngn finds no backup that fits, nothing changes. After it finishes, open the app. To get the later changes back, install the newer version again and open the backup marked "Before you went back to an older version".

## When others want to join

On 2026-12-26 a small workspace with an uploaded file moved this way to a server without Docker. Nobody has tried it with a large one yet, so keep your work on the Mac until you've seen all of it on the server.

Changing the address in the app doesn't move your work. Add your email address and password **before** you save a new backup, so you can sign in on the team server. Send what you've only begun to write too, because drafts aren't in the backup. Ask the person who runs it to [restore that backup on an empty server](/docs/backup/). The server needs the same version of Workngn as your Mac, or a newer one. This copies your messages, also private ones, your tickets and your files. Links to messages and tickets that you copied in the app lead to the team server there. Later changes on your Mac won't appear on the server.

If you connected this Mac for agents, open "Computers" first and disconnect it there, because it can belong to only one workspace.

In the app, choose "Switch Server…" in the Workngn menu, then "Connect to another server", and enter the server's address. Sign in and [invite people](/docs/workspace/).

If you use agents, a few things don't come along:

- **Keys.** Enter those for AI services and connected tools again.
- **The connection of your computer.** On the server, "Computers" still lists the old one. Disconnect it there, connect your computer again, choose it for your agents and allow their folders.
- **Runs that waited or were paused.** They're stopped on the server. Start them again. If your backup is from an older version of the app, stop them yourself.

## When something goes wrong

| What you see | What to do |
| --- | --- |
| "Not enough space on this computer" | Free space on your Mac, then choose "Try again" |
| "Your workspace didn't start" | Read the reason below it, then choose "Try again". If no shared memory is left for another database, restart the Mac first |
| "A runner is connected on this computer" | This happens only at the first start, while a runner on this Mac is open. Quit other Workngn apps, stop a runner in the Terminal with Ctrl+C, then choose "Try again" |
| "Another program is in the way" | If Workngn is open in another account on this Mac, ask that person to quit Workngn there before you choose "Try again". Otherwise, quit programs you don't need, then choose "Try again" |
| "Workngn is still saving" | Another copy is starting or finishing. Wait a moment and choose "Try again" |
| "Workngn already runs on this computer." | This message in Terminal gives the address to open. The app opens the running workspace itself |
| "Your workspace has stopped" | The database may have ended by itself. Choose "Try again" to restart it |
| "The backup wasn't opened" | Your workspace is as it was before. Read the reason, then choose "Open your workspace" |
| "Workngn can't open your data" | Something in Workngn's folder is damaged. Don't change or delete anything in it. Copy its folder `backups` to another drive |
| "This app is too old for your data" | Choose "Look for an update" or follow the steps above to go back |
