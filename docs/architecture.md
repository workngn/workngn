# Architecture

How the parts fit together today, and where new code goes. [Features](features.md) says how everything should behave, and the [decision notes](decisions/) say why we chose what we use.

## The parts

```
  Your browser                          The computer running the server

+----------------+   GET /api/v1/...   +----------------+         +----------------+
|  Web page      | ------------------> |  Server        | ------> |  Database      |
|  React         | <------------------ |  Go            | <------ |  Postgres      |
|  web/          |        JSON         |  cmd/server    |         |                |
+----------------+                     +----------------+         +----------------+
```

| Part | What it does |
|---|---|
| Web page | Sign-up, sign-in, password reset, the app frame, workspaces, their members, computers, agents, invite links, channels, direct messages, messages with formatting, threads, reactions, unread marks, the inbox, search, projects and their tickets, kept current by live updates. Owners can connect AI services and limit what they cost. People can queue runs and review results |
| Server | Handles accounts, signing in, password reset by email, workspaces, their members, invite links, channels, messages, threads, reactions, how far each person has read, projects, tickets, connecting computers, preparing agents and who may enter. Sends live updates. Asks AI services to test a key, to summarize a thread or what is new in a channel, or to draft a ticket, and counts what each request costs. Connects tools, queues runs and keeps their results |
| Database | Holds accounts, signed-in browsers, recent attempts, password reset links, new email addresses that aren't confirmed yet, workspaces, their members, invite links, channels, messages, who follows a thread, reactions, how far each person has read, projects, tickets, computers, agents, AI services with their encrypted keys, what they are used for, what each request to them cost, connected tools, skills, the inbox, runs, file details and a 7-day list of what changed. [File contents](#how-files-work) live on disk |
| Runner, `cmd/runner` | Connects a person's computer to a workspace with a code, and keeps it online until it is closed or disconnected. Manages approved folders and project rules. Only the Mac's runners of a release start the real Claude Code. A normal build takes no runs, and tests use a pretend one. See [how work starts](#how-an-agent-gets-to-work) |
| Desktop app, `desktop/` | Shows the server's page in its own window on a Mac, Linux or Windows: choose a server, sign in, stay signed in. The page can ask it only for its version and connection status, for a code to connect this computer, to show a number on its icon or a notification, and to open its list of servers. In the app's own window, a person can connect the runner and choose folders, project rules and spending limits. The Mac app can also start [a local server](#workngn-on-one-computer). Updates use [the key for the build channel](desktop.md#updates) |

The page and the server never share code. The types on both sides are generated from one description of every request, [api/openapi.yaml](../api/openapi.yaml).

## The path of one request

The page asks "are you healthy?" and waits 3 seconds after each answer before asking again.

| Step | Where | What happens |
|---|---|---|
| 1 | [useHealth.ts](../web/src/useHealth.ts) | Calls `loadHealth` and waits for the result |
| 2 | [health.ts](../web/src/health.ts) | Sends `GET /api/v1/health` |
| 3 | [vite.config.ts](../web/vite.config.ts) | During development, passes `/api` from `PAGE_PORT` to the server on `SERVER_PORT`. The defaults are 5173 and 8080 |
| 4 | [httpapi.go](../internal/httpapi/httpapi.go) | `GetHealth` asks the database for a sign of life, for 2 seconds at most |
| 5 | [database.go](../internal/database/database.go) | `Open` made the connections when the server started. `GetHealth` uses one of them |
| 6 | [httpapi.go](../internal/httpapi/httpapi.go) | Replies 200 with `ok`, or 503 with `unavailable`. The reason goes to the log only |
| 7 | [health.ts](../web/src/health.ts) | Checks the reply and turns it into "ok" or one clear problem |
| 8 | [useHealth.ts](../web/src/useHealth.ts) | Remembers the result, and [Frame.tsx](../web/src/Frame.tsx) shows a message if there is a problem |

In the finished program, step 3 is gone: the server sends the page itself, as the next part explains.

At startup [main.go](../cmd/server/main.go) reads the settings and calls `net.Listen`. Then `serveOn` checks that the file folder is writable if configured, opens the database and checks its version before serving requests.

## How the server sends the page

`make build` builds the page into `web/dist` and puts it inside the server, with the Go tag `page` ([built.go](../web/built.go)). Without the tag, as in `make dev` and the Go tests, the server only answers requests. [page.go](../internal/page/page.go) decides what a GET or HEAD request gets. Other methods outside `/api` get 405 in the built server.

| Address | Answer | How long the browser keeps it |
|---|---|---|
| At or below `/api` | The request's answer. An unknown address is a 404 in JSON | Never, unless the request says otherwise |
| Below `/assets/` | That file with a hash in its name, or a 404 | A year for a file, no storage for errors |
| `/licenses.txt` | The licenses of bundled software | Revalidate each time |
| Other page addresses, such as `/w/.../c/...` | The page, which then finds out what to show | It asks each time, so an update shows at once |

- **The page has a strict security policy.** Scripts, styles, pictures, fonts and requests may come only from our own address, and nothing written into the page itself runs. Only a picture may also come from the page's own memory, to show it before it is uploaded. Even if someone slips a script into a message, the browser refuses it. Nobody can show our page inside theirs.
- **If the page needs something new,** such as pictures from another address, change `Policy` in [page.go](../internal/page/page.go) and get it reviewed. The browser test [one-program.spec.ts](../web/e2e/one-program.spec.ts) fails if the policy refuses something the page uses there. `make dev` has no policy, so try new things with `make start` too.
- **A new type of file** in the build needs a line in `types` in [page.go](../internal/page/page.go). Without it, the server refuses to start and says so.

## The path of one live update

Bo has a channel open, and Ana sends a message.

| Step | Where | What happens |
|---|---|---|
| 1 | [live.ts](../web/src/live.ts) | Bo's page has opened a WebSocket, a connection that stays open, and gave the last number it saw |
| 2 | [messages.go](../internal/messages/messages.go) | `Send` calls `events.Record` to get the next number, then saves Ana's message with it. Both are saved, or neither is |
| 3 | [events.go](../internal/events/events.go) | Only after saving, `Save` tells every open connection of the workspace to look |
| 4 | [live.go](../internal/httpapi/live.go) | Bo's connection reads every change after its last number, checks that Bo may still see them, and sends them in order |
| 5 | [messages.ts](../web/src/messages.ts) | `applyNews` puts the message in the list. If the page is loading the list at that moment, [answer.ts](../web/src/answer.ts) adds the message again after the load |

After a lost connection, the page connects again with its last number, and step 4 sends what it missed. If the log no longer goes back that far, or Bo was just added to a private channel, the server asks the page to reload. Some things change without a number, such as a computer that doesn't come back after the server restarted. So [live.ts](../web/src/live.ts) also says `back`, and the pages about computers and agents load their lists again.

### A person's own state

What only one person sees, such as what they have read, changes far more often than messages. So it has no numbers, and nobody waits for it. It holds unread marks, the inbox count and change mark, and notification settings. Bo reads a channel on his phone while the page is open on his laptop:

| Step | Where | What happens |
|---|---|---|
| 1 | [events.go](../internal/events/events.go) | The change runs in `Save` and calls `StateChanged` with Bo's ID. After saving, `Save` tells only Bo's open connections in this workspace |
| 2 | [live.go](../internal/httpapi/live.go) | Each of them loads all of Bo's state as it is now, checks that Bo still belongs to the workspace, and sends it. If it changes again during that, it's loaded and sent again. If it can't be loaded within 2 seconds, messages go on, and it tries again after about 1 second, then 2, then 4, up to 30. All loads together use at most half of the database connections, and a page that waits for its turn still gets messages |
| 3 | [live.ts](../web/src/live.ts) | The page passes it on as `state` news, and it replaces the one before. A part of the page that opens later gets the newest one at once |

After a lost connection, the current state is sent once, so it doesn't matter how many versions the page missed.

## How a thread works

A reply is an ordinary message that also has the ID of the first message in its thread, and whether the channel shows it too. So editing, deleting and sending again work the same for both. The code that only threads need is in [threads.go](../internal/messages/threads.go).

- **Counting:** the number of replies is counted by every query that reads messages, `selectMessages` in [messages.go](../internal/messages/messages.go). It is never stored.
- **Live updates:** each reply that is sent or deleted makes two changes. The first is about the reply. The second is about the first message, whose number of replies changed.
- **A deleted first message:** the server still returns it while it has replies, marked as deleted and without its text.
- **On the page:** [Thread.tsx](../web/src/Thread.tsx) shows a thread, and [ThreadPanel.tsx](../web/src/ThreadPanel.tsx) is its place beside the channel. Loading, live updates and unsent messages work the same as in a channel, because both use [useMessages.ts](../web/src/useMessages.ts).
- **Unfinished replies:** [outbox.ts](../web/src/outbox.ts) keeps what isn't sent. If the first message is deleted or further up, the channel lists such replies above the box to write in, so that nobody loses them. If the person can't write in the channel any more, the thread shows the text with a button to discard it.
- **Whose message it is:** what one person wrote is never sent as someone else, see [Whose page it is](#whose-page-it-is).
- **Following:** `thread_followers` has a line for everyone who follows a thread, or stopped. The line stays after stopping, so that only a reply of their own adds the person again.

**Notices** are messages that Workngn writes itself, such as "Sam created APP-12". Other packages post them with [notices.go](../internal/messages/notices.go). Nobody can edit or delete these notices. [Agent answers](#asking-an-agent-in-a-channel) and [agent comments](#how-an-agent-gets-to-work) have their own deletion rules. A quiet notice is nobody's news and never counts as unread. There are two today: "Bo joined" in #general, which [invitations.go](../internal/workspaces/invitations.go) posts when someone joins or comes back, and "Claude started on APP-12", see [How an agent gets to work](#how-an-agent-gets-to-work).

## How reactions work

`reactions` has a line for each person and emoji under a message. The code is in [reactions.go](../internal/messages/reactions.go).

- **Reading:** they come with the messages, so a page of 50 messages needs one query, `selectMessages`.
- **Live updates:** a reaction is an ordinary change of its message, and open pages get the whole message again. Doing the same twice records nothing.
- **Which emoji:** the server accepts only what is in [emoji.txt](../internal/messages/emoji.txt), a list of Unicode's 3,948 emoji. When there are new ones, run [the emoji script](../scripts/emoji.mjs) with a newer Node, and correct the number in its test.
- **On the page:** [MessageReactions.tsx](../web/src/MessageReactions.tsx) shows them and offers a few common ones. The styles are in [reactions.css](../web/src/reactions.css), with only values of the [design system](../web/src/design/README.md).
- **Clicks and answers:** a click shows at once, and the last click on an emoji wins. If a live update about the message came after the click, the page ignores the answer, because the update is newer or brings the same (`change` in [useMessages.ts](../web/src/useMessages.ts)).
- **Holding still:** `StillView` in [useScrolling.ts](../web/src/useScrolling.ts) keeps the text that someone reads in its place when messages, edits or reactions change something above it. Only a new message takes a person to the end, if they wrote it or were there already.

## How unread marks work

`read_marks` holds one number for each person and place: they have read everything in it up to that message. A place is a channel or a thread. The number only goes up, so a slow device can't make old messages new again. The code is in [unread.go](../internal/unread/unread.go).

- **What is new:** `Load` finds it for every channel the person is in and every thread they follow, for the person's own state. It looks only at the ends of what they haven't read, so a long history costs nothing.
- **What doesn't count:** the person's own messages, deleted ones, and everything in archived channels or channels the person can't see. A notice counts for everyone except the person it is about, and a quiet one for nobody. What an agent writes counts for everyone, also for the person who asked it.
- **Where people start:** whoever joins a channel, or starts to follow a thread, starts from now. The exception is whoever a message makes follow a thread: the author of the first one, a person it names, or the others in a conversation. That message is new for them.
- **Who comes back:** someone who was removed and returns also starts from now, except in conversations, where nobody could write without them. They still follow their threads in public channels, but the replies sent while they were away count as read.
- **Losing a channel:** when someone leaves a channel, is removed from it, or it becomes private, their own state is sent again, without it. If they are added later, they start from now. Only the line that says who added them is new.
- **Who is told:** a message that is sent or deleted changes what is unread for the people in its channel or thread. `Changed` tells only their open pages, and only if they can see the channel. So everything that adds or deletes messages must call it, inside `Save`. A mark that changes nothing wakes nobody.
- **On the page:** [useReading.tsx](../web/src/useReading.tsx) counts a message as read once its end was in view, in the open tab of the window in use. It stops before the first message that wasn't in view, so jumping to the end skips nothing. The buttons for new messages come or go before anything counts, so a message that they cover isn't read. [unread.ts](../web/src/unread.ts) counts it at once and tells the server, at most about once a second for each place. A mark that still waits is sent when the page closes. One that fails is tried again, after pauses that grow to 30 seconds.
- **Nobody reads for someone else:** marks that wait are dropped when the person signs out, and the server refuses a mark if someone else is signed in by then.
- **After a gap:** if live updates were missed, the page marks nothing until it has loaded the messages again. Otherwise it would count the missing ones as read.
- **Holding still:** a list opens at the first new message. A channel loads up to 500 messages for that. If there are more, it opens at the end and offers a button. If what is unread comes more than a second later, the list stays where it is and offers a button instead. `StillView` keeps the text in place when the line for new messages comes, moves or goes.

## What an agent is

An agent is a line in `agents`, and never a person. It has no account, no role and no line in `members`, so no access check lets it in. The code is in [agents.go](../internal/agents/agents.go).

- **Whose it is:** it belongs to one person and is on one of that person's computers. The database refuses any other computer, because the line points to the computer together with its owner and workspace ([00019](../internal/database/migrations/00019_agents.sql)). Only that person can change it. The workspace's owners can't.
- **Its state** is never stored. The server works it out each time: "online" from the open connection, "needs a computer" when the computer was disconnected. So when a computer comes or goes, open pages load the agents again.
- **When its owner is removed**, it is archived in the same step. It stays archived until the owner comes back and restores it. After a password reset, it only needs another computer.
- **What someone types isn't lost:** [agentForms.ts](../web/src/agentForms.ts) keeps it while they look at another page, together with a refusal that came meanwhile. It belongs to the person's own store, [unsaved.ts](../web/src/unsaved.ts), so nobody else sees it. The page makes the ID of a new agent, so trying again after a lost answer finds the same agent.
- **An old page overwrites nothing:** a change names only the fields that the person changed, and what each one was before. If it's something else by now, the server refuses with `changed_meanwhile`, and the page shows both versions.
- **Who may use it:** the owner, and members whom the owner added ([00023](../internal/database/migrations/00023_agent_users.sql)). The page shows them to everyone in the workspace. Someone who is removed from the workspace loses this for good. While an agent is archived, nobody may use it.
- **A default agent** is each person's own, one for each workspace ([default.go](../internal/agents/default.go)). It comes with the list of agents, only while the person may use the agent. It changes no right, and starts nothing: the page suggests it, and the question before a start stays.
- **Asking from another package:** `agents.MayUse` in [sharing.go](../internal/agents/sharing.go) answers inside the caller's own step, and locks nothing. Adding and taking back lock the person whom it is about. So the answer stays true until the end of the step, if the caller has locked that person with `members.Lock` and the agent with `FOR SHARE`.
- **Secrets** are keys that an agent may use at one website, such as one to publish packages. **They are off:** the server never calls `KeepSecrets`, so the requests answer as if they didn't exist, and no page mentions them. The code is in [secrets.go](../internal/agents/secrets.go).
  - Only the agent's owner sees the list and changes it. The workspace's owners can't. No answer, event or log holds a value.
  - A value is encrypted with `SECRETS_KEY` for exactly one workspace, agent, computer, name and website. In any other line of the database, it doesn't open.
  - Archiving or moving the agent, disconnecting its computer, removing its owner and a password reset delete its secrets in the same step. The database refuses to move an agent that still has some ([00060](../internal/database/migrations/00060_agent_secrets.sql)).
  - Only a run that the agent's owner starts gets them. The question before the start names them, for the owner alone. The run's log says only how many there are, because everyone who sees the ticket can read it.
  - **On the computer,** [secrets.go](../internal/runner/secrets.go) fetches the values right before each start. They are only in the runner's memory, and the hider knows each one before anything else is said. A file with one stays off the branch, like a file with the API key.
  - Before the first value, the runner notes on the disk that the run gets secrets, in an empty file. The note stays until the run's copy is gone, because a file in there can still hold a value. After a restart, the values are gone and the note is there. Then unsaved work of that run gets onto no branch, no changed line is sent, and the page says why.
  - **After a restart, a later run doesn't go on in such a copy,** also if other runs came in between: the copy remembers all its runs. The next one gets a new folder with what is on the branch, and a new memory. The earlier copy gets another name, such as `APP-12-1-old-1` ([keep.go](../internal/runner/copies/keep.go)). It goes like other old copies, or when the person removes it. As always, a person's work in no commit holds up the run instead.
- `TestAnAgentIsNobody` tries every request with an agent's ID in the place of a person. It takes the requests from the API description, so it also tries new ones.

## How a folder is approved

Agents may work on a project only in a copy of a folder that the computer's owner approved. They do that with `workngn-runner allow APP <folder>` or in the desktop app on that computer. The code is in [folders.go](../internal/runner/folders.go) for the runner, and in [folders.go](../internal/computers/folders.go) for the server.

- **The computer decides.** Its list is in `folders.json`, beside the computer's key. The server has a copy for the page ([approved_folders](../internal/database/migrations/00027_approved_folders.sql)), with only the last part of each path.
- **The page can only take away.** Each yes has its own random ID, made by the computer. "Remove" marks that one. The server then sends `folders`, the runner sends its list, and the answer names what to remove. A computer that is offline does the same as soon as it is back. A later yes has another ID, so an old removal can't hit it.
- **Before every use**, `Runner.Folder` looks at the folder again. It must have the same path without links, and the same two numbers from the system: the folder's and the one of its `.git`. On Windows, only the path counts.
- **Always refused:** a folder that isn't the top of a Git project, one whose Git data lies elsewhere, one that holds the home folder or the runner's settings, or lies in those settings, and one that is, holds or lies in a place for keys, such as `~/.ssh`. The only list of these places is in [keyplaces.go](../internal/runner/keyplaces/keyplaces.go).
- **A new connection starts empty.** The list belongs to the key of one connection. After disconnecting, it's deleted, and wouldn't count anyway.
- **Who sees it:** everyone who can see the project. The computer can't name a project that its owner can't see.

## How mentions and the inbox work

A mention is written into the text as `<@person:ID>`, and `<@channel>` addresses the channel. The page shows the name instead. `<@agent:ID>` only names an agent and starts nothing, see "Asking an agent in a channel". The code is in [mentions.go](../internal/messages/mentions.go). `inbox_items` holds one line for each person and thing to know, and its code is in [inbox.go](../internal/inbox/inbox.go).

- **Who is told.** A personal mention can reach anyone who can see the channel, including a nonmember of a public channel. `<@channel>` reaches channel members except those who muted it. Muting keeps personal mentions and replies to followed threads. The writer gets no item and sees who could not be reached (`unreached`).
- **Once for each message:** a reply that also mentions a follower is one item, a mention. Sending again after a lost answer adds nothing, because the items are saved together with the message.
- **Following:** a mention by name makes the person follow the thread, unless they stopped before. `<@channel>` doesn't.
- **Editing.** A new mention notifies the person. When a mention disappears, `Unmention` in [inbox.go](../internal/inbox/inbox.go) drops the open item unless it still counts as a direct message, a channel message for someone who wants all messages, or a reply to a followed thread. Completed items stay done.
- **Deleting** a message ends its mention, reply, direct and channel message items in every inbox.
- **Losing a channel** ends its items in the same step, done ones too, through `LoseChannel`. Reading the inbox asks `visible_channels` again. Leaving a public channel only marks its messages and replies as done, through `LeaveChannel`. Whoever is removed from the workspace comes back to an empty inbox.
- **Tickets:** whoever is given a ticket gets the item `ticket_assigned`, unless they took it themselves. It ends when the ticket isn't theirs any more, and is marked as done when the ticket is done or cancelled. Whoever created a ticket gets `ticket_finished` when somebody else finishes or cancels it, until it's open again. A ticket can have its thread in another channel than its project, so an item can name two channels, and losing either one ends it. [assigned.go](../internal/tickets/assigned.go) adds the title when the inbox is read. The inbox keeps no copy, because somebody may have changed one that said too much.
- **Done:** people mark items as done, one by one or all up to the newest one they saw. Reading a channel or thread also clears its messages or replies, but not its mentions. Done items can come back for 30 days, and then they are deleted.
- **One row for several items:** the direct messages of a conversation, and the mentions and replies of a thread. The items stay separate in the database. `row` in [inbox.go](../internal/inbox/inbox.go) joins them for the list, the number and marking as done. `first` in the answer is the oldest message that the person hasn't read, or the oldest of all.
- **Clearing is undone by its moment:** everything cleared together has the same `done_at`. The answer names it, and sending it back opens exactly those items again.
- **Mentions in the menu:** each unread place has the number of its newest message that mentions the person and is still open in their inbox. The page compares it with how far they have read.
- **Decided by oneself:** whoever changes the status of a ticket, also by accepting a result, has the ends of its runs marked as done through `Settle`. Only their own items change.
- **Order of locks:** items come last of all, even after the workspace's counter. A change to other people's items takes the counter first, and the functions in [inbox.go](../internal/inbox/inbox.go) do that themselves. People change their own items without the counter, and lock nothing afterwards. Several items of one person are always locked in the order of their IDs. This way, someone who is being removed can't keep an item that was added at the same moment.
- **Live:** the person's own state has the number of open rows, and a mark that changes whenever the list does. The page then loads the list, so the state stays small.
- **The page** ([InboxPage.tsx](../web/src/InboxPage.tsx)) moves nothing that the person is reading. New items wait behind a button, and done ones stay in their place until the person leaves or shows the new ones, so a mistake can be taken back. Clearing goes up to the newest item on the page. After a change, the page loads the list again down to its last row, so it also learns what was done further down on another device. How a new list and the one on the page come together is in [inbox.ts](../web/src/inbox.ts).
- **Ordinary notices** mention nobody and put nothing into an inbox, because anyone can choose any name. The end of an agent's run reaches the inbox in its own way, see [How an agent gets to work](#how-an-agent-gets-to-work).

## How a run gets its copy

A coding agent never works in a person's own folder. [copies.go](../internal/runner/copies/copies.go) gives a ticket's first run a Git worktree on a branch of its own, in `~/workbench-runs`. [desk.go](../internal/runner/desk.go) makes the copy. A first run starts from the branch in the project's rules. If none is set, it uses the open branch.

- **The order:** `Make`, the optional prepare command, `Prepare`, the agent's work, then `Save`. The copy stays until `Remove`. The runner can recover after a crash. `Save` needs proof from `process.CheckGone` that no program of this run works any more, so the copy knows its run's ID. A list in the runner's settings folder is always written first, and only what is on it is ever deleted. The branch stays.
- **Git's data is out of the copy** while something works there. So nothing in it may expect Git to work. `Save` puts the `.git` file back, and then a person can use Git there.
- **No file in a copy decides what Git starts.** All work on a copy uses a small Git folder of our own, which shares only the project's objects. The few commands on the project itself, for the branch and the list of worktrees, switch off every hook and filter. Since Git 2.54, that includes hooks that are named in the settings.
- **Large files:** we do the work of Git LFS ourselves, in [large.go](../internal/runner/copies/large.go), so no program has to start for it. Projects with other filters are refused.
- **The prepare command** runs with the owner's rights, except that a Workngn on the same computer stays closed to it. The runner calls `d.install` only if the owner chose a branch. After installation, `AfterInstall` checks links and shared files as `Prepare` does. The copy keeps a private record of which paths changed during setup. A review marks matching files, including renames, with `prepared`. The diff and the totals still include all changes from the original comparison, so an agent can edit the same file. When an older server rejects the new field, the runner retries that piece once without it.
- **Links out of the copy** are refused, unless every step of the way lies in a folder that the owner listed under "May also read". Python needs that, because a `.venv` links to the installed Python. **This is only safe as long as the sandbox forbids writing in those folders.** Otherwise the agent could change files there through such a link. A closed folder stays closed under every spelling and second path, because we ask the disk which folder it is. We never follow one ourselves when saving or deleting.
- **Hidden files:** the agent can write ignore rules, and Git then leaves files out without a word. [hidden.go](../internal/runner/copies/hidden.go) compares with the rules from before the agent's work, and the result names new files that only newer rules hide. They aren't in the commit, and go away with the copy.
- **What no commit holds:** Git leaves out ignored files, and a person may change some after `Save`. [loss.go](../internal/runner/copies/loss.go) notes the size and time of every file. If something is new or changed, `Remove` deletes nothing and names it. `RemoveAnyway` is for a person's own yes, and only to exactly what they saw. Remove first moves the folder aside, to a name of the same length, such as `APP_12_1` for `APP-12-1`, checks it there, and only then deletes it. So nothing is missed that an editor saves meanwhile, or that a person does after a Remove that broke off. After a `Make` that was killed, the folder is compared with the starting commit in the same way.
- **A follow-up run goes on in the earlier copy.** `Continue` in [continue.go](../internal/runner/copies/continue.go) first takes Git away from the copy, so that nobody commits while it looks. If anything isn't in a commit, it changes nothing and names it. That includes files that Git ignores, such as `.env`, but not what changed in an ignored build folder that the earlier run already had, such as `node_modules`. Those files stay noted as a person's, so `Remove` still asks about them. One single write then gives the copy to the new run. After a crash before it, `Settle` puts everything back; after it, `Save` is enough. If the folder is gone, there is a new one from the branch. The prepare command never runs on a branch that has an agent's work.
- **`First` and `Start`:** `First` is where the ticket's first run in this copy began, and `Start` where the newest one went on. The files in the result are those of the newest run, counted from `Began`: if a run goes on after a question, `Start` moves on and `Began` stays. The warnings about hidden files and hooks count from `First`, because whoever opens the branch gets all of it.
- **The agent's memory:** the copy's notes hold the number of Claude Code's session and what it has cost so far. Claude Code counts earlier runs of a session too, so we subtract them. If the session is gone, the agent gets a new one and its earlier summary.
- **Old copies go by themselves,** in [old.go](../internal/runner/old.go). When no agent works, the runner checks once an hour unless it just removed a copy. Then it checks again on the next pass. It asks the server which tickets have been Done or Cancelled for 7 days and have no open run. That answer is never enough, because a server can be taken over. `RemoveOld` in [copies/old.go](../internal/runner/copies/old.go) also wants that the copy was saved 7 days ago by this computer's clock, that some branch still has its commit and the one that a person has open there, and that nothing of the agent is outside of the commit: no file that was left out or held back because of a key, and none that Git ignores, unless it was there before the agent or lies in a folder for programs, such as `node_modules`. The project's folder must still be approved. Then `Remove` checks every file as always. If something speaks against it, the copy stays, and the runner says why, once. If a person deletes that folder, our notes go too. Git's own note stays, because maybe the folder was only moved, and Git needs the note to work there. We only take our lock off it. A run can still go on later, in a new copy from the branch. A squash merge followed by deleting the branch looks like lost work, so such a copy stays.
- **What stays until a person removes it:** copies of deleted tickets, of a connection that has ended, and those with work that is on no branch. `workngn-runner copies` shows them. `workngn-runner copies --remove APP-12-1` removes one. If something in there is on no branch, it names the files and asks for a yes to exactly those. It refuses while an agent works there.
- **A folder that isn't there:** if the whole runs folder is missing, for example with its disk, the copy stays on the list. If only the folder of an unsaved copy is missing, it also needs a yes.
- **What isn't noticed yet:** when a person removes a copy themselves, a saved commit that is on no branch any more; an ignored file that a person writes in the last moment of `Save`; a version that was only staged; and a file with the same size and time as before. The copy's temporary folder goes away without any check, and the page must say so.
- **Hooks and other programs that Git starts:** a project can name its own files as Git hooks, for example with Husky, or as programs that compare, filter or merge. `Result.Hooks` names those that changed during the run, because they start when a person uses Git in the copy. We ask Git as it will be there, because settings can depend on the folder and the branch. `Result.Unclear` names the settings that we can't follow, for example a command that first goes to another folder. The page must show both. What such a program starts in turn, we can't know.
- **Killed in the middle:** a Git that is still working holds the copy's lock, so a second try waits for it. The prepare command ends together with the runner.

## Asking an agent in a channel

Channel questions are off in the standard runner. The project rules have a field for answers, but neither the terminal nor the app offers it. The server keeps each question in `agent_answers`, separate from runs ([answers.go](../internal/answers/answers.go)).

1. **The page asks who can answer** (`Offers`). If nobody has switched answers on for a project of this channel, the list is empty, and the page offers no agent. It only says that agents don't answer in channels yet, once someone types the name of one after "@". Otherwise [asking.ts](../web/src/asking.ts) says before sending who answers, where and for how much at most, or why not.
2. **Sending is the yes.** The message carries `ask` with the agent, the project and the computer that the person saw. The server saves both in one step, or refuses both. A name typed into a text asks nobody, and neither does an edit.
3. **The computer takes the question** (`Take` in [take.go](../internal/answers/take.go)), one at a time. Until it has ended that one, it gets the same again. It gets up to 40,000 characters of the thread ending with the question. Earlier agent answers count, but other notices stay out.
4. **The answer comes back** (`End`). `Place.PostAnswer` in [messages](../internal/messages/answers.go) makes it a reply. Names in it call nobody. The reply counts as unread for followers. Only the person who asked gets an inbox item.

**Everyone in the channel reads the answer,** so `problem` in [answers.go](../internal/answers/answers.go) checks the same things at the question, at the taking and before posting: the person who asked and the computer's owner see the channel, the channel is the project's home, the folder is still approved with answers on, and the person may use the agent. Before posting, `hold` locks all of that, so nobody can leave the channel in between. If something is missing, the answer is thrown away, and only its cost is kept. A waiting question ends after an hour, and a taken one after 10 minutes.

**Who may delete an answer:** the person who asked, the agent's owner and the workspace's owners. Nobody can edit it. The page shows its links as text, because nobody checked them.

### How an agent answers a question from a channel

The runner requires a starting branch and permission to answer in the project rules. The code is in [answering.go](../internal/runner/answering.go) for one answer, and in [answers_work.go](../internal/runner/answers_work.go) for fetching and sending.

- **What the agent gets:** the thread, and the files of the last commit on the branch in the rules, in a new folder ([reading.go](../internal/runner/copies/reading.go)). Files that aren't in the commit aren't there, and neither are Git's data and files that usually hold keys. A link becomes a small file with its target as text, so it opens nothing.
- **What it can do:** `Read`, `Glob` and `Grep`. If Claude Code names or uses any other tool, or looks outside of the folder, it is ended and the answer is thrown away.
- **The rules are asked again and again:** before the server is asked, before the agent starts, while it works, and right before the answer is sent. After a no, the server gets the cost and no text.
- **If a program of an answer may still work,** nothing else starts on this computer, neither a run nor an answer.
- **Limits:** 5 minutes and US$1 for an answer, US$10 a day for all of them. An answer goes before waiting runs, but never beside a run.
- **After a crash,** the server hands the same question out again. The computer has already counted what it may have cost, so it says that there is no answer and pays nothing more.
- **The server never gets an error's text,** only one word, because an error can name a path.
- **What only a real run can show:** whether Claude Code's three tools really can't leave the folder. The sandbox covers only commands. Our own second look sees what the agent asked for, not what the tool then did. All tests use a pretend Claude Code. A real run must come before answers are switched on.

## What agents may cost in a day

All runs on a computer together may cost an estimated US$50 a day. That is the usual limit. [spending.go](../internal/runner/spending.go) counts it on the computer itself, so it also holds if someone took the server over.

- **The owner chooses the limits** with `workngn-runner rules --change`: up to 240 minutes and US$50 for a run, and US$200 a day. [limits.go](../internal/runner/limits.go) keeps them in `limits.json`, beside `spending.json`. They count for all projects. The computer sends those for one run with every report, and the server only names them in the question before a start. If the file can't be read, nothing starts.
- **Before a run starts**, the most that a run may cost there, usually US$10, is saved for it in `spending.json`, in the runner's settings folder. That is the most for any run, also if the server names a smaller limit. If it doesn't fit, nothing starts. At the end, the real cost replaces it. After a crash, without a known cost, or if nobody knows whether Claude Code has started, that amount stays.
- **No stretch starts twice.** The runner remembers each start for 90 days and refuses one that it knows. So a server that was taken over can't hide what a run has cost.
- **A day** goes from midnight to midnight by the computer's clock. A run counts on the day on which it started. If the clock is set back, what counted for a later day still counts.
- **The server only shows it,** and never decides from it that a run may start. While too little is left for one run, the runner asks for no new run, and each report says until when. The ticket then says why the run waits.
- **Disconnecting doesn't reset it.** If the file can't be read, or is missing on a computer that once had it, nothing starts, and the runner names the file.

## How a run's log is kept

**Runs keep unsent lines in memory.** [journal.go](../internal/runner/journal.go) counts the lines and sends them about once a second. It retries after a lost connection and sends the rest before it tells the end. It drops a group of lines if the server replies `not_found` or `invalid_request`. [log.go](../internal/runs/log.go) saves each number once, up to 10 MB for a run. An open log on the page asks for new lines every 2 seconds, and each time the server checks that the person can still see the ticket. After 90 days, the log and the agent's text are deleted. If the runner itself crashes, lines that it hasn't sent yet are lost.

The separate [disk journal](../internal/runner/journal/journal.go) has its own recovery protocol. The runner does not use it for live runs.

- **The order:** `Open`, then `Append` for each event. `Next` gives the next group to send, and `Confirmed` remembers what the server has. Only one can have the log of a run open.
- **A number always means the same event,** so sending twice changes nothing. A half line from a killed runner is cut off, and its number is free, because nobody was told about it. A damaged line keeps its number and becomes a note. `Next` waits until the events are safe from a power cut before it hands them out.
- **`Resume` comes first on every connection,** with the highest number that the server has. The highest number that was handed out is saved in a file of its own before `Next` returns, so a log that lost its end goes on behind it, also after several restarts. If that file is lost too, the log goes on behind the server's number. Then it rather stores an event twice, under a note, than loses it.
- **What the server can't keep is replaced:** broken UTF-8 and the zero character. Otherwise one event would hold up all others. An event that can't be read counts as damaged after three tries.
- **Size and write errors.** The log ends at 10 MB with a note. If the disk is full, `Append` returns an error, and the caller can continue. The next event that fits comes after a note that says how many are missing. `State` shows the problem at once. If the runner is killed before that note, nothing in the log tells about them.
- **Removing:** `Remove` for one run, and `RemoveOlder` for all whose last event is older than a time. Both also delete what the server doesn't have yet.

## Whether a computer is ready for agents

Agents need Git and their chosen coding tool on the computer. The runner looks when it goes online, and when the computer's owner clicks "Check again" on the Computers page. The code is in [check.go](../internal/runner/check.go) for the runner, and in [tools.go](../internal/computers/tools.go) for the server.

- **What is started:** `git --version`. The runner asks Claude Code for `--version` only if this build may start it. Otherwise it reports `found` when the program is there. With the corresponding tool enabled, the runner checks Codex's version, OpenCode's if a service is configured, and Kimi's if a key is available. OpenCode and Kimi also require Sandbox Runtime. On a Mac without Apple's tools, starting `git` would open a window that offers to install them. So the runner asks `xcode-select -p` first, and then starts Apple's real Git. Each program gets 20 seconds and a helper that ends it, together with everything it started ([programs.go](../internal/runner/programs/programs.go)).
- **What the server gets:** one fixed word for Git ([computer_tools](../internal/database/migrations/00032_computer_tools.sql)), its version if it is too old, and for each coding tool a fixed word, its version, and whether there is a key ([computer_coding_tools](../internal/database/migrations/00048_computer_coding_tools.sql)). An older runner says it only for Claude Code. The server refuses everything else, and adds the time. What a program printed never leaves the runner, not even in an error.
- **Other AI programs** that we know, including ChatGPT, the Claude app and Kimi when its adapter is off, are only named to the person at the computer ([others.go](../internal/runner/others.go)). We look whether a file with the right name is there, and open or start nothing. The server never hears of them, because they say something about the person.
- **Unknown is never ready.** This covers no answer, a strange answer, and a runner that wasn't built to start the real Claude Code.
- **Choosing an agent's tool.** [agents.go](../internal/agents/agents.go) checks `canUse`. A tool reported as disconnected is refused. Claude Code needs no readiness report. Codex, OpenCode and Kimi must be `ready`. [AgentForm.tsx](../web/src/AgentForm.tsx) also shows Kimi when it needs connecting or the agent already uses it.
- [events.go](../internal/runner/claude/events.go) checks the version Claude Code reports at startup. [Taking work](#how-an-agent-gets-to-work) has a separate check.
- **"Before this agent can work"** on the agent's page lists what is missing, in the order in which someone does it: a computer, online, the programs, a folder, a key. The page works it out from the computers and the approved folders ([beforeWork.ts](../web/src/beforeWork.ts)), so the server has no answer of its own. Only the agent's owner sees the steps. Others read that something is missing, but not about folders, because a folder may belong to a project that they can't see. A runner that can't keep a key adds no step for it.
- **At most one check in 5 seconds.** An earlier question waits.
- **Programs that an app can't find:** the runner adds `~/.local/bin`, `/opt/homebrew/bin` and `/usr/local/bin` to its list of program folders when it starts, and nvm's newest folder that has Claude Code, because an app that wasn't started from a terminal doesn't know them.

## How a person's API key for Claude Code is kept

Each person uses their own key from Anthropic. The code is in [key.go](../internal/runner/key.go) and [apikey.go](../internal/runner/apikey/apikey.go).

- **Where it lies:** in the Mac's Keychain, through Apple's program `security` ([keychain.go](../internal/runner/keychain/keychain.go)). The [first real runs](../internal/runner/claude/firstruns/README.md) try whether an agent can read it there. The key goes to `security` through its input, never as an argument. Other programs of the same person could read it. On Linux there is no place yet, so the runner says that it can't keep a key, and starts nothing. Every place is an `apikey.Place`, and tests use one in memory.
- **What stays closed:** Claude Code beside a Workngn, our tools for the workspace together with the connected ones, and answers in channels. No real run has tried them. Three constants in [real.go](../internal/runner/real.go) open them, one each.
- **It never leaves the computer**, except to Anthropic. The server only hears `there`, `missing`, `unknown` or `unsupported`. No message, error or log contains it.
- **How it gets there:** the person types it after `workngn-runner key`, where it stays invisible, or in the Mac app's own window, which answers the runner's `keyQuestion` ([key.rs](../desktop/src/key.rs)). The app offers this only if `check` says that the runner has a place for a key. A key in a command or from another program is refused, because the shell would remember it.
- **What we check:** its form, so nothing in it can become an order for another program. A key pasted in more than one line is refused, because its first line can look like a whole one. After saving, the runner reads it again.
- **For a run:** `Runner.APIKey` reads it for the checks that keep keys out of saved work and changed lines. Beside a Workngn on the same computer, a run with Claude Code gets it too, through the relay. Pretend runs get no real one. "No key" and "couldn't read it" are two errors.
- **Disconnecting** keeps the key, because it belongs to the person. `key --delete` removes it from the computer, but it works at Anthropic until it's deleted there.

**A second key, of OpenAI or Google, is only for OpenCode** ([company_key.go](../internal/runner/company_key.go), [company.go](../internal/runner/apikey/company.go)). Only a runner that may start OpenCode has the command for it: `opencode key openai`, `opencode key google` or `opencode key --delete`. In the app, the same window as for Claude Code's key asks for it. Both companies share one place, so the text says first whose key a new one replaces.

**A key of Moonshot AI is only for Kimi,** and has a place of its own, so somebody can have it beside one of OpenAI for OpenCode. Its form refuses other companies' newer keys, and those of the Kimi subscription that name it: the subscription has no price for a request, so there would be no cost limit. `kimi key` says first that what is sent may be used for training. In the app, the same window as for Claude Code's key asks for it, with the runner's text for Kimi.

- **Separate stores.** Claude Code, OpenCode and Kimi have separate key stores. Only Claude Code's has a real place so far, in the Keychain of a Mac. The company's name and the key are saved as one text, so a key never stands beside the wrong name, also if something fails while it's replaced.
- **Each company gets only its own key.** `keyFor` in [coding.go](../internal/runner/coding.go) compares the company of the address with that of the key, right before each start. If they differ, nothing starts. The key for Claude Code is never asked for here.
- **It's in no start settings and no arguments,** because on a Mac every program of the person can read those of the others. Only the runner has it in memory, and its relay adds it to each request. In the tests, every pretend program refuses to start if it finds the key there.
- **It counts as a known key** for the checks that keep keys out of saved work, changed lines and the log. If the place can't be read, no work is saved on the branch until it can.

## How the desktop app talks to the runner

The desktop app starts the same runner program with `--app` right after the command. The runner accepts `connect <address>`, `run`, `status`, `allow <prefix> <folder>`, `folders`, `forbid <prefix>`, `rules <prefix>` for a project, `rules` for the computer's limits, `check`, `coding-tools` with nothing, `connect [name]` or `disconnect <name>` after it, `key` or `key --delete`, `opencode` or `opencode --delete` if it can start OpenCode, and `kimi key` or `kimi key --delete` when Kimi is enabled. Then the runner writes messages instead of sentences, one JSON object on each line, and reads the answers in the same way. The code is in [app.go](../internal/runner/app.go).

| From the runner | Fields |
|---|---|
| `code` | `code`, `secondsLeft` |
| `question`: is this you? | `email`, `name`, `workspace` |
| `connected` | `computer`, `workspace` |
| `online`, and `offline` while it tries again | |
| `work`: an agent has started, or is over | `tickets`, always the whole list, such as `["APP-12"]`, or `["a question in a channel"]`. It's empty once the work is saved, or the server has the answer. Without this message, no agent works. `offline` doesn't change it, because an agent goes on for a while without the server |
| `status`, only for that command | `connected`, `unfinished`, `server`, `computer`, `workspace` |
| `folderQuestion`: may agents work here? | `server`, `prefix`, `project`, `workspace`, `folder`, `instead` (the folder until now, or empty), `people` (others who can use an agent on this computer), `name` (what others see of the folder) |
| `folders`, only for that command | `server`, `workspace`, and `list`, each with `prefix`, `project`, `folder` and `problem` (empty, or why it isn't used now). Projects without a folder are in it too, with an empty `folder`, so that the person can choose one |
| `rules` | `prefix`, `project`, `suggested`, `left` and `rules` ([app_rules.go](../internal/runner/app_rules.go)). If other rules count by the time of the yes, it comes again with a `text`, and with `lines` for what is new |
| `rulesQuestion` | `lines` and `risks`. Only a yes saves the rules |
| `limits` | `limits`, `most` and `risks` ([app_limits.go](../internal/runner/app_limits.go)). It comes again with a `text` in the same case |
| `service`: who answers OpenCode | `address` and `model`, both empty if nothing is chosen ([opencode_ai.go](../internal/runner/opencode_ai.go)) |
| `serviceQuestion` | `address` and `model` as they would be saved, `answers` (whether a program listens there right now, and missing for a company, which nobody tries) and `risks`. Only a yes saves them. After a no comes `serviceAgain` with an empty `text` |
| `rulesAgain`, `limitsAgain`, `serviceAgain` | `text` for another try. `serviceAgain` has `company` (`openai` or `google`) if only its key is missing. Then the form leads to the window for the key, and back to what was typed |
| `tools`, only for `check`, which also works before connecting | `git` (`ready`, `missing`, `tooOld` or `unknown`), `gitVersion` (only if it is too old), `claude` (also `tooOld`, `needsPackages`, `found` or `unsupported`), `version` of Claude Code (or empty), `key` (`there`, `missing`, `unknown` or `unsupported`), `text`: what to do (or empty), and `others`: a `name` and a `text` for each other AI program that was found. A runner that can start OpenCode adds `openCode` with `state` (`none`, `chosen`, `noKey` or `unreadable`), `address` and `model`. `openCodeKey` has the same words as `key`, and says nothing about whose key it is, because `check` doesn't read it. Without `openCode`, the app shows nothing about OpenCode. One that can start Kimi adds `kimiKey`, with the same words as `key`. `noTool` is true if Claude Code works here, but no coding tool is connected. A word that the app doesn't know counts as `unknown` |
| `codingTools`, only for `coding-tools` | `list`, each with `tool`, `name`, `state`, `version`, `connected` and `problem` (why agents can't use it now, or empty), and `others` as in `tools` |
| `codingToolQuestion`: may agents use this one? | `tool`, `name`, `version`, `risks` and `problem`. "Connect all" sends one after the other, each after the answer to the one before |
| `keyQuestion`: the person's API key, after `key`, `kimi key`, `opencode key openai` or `opencode key google` | `saved` (whether there is one, as `key` above), and `text`, which the window must show |
| `ended`, the last line except after a successful `status` | `reason`, and `text` for people |

- **To the runner:** `{"kind":"answer","yes":true}` and `{"kind":"stop"}`. An answer counts only while a question waits. Anything but `true` is a no. The app sends edited `rules` or `limits`, or a `service`, under a field of the same name. Sending valid limits saves them. After `keyQuestion`: `{"kind":"key","key":"…"}`, or an empty key if the person changed their mind. The runner checks the format for each provider. The app keeps no copy and writes it into no log.
- **A yes replaces only what was shown.** Rules and limits can change in another window at any time. So the runner compares under its lock, right before it saves. If something else counts by now, it saves nothing. The app's fields keep what the person typed, and take the new value where they had left the old one. The terminal ends with a sentence instead.
- **Confirming changes in the app:** `forbid`, `key --delete`, `coding-tools disconnect`, `kimi key --delete` and `opencode --delete` don't ask. The app asks before each. The person starts `allow` in the app's own window, and picks both the project and the folder there. A page names neither. The window shows the whole question, and says that the project's own scripts can run with the person's rights.
- **Why it ended:** `done` (then `text` also says what didn't work, such as a server that didn't hear of it), `badFolder`, `badKey`, `noPlace` (this runner can't keep a key), `stopped`, `refused`, `codeExpired`, `notConnected`, `alreadyConnected`, `unfinished`, `alreadyOpen`, `disconnected`, `notMember` (it was disconnected because the person was removed or left), `takenOver`, `unsupported` (agents can't work on this system at all, such as Windows), `wrongVersion` or `error`. After `unfinished`, `status` says which server to connect to again.
- **If the app crashes**, the pipe closes. That counts as `stop`, so the runner still tells the server, and ends by itself.
- **The app is only a window.** The runner makes and keeps the computer's key, and no message from it contains any key.
- Both sides ignore unknown kinds and fields.

## How files work

The code is in [files.go](../internal/files/files.go), and the requests are in [files.go](../internal/httpapi/files.go) of `httpapi`. `files` has a line for each file, and its content is in the folder `FILES_FOLDER`, under the file's ID. Only [folder.go](../internal/files/folder.go) knows about the folder, so another kind of storage can replace it.

- **Two steps:** the page uploads each file and gets an ID. A message or reply then takes up to 10 of those IDs, and only unsent files of the same person.
- **Who can open one:** whoever can see its message at that moment, by the rule in "Who can see a channel". An unsent file is only for its uploader. Everyone else gets the same answer as for a file that doesn't exist, so a copied link gives nothing away. API responses use `Cache-Control: no-store`. The file ID serves as the `ETag` so an interrupted download can resume.
- **Nothing uploaded runs in our site:** the server looks at the content, never at the name. PNG, JPEG, GIF, WebP and PDF may open in the browser. Everything else, web pages and SVG included, is only downloaded. A PDF only opens in its own tab, never inside our page, because its script could ask for a password there. If you add a type, make sure that it can't contain a script.
- **The size of a picture** comes with it, as people see it, so the page can keep its place free. [pictures.go](../internal/files/pictures.go) reads it from the header and never unpacks the picture. A picture without a usable size is only downloaded.
- **A picture forgets its place:** after the upload and before anyone can open the file, [place.go](../internal/files/place.go) writes zeros or spaces over the place where it was taken. The file keeps its length and nothing in it moves, so a damaged or unusual picture is never cut. A note in a JPEG, PNG or WebP that it can't read for certain goes as a whole, apart from the turn. [features.md](features.md) says which files are covered. The check runs only on upload.
- **Nothing is left over:** the line is written before the content, and deleted after it. Deleting a message closes its files in the same step, and then deletes the contents. If that fails, the hourly clean-up does it. It also deletes uploads that nobody sent within a day. Someone who is removed from the workspace loses their unsent files, and what they sent stays.
- **The limit:** an upload counts from its start, with the size that the browser announced. So many at once can't pass the limit together. Each person can have 20 unsent files. After that, those older than an hour give way.
- **A message can have files and no text.** Whatever shows or sends on a message's text must also use the names of its files. A summary gets the names, never the contents.

## How an export is made

An owner downloads the public part of a workspace as one zip file ([export.go](../internal/export/export.go)). It's made to be passed on:

- **It never asks what the owner can see.** Owners can be in private channels too. So it doesn't use `visible_channels`. Each query says itself that the channel must be public, and for a ticket both its project's channel and the one of its thread.
- **It doesn't tell that something private exists.** What it leaves out is always the same sentence, without a number. A link to a hidden ticket is just missing.
- **The texts are from one moment** and wait in a temporary file, so a slow download doesn't keep the database busy. The files follow one by one. Before each one, the server looks again whether the person is still an owner, which otherwise ends the download, and whether the file is still public. `missing-files.txt` lists the skipped ones.
- **Half an export never looks complete:** once the download has begun, an error breaks the connection, and the browser says that the download failed.

If you add something that belongs to a channel or a ticket, decide whether it belongs in here too.

## How a workspace is deleted

- **Deleting removes everybody at one moment.** Every present member's `removed_at` gets the same time as the workspace's `deleted_at`. So the checks that keep a removed person out also close the workspace, for requests, live connections and computers. There is no second check that a new request could forget.
- **Connections of computers, invite links, keys and secrets go at once,** in the same transaction. The next check of the runs stops them.
- **Bringing it back** lets in only the people who were removed at exactly that moment. Whoever had left before stays out.
- **After 30 days it is erased.** The hourly clean-up, which also runs at each start, first marks the workspace, so that nobody can bring it back any more. Then it deletes each file's content and its line, and once no file is left, everything else in the database at once. After a stop in the middle, it goes on where it was.
- **A new table goes with its workspace** through `ON DELETE CASCADE`. A foreign key to such a table without any `ON DELETE` has to be `DEFERRABLE`, because the tables point at each other. `TestEveryTableGoesWithItsWorkspace` fails when a table is forgotten.

The code is in [delete.go](../internal/workspaces/delete.go).

## Who can see a channel

One small function in the database decides: `visible_channels`, in [00025](../internal/database/migrations/00025_direct_messages.sql). It answers with every public channel of the workspace, and the private ones and conversations that the person is in. Workspace owners get no exception, and whoever was removed from the workspace sees nothing private.

- Requests that look up a channel by ID use `Find` or `FindAny` in [channels.go](../internal/channels/channels.go). Both ask the rule, and answer "not found" for a hidden channel, exactly as for one that doesn't exist. `Find` also refuses direct messages. A new request about a channel, or about something in it, must use one of them or ask the same rule.
- The live connection leaves out changes in channels that the person can't see.
- **Names:** only public channels must have different names. So "this name is taken" never gives a private channel away.
- **Losing a channel:** someone who leaves a private channel or is removed gets a live update that nobody else gets, and that doesn't name the channel (`PersonID` in [events.go](../internal/events/events.go)). Their open pages then load the list again. When a public channel becomes private, everyone gets such an update, because everyone knew the channel.
- **Creating a channel** can be tried again after a lost answer: the page sends the same `requestId`, and gets the channel that was already created. The server makes the channel's ID from it, the workspace and the person, so nobody can choose an ID to find out whether a hidden channel has it.
- **Being removed from the workspace** ends the same things. If the person comes back with a new link, a page that stayed open hears that it lost channels. This counts as a change for every removal, so the numbers don't tell who was in a private channel.
- **Being added** to a private channel makes the person's open pages load everything again. The live connection left out the changes that they couldn't see, so someone who was in the channel before would miss those messages.
- **Threads:** whoever loses sight of a channel stops following its threads, and a reply to their message doesn't make them follow again. A line in `thread_followers` still never proves that someone may see the thread, so ask the rule as well.
- **Adding someone** posts a notice in the channel, which also says that they can read the earlier messages. The code is in [people.go](../internal/messages/people.go), and everything else about who is in a channel in [people.go](../internal/channels/people.go) of the channels.
- A project has a home channel that never changes. Who can't see the channel can't see the project either, and an archived channel makes its projects read-only. The code is in [projects.go](../internal/projects/projects.go).
- A ticket is only there for people who see both the channel of its thread and its project's home channel. Everyone else gets the same answer as for a ticket that doesn't exist. One gap stays: who already knows the ID of a hidden ticket or project can learn that it exists, because a new one with the same ID is refused. IDs are random, so nobody can guess one. The code is in [tickets.go](../internal/tickets/tickets.go).
- **A ticket from a thread** keeps the thread where it is. Both channels must be public, or the thread must be in the project's home channel, so the same people see both. The server locks the channels in order of their IDs, checks their privacy and then locks the first message. A thread has one ticket at most. Someone who can't see that ticket learns only that there is one. The code is in [thread.go](../internal/tickets/thread.go).
- While the project's home channel is open, everyone who sees a ticket can change it, and it can only be assigned to someone who sees it. All changes go through one function in [change.go](../internal/tickets/change.go), which locks the project, writes the history and tells the open pages. A new description says which version it started from, and the server refuses it if there is a newer one, so nobody overwrites a text they haven't seen.
- **Short texts work the same way, without a version.** A new title, a new text of a message, and a new name or prefix can say what they started from: `titleFrom`, `textFrom`, `nameFrom`, `prefixFrom`. If it's something else by now, the server refuses with `changed_meanwhile`, and [Meanwhile.tsx](../web/src/Meanwhile.tsx) shows both. Sending the same text again is no conflict, so a repeat after a lost answer works. Whoever sends no such field replaces what is there.
- **An answer can be late.** An older answer to an edit never replaces a newer text on the page, and after saving a project, a channel or a workspace the page asks for the list again.
- **Links between tickets** are rows of their own, also the one to a parent. Each is stored once and read from both sides. Whether a ticket is blocked isn't stored, but worked out on every read. Two people could each add half of a loop at the same moment, so the server saves the link, takes the workspace's counter, and only then looks for a loop. A hidden ticket is left out of the links and of the history. Only the fact that one blocks is told. `tickets.Blocked` answers the same question for the server itself. The code is in [links.go](../internal/tickets/links.go).
- The order on the board is the same for everyone. The page says which ticket a card goes below or above, and the server finds the place while the project is locked, see [place.go](../internal/tickets/place.go).
- The board shows a move at once, and sends the moves one after the other, see [useMoves.ts](../web/src/useMoves.ts). A move that fails goes back, and the card says why.
- **On the page:** [ChannelPeople.tsx](../web/src/ChannelPeople.tsx) shows who is in a channel, beside it. Like a thread, it has its own address, so the back button closes it. Only one of the two is open at a time. Use [ChannelName.tsx](../web/src/ChannelName.tsx) wherever a channel is named in a list or heading: it marks private ones, because names can repeat. A page that loses a channel shows the same as for one that doesn't exist.

`TestAPrivateChannelDoesNotExistForOthers` tries every request as someone outside. It fails when a new request forgets the rule. A new request that changes something and has no channel in its address must be added to its list, so that somebody thinks about it.

**What still shows a little, and we accept:**

- The number in live updates also counts changes in hidden channels. So it shows that something happened somewhere, but not what or where.
- The live connection reads up to 200 changes at once, checks what the person may see, and then sends them one by one. On a very slow connection, some can still arrive after the person was removed. They are all from before the removal.
- Sending a message with the ID of a hidden message answers "ID taken". The IDs are random, so only someone who already knows the message can ask.

## How an agent gets to work

1. **A person gives the ticket to an agent, and it's in Todo.** Which one comes last doesn't matter. [change.go](../internal/tickets/change.go) then asks [runs.go](../internal/runs/runs.go) to start a run in the same transaction, so there is never a ticket in Todo with a lost run. Changing the agent stops its run. Leaving Todo stops a waiting run. A working run continues when the ticket moves to In progress and stops if it moves to another status outside Todo.
2. **The computer asks for work.** `startWork` in [work.go](../internal/runner/work.go) starts polling only when `tool.Pretend` names a program. It asks every 30 seconds, and at once when the server says that there is something. It saves a claim ID first and reuses it after a lost answer. It confirms an open run with the server before starting it.
3. **It writes the run down, and then starts it.** After a crash, it reports the saved pause if there is one. Otherwise it reports an unfinished stretch as interrupted. It never starts the same stretch twice.
4. **The page hears about it as about any change of a ticket,** and loads the runs again. So nobody outside a private channel notices them.

**Nothing starts without a yes.** The page shows what `Preview` in [runs.go](../internal/runs/runs.go) returns: the agent, the computer and the limits. The change that starts the run must carry exactly that. Otherwise the server refuses all of it with `start_needs_yes`, and [StartQuestion.tsx](../web/src/StartQuestion.tsx) asks. So no page can forget the question. The yes also names the status, the agent and the newest run that the ticket had when the person saw it (`Seen` in [tickets.go](../internal/tickets/tickets.go)). If one of them is different now, the server refuses it with `changed_meanwhile`. Otherwise, of two people with the question open, the second could stop the first one's run, or pay for the same work twice. The run counts because a whole one can pass and leave the status and the agent as they were. The page then shows the ticket as it is, and asks again if the change could still start an agent, but not in In progress, where one may be at work ([starts.ts](../web/src/starts.ts)).

**A run waits while its ticket is blocked.** The server checks this when a computer asks for work, and again in the step that hands the run out. Finishing the other ticket or removing the link changes what `Hint` in [take.go](../internal/runs/take.go) returns, so the computer asks again at once. Approving the missing folder does the same.

**The agent gets exactly the text that its starter saw.** The question shows it, and the yes contains a mark of it. [text.go](../internal/runs/text.go) saves it with the run, in `run_parts`. If the title or the description changes before the start, the run waits. A changed or deleted message is left out. Once the original of a part has changed, its copy is hidden at once and emptied within an hour, because it could be a password. [task.go](../internal/runner/task.go) packs the ticket as JSON, after our own rules.

**Nothing starts without an approved folder.** The server hands a run out only if the computer's folder for the project isn't taken back. Right before the start, the runner checks its own list and the folder on the disk.

**The ticket follows its run** in a second step, [follow.go](../internal/runs/follow.go): to In progress when a computer takes it, and to In review when it has finished. The column `told` says which steps are still open, and the regular check repeats them. So a problem with the ticket never keeps a run open. In the ticket's history, the agent did it.

**"Needs attention"** isn't saved anywhere. [tickets.go](../internal/tickets/tickets.go) works it out from the ticket's newest run: it failed, was stopped or was interrupted, the ticket is still In progress, and still belongs to that agent. So it goes away as soon as someone moves the ticket or gives it to someone else. **Retry** beside such a run moves the ticket to Todo. There is no other way to start a run, so it asks the same question and checks the same rights.

**The thread hears of it** in the same step, so each line comes only once: "Claude started on APP-12", and then that it finished, failed, was stopped or was interrupted.

- **What the line says:** the names of the agent and the ticket, the state, and how many files changed. We write it, never the agent, and nothing from the log gets in. A run that ends while it waits writes nothing.
- **Who sees it:** whoever can see the thread. The column `run_id` of `messages` leads to the run and its agent. The author in the database is the person who started the run, because every message needs one, but the page shows the agent.
- **Who is told:** the start is a quiet notice. The end counts as unread for those who follow the thread. A question that still needs an answer goes to the starter's inbox, and a command request also goes to the computer's owner. The person who started the run finds the end in their inbox, if they can still see the ticket and didn't stop the run themselves. That item works like the one for an assigned ticket: it needs both channels, and gets the ticket's title as it is now.
- **The number of files** is only what a person's computer says, so one above 100,000 is left out.
- **Where nothing is written:** in an archived channel, and in a thread outside the project's channel once that one is private, because people there can't see the ticket. The run ends anyway.

**Linked tickets and the project's file** are parts of that text too. [context.go](../internal/runs/context.go) has the server's part.

- **A linked ticket** goes along only if every private channel that it needs is one that this ticket needs too, see `SeenByAll` in [links.go](../internal/tickets/links.go). So everyone who can see this ticket can see the other one, also people who come later. This is asked again when a computer takes the run and each time someone reads the text. The starter's own rights aren't enough, because others read the text and the log.
- **The project's file** has the name that the coding tool gives, see `ProjectFiles` in [tool.go](../internal/runner/tool/tool.go). [first.go](../internal/runner/copies/first.go) reads it from the commit where the ticket's first run began, so an agent can't write rules for the next one. The runner hides secrets, saves the text on the server, and only then gives the same text to the agent. If saving fails, the agent starts without it, and the log says so.

[How a run's log is kept](#how-a-runs-log-is-kept) covers delivery, retries and retention.

**The summary** is what people read first. `judge` in [working.go](../internal/runner/tool/working.go) takes the agent's last message, and `Did` counts the commands that really ran, how each ended the last time, and whether files changed after the last one. So the page can show the agent's words and what its computer saw apart from each other. The summary travels with the run's end, is saved in `runs.summary`, and stays when the log is deleted. The server cuts a text that is too long and never refuses it, because a refused end would leave the run open.

**The result** says on which branch the work is, and names what a person should know before using it, such as changed Git hooks. If nobody can prove that all programs of the run have ended, or if the folder's approval was taken back, nothing is saved or removed. The page says that the work is still on the computer, and the runner tries again at each start.

**The changed lines** go to the server, so that people can review while the computer is off. [changes.go](../internal/runner/changes.go) does it after the end was told, or after a later start if the work couldn't be saved before:

- **Only after a yes on the computer.** "Show changes" is one of the rules, and it's off at first. Each project has its own yes, also if two share a folder. Without it, the runner doesn't look at the lines, and sends names and numbers. The server can't switch it on.
- **Git compares without the copy's `.gitattributes`,** because an agent could call a file binary there and hide it from the readers.
- **Keys are hidden before anything leaves the computer,** see [code.go](../internal/runner/tool/code.go). Each line with a hidden place is marked by its number, because an agent can write "[hidden]" too. Of files such as `.env`, only the name goes out. In files with settings, such as YAML, more is hidden than in code, because values have no quotes there. This can't find every key.
- **What nobody could see is written out,** such as `[U+202E]`. The server does it again, because it doesn't control the computer.
- **At most 500 files, 200 KB for a file and 5 MB for a run,** in pieces of about 512 KB. The piece with the first file begins again, so a lost connection does no harm. The runner's folder `sent` has a file for each run, which is empty once the server has everything. So the changes still arrive if the next run goes on in the same copy. Of a run with several stretches, only the newest one is sent. It has everything since the run began. If a copy is saved at a later start, [changes.go](../internal/runs/changes.go) updates the run and tells open pages when the last piece arrives.
- **They stay for 90 days** in `run_changes`, for everyone who can see the ticket. The computer's owner and owners of the workspace can delete them before. `runs.changes` remembers that, so they never come back.

**Accepting** says that a person has read a result and that it's good. [accept.go](../internal/tickets/accept.go) moves the ticket to Done, and the run remembers who accepted which commit, and when. It merges nothing. The server checks that the person may stop the run and that the commit they saw matches the saved result. The ticket must still be in review. A newer run blocks acceptance if it's still open or finished successfully ([further.go](../internal/runs/further.go)). The project's lock lets only one person decide at a time. If files changed and someone else accepted the result, the computer's owner gets an inbox item.

**An agent can ask, but it never waits.** Claude Code would cost time while it waits, and a crash would lose its work. So the agent ends with one last line, and an answer starts it again. Each start is a *stretch* of the same run: they share the number, the branch, the copy, the log and the limits. [pause.go](../internal/runs/pause.go) has the server's part, and `run_stretches` one line for each start.

- **How it asks:** the last line begins with a random word that the runner made up for this start, and then has the question as JSON, see [question.go](../internal/runner/tool/question.go). No text on the ticket can know the word. A question in ordinary words simply ends the run, and people read it in the summary.
- **What comes first:** the runner saves the work, writes the pause into its own file, and only then tells the server. So after a crash, the run is either interrupted or paused, and never both.
- **What it used:** each stretch has its cost and its tokens: all that went in, the part of it from the AI service's cache, and what came out. Tokens come from Claude Code or Codex, or from our relay, and are empty if one of them may have missed a request. [use.go](../internal/runs/use.go) adds them up for a month. The server refuses fields that it doesn't know, so it says `tokens` when it hands out a run, and only then does the runner send them.
- **While it's paused,** nothing of it works, the computer may be off, and the agent can take other tickets. An answered run goes before tickets that wait.
- **An answer is only text.** Whoever may stop the run may answer it, and the first answer wins. A reply in the thread counts only when such a person chooses it. If the original changes later, our copy goes away like every other part of the text.
- **What ends it:** the same things as a waiting or working run, a move of the agent to another computer, and 24 hours without an answer. After an answer, it waits for its computer as long as it takes.
- **If the copy has work of a person that is in no commit,** the run stays paused and says so. The computer tries again every 5 minutes. No answer gets lost.
- **On the computer,** each stretch has a name of its own, such as the run's ID with "-2" behind it: for its folder, its programs, its copy and the day's costs. So the proof that an earlier one has ended never counts for a later one, and nothing starts twice.
- **The limits** count for all stretches together. A run asks at most 10 times, and with nothing left of its US$, a question is the end.

**An agent can ask for a command that the rules don't permit,** in the same way as it asks a question. Only the owner of the computer decides. [approve.go](../internal/runs/approve.go) has the server's part, and [requests.go](../internal/runner/requests.go) the computer's, which has the last word.

- **The computer trusts only its own note.** Before anyone is asked, it writes the command into its folder `requests`, where no agent can read or write. The server's yes must be about exactly that text, and less than 24 hours old by the computer's clock. So a server that was taken over can say yes to what the agent asked, and to nothing else.
- **A yes counts for one start.** That is written down right before the start, so after a crash it doesn't count again. The agent then has to ask once more.
- **"Once" is a stretch of its own.** The settings permit only this command and reading. The command itself may write into the copy, as every command can. If the agent starts it a second time, or anything else, the run ends at once. This is needed because Claude Code's own rule for a command also lets `x && x` and `NODE_ENV=production x` through. Changing the folder first is refused, because the same command could start another script there. Afterwards the computer sends the pause with `goesOn`, and the run goes on without a person.
- **"For this run"** adds the command to the permitted ones until the run ends.
- **No answer is a no.** Nothing runs at the end of the 30 minutes: an open request whose time is over simply counts as refused, wherever it's read.
- **It's off at first.** "Approve on the page" is one of the rules. Without it, the agent doesn't hear that it can ask, and no yes counts, also not an earlier one.
- **If nobody can be asked,** because the command is too long or has signs such as `;` or `*`, the agent goes on and hears why. After the fourth such request in a row, the run ends.

**Comments and sending back:** everyone who can see a ticket can comment on a line or on the whole result of a run that has ended, see [comments.go](../internal/runs/comments.go). The server takes the quoted line from the changes that it has, and not from the page. Someone who may use the agent sends the comments back, and then a new run goes on with the same work, see [further.go](../internal/runs/further.go).

- **It is a start like every other one.** The person sees exactly what the agent gets, and which comments. If anyone changes a comment before the yes, nothing starts.
- **The first decision wins.** Whoever accepts or sends back second learns who was faster. The project's lock makes that sure.
- **A comment that was sent never changes.** Its writer can still delete it, and then an agent that hasn't started doesn't get it. If all comments are gone, the run waits.
- **If the new run ends before its agent worked,** its comments count as not sent, and the next one goes on from the same work. If no computer had taken it, people can still accept the earlier run.
- **Only the same agent on the same computer can go on,** because the copy is there. Its changes are compared with the commit where the first run began, because people decide about all of the work.
- **The quoted lines go away with the changes:** after 90 days, or when a person deletes them.

**A person can send a message of the ticket's thread to an agent while its run is working or paused.** It's only text, and changes no limit and no permission. At most 20 go to one run. [send.go](../internal/runs/send.go) has the server's part.

- **Who may:** whoever may stop the run. The page sends the text that the person saw. If the message has changed or is gone, nothing is sent.
- **On its way:** the computer learns of it as it learns of a stop, and the runner writes it into the open Claude Code, which reads it after its current commands. If the agent has asked something, the message goes along when the run goes on.
- **"Has it" is never a guess.** Claude Code repeats each message when it reads it, and only then does the runner tell the server. Until then, the server hands the message out again and again, and the runner passes it on once for each start. What wasn't repeated when the run ended came too late, and the page says so.
- **Near the end:** a message that was already in Claude Code when the agent finished starts one more turn. The run then ends with the result of that turn. After the first result, no new message goes in.
- **If the original changes** before the agent has it, it isn't passed on, and our copy goes away.

What is missing: only a pretend Claude Code works, so whether the real one repeats messages in this way is known only from its documentation.

**An agent can use the workspace while it works,** if its owner has switched that on and the person who starts it says yes. It can search messages and tickets, read a thread or a ticket, comment on its own ticket, create tickets in its project and suggest changes to other tickets. [workspace.go](../internal/runs/workspace.go) and [workspace_write.go](../internal/runs/workspace_write.go) have the server's part.

- **It reads only what everyone who sees its ticket can see too.** We assume that a text can make it do anything, so it must never know something that it could tell the wrong people. If the ticket is public, that is everything public. If the ticket is in a private channel, that channel comes with it. If the ticket and its thread are in different channels and one is private, it reads nothing. Other private channels and direct messages are always closed.
- **Everything is checked again for each request:** the run works and nobody asked it to stop, the switch is on, the starter may use the agent, and the starter and the agent's owner see the ticket.
- **What is hidden looks like what doesn't exist.** Both are "not available".
- **It writes only where everyone who can read it also sees its ticket.** That is the same rule. It can't name a place: a comment goes to its own ticket, and a new ticket to the same project. Only a suggestion names a ticket, see below. The right is checked after everything that it depends on is locked, in the step that writes.
- **What it writes starts nothing.** Names in it call nobody, nothing in it can be clicked, and a new ticket waits in Backlog without an agent. In the database, the person who started the run is the author or creator, and a second column has the agent. The person who started the run, the agent's owner and the owners of the workspace can delete a comment. Nobody can edit it.
- **A suggestion changes nothing until a person accepts it** on the ticket. [suggestions.go](../internal/tickets/suggestions.go) keeps it in `ticket_suggestions` with the old values, and accepting is an ordinary change by that person. So it has their rights, and never a yes to start an agent. One condition, `fits`, says which tickets a run reaches. It's asked when the agent suggests something, when someone looks and when someone decides. If a field has changed since, nobody can accept, so no change is overwritten. The history has the person, and `suggested_by` has the agent.
- **At most 100 requests to read, 5 comments, 10 new tickets and 10 suggestions for one run.** Each is counted before it's answered, also if it gets nothing. If an answer gets lost, the same number does nothing twice.
- **People who see the ticket can list the requests:** the words and how much was found, never a copy of what the agent read. The list goes away 90 days after the run ended.
- **The agent has no key.** The coding tool starts our own program as an MCP server, the usual way to give a tool more tools. That program only passes texts on to the runner, through a socket ([workspace](../internal/runner/workspace/workspace.go)). The runner knows the run, counts the requests and asks with the computer's key ([lookup.go](../internal/runner/lookup.go)). So the agent can't name a run, a person or a workspace.
- **The sandbox stays closed.** The coding tool starts that program outside of it, but the agent's commands reach no socket. Each run has its own socket in a new folder that only this person can open. It's in the folder for temporary files, because the path of a socket can't be long.
- **Only our server and exactly these seven tools.** If Claude Code names any other, the run ends. If ours are missing, the agent works without them, and the log says so. What it read never goes into the log.
- **The runner hides keys that it knows** in everything the agent writes or searches, before the server gets it, because the server doesn't know them.

The switch is on the agent's page, every question before a start says what the agent can read, and the run on the ticket's page lists the requests.

Only a real run can show if Claude Code starts our program before its first message, names our tools as we expect, and allows them without a question.

## What every coding tool has in common

[coding.go](../internal/runner/coding.go) selects an adapter with `codingFor`. Each implements [tool](../internal/runner/tool/tool.go). A `Job` goes in, events come out, and an `End` says how it went. [Claude Code](../internal/runner/claude/claude.go) is the default.

- **In `tool`:** the check that this program may only start a pretend tool, the limits for time, programs and text, stopping, messages to a working agent, hiding secrets, the agent's question, and the decision how a run ended.
- **In a tool's package:** its arguments and settings, which folders and commands they open, how its messages become events, and the check of what it loaded. If something is different from the job, it calls `Wrong`, and the program ends at once.
- **`tool.Start` refuses** what a tool can't do, see `Can`. So nobody finds out in the middle of a run.
- **A new tool** brings a pretend program and must pass all tests in [tooltest](../internal/runner/tool/tooltest/tooltest.go).

## Which model an agent uses

[models.go](../internal/models/models.go) checks the model and thinking level. Claude Code and Codex support levels. OpenCode uses the service and model selected on the computer. Codex and Kimi use fixed lists of models. Empty fields leave the choice to the adapter.

- **What can be chosen for Claude Code:** `fable`, `opus`, `sonnet` and `haiku`, which Claude Code documents, or a full name that begins with `claude-`. Names such as `best` are refused, because they could be any model. The name becomes an argument of a program, so nothing else gets through.
- **For one run,** the question before the start shows both, and the person can change them. A full name is only there if it's the agent's, because its owner typed it. The run keeps what was said yes to, also after a pause.
- **Never silently another model:** the runner compares what Claude Code says at the start and with each message. If it's another model than the chosen one, the run ends and says so. Claude Code's two settings for switching by itself are off as well.
- **What only a real run can show:** how the real Claude Code names its model, and what it does with a level that a model doesn't have.

## Which coding tools a computer has connected

Each coding tool means another company that reads the project, another key and other prices. So the owner of a computer connects each one there, with a question of its own: `workngn-runner coding-tools connect`. The code is in [coding_tools.go](../internal/runner/coding_tools.go).

- **Only on the computer:** the choice is in `coding-tools.json` in the runner's folder, for all projects.
- **Without a choice, nothing is connected.** Not even Claude Code: a saved key and an approved folder aren't a yes. If the file can't be read, no agent starts.
- **The runner looks before each start:** when it gets a run, also one that goes on after an answer, and again right before the tool starts, because preparing a copy can take minutes. An answer in a channel needs Claude Code to be connected. A run that isn't allowed ends with the reason.
- **In the desktop app,** the same choice is under "This Computer…", "Check programs" and "Coding tools". The app shows the runner's list and questions, and has no rules of its own.
- **Three separate checks.** [real.go](../internal/runner/tool/real.go) has independent build switches for Codex, OpenCode and Kimi. Each also needs a connection on the computer and approval in the project rules. No release enables them.
- **Disconnecting** stops new starts. A run that already works goes on, and a key stays saved.
- **The server hears it with the check of the computer,** and again when the choice changes while it's online. An agent can't get a tool that isn't connected, and keeps the one that it has. Only Claude Code can be chosen before, so that people can prepare an agent first. The agent's page then says that it isn't connected. This is only for the page: the runner still decides. An older runner says nothing, which is stored as unknown, and nothing changes there. An older server refuses the new word, so the runner sends the answer again without it.
- **A connected tool stays connected** if its program is gone or too old. The list says what is wrong, and nothing switches to another tool.

## Codex as the second coding tool

Released runners keep Codex off. The [adapter](../internal/runner/codex/codex.go) targets Codex 0.180.0. A local check with the real program confirmed the isolated home, settings and signed-out state. Checks that start a ticket and resume after feedback use a simulated program.

### Trying ChatGPT sign-in in a development build

The runner must have both the real tool and Codex enabled. Connect the computer, connect Codex in the terminal and allow Codex in the project's rules. The computer must be able to run an agent away from the local server's data.

1. Check the ticket, its project, the agent and who can start it. Anyone allowed to start a run on this ticket could use the reservation. Plan limits and additional charges may apply.
2. On that computer, replace APP-1 with the ticket number. Choose one of the following commands and confirm in the terminal. Codex opens the browser when a sign-in is needed. Both options leave your personal Codex folder alone.
   - Run `workngn-runner codex-sign-in APP-1` for a separate sign-in that lasts for this ticket and its feedback.
   - Run `workngn-runner codex-approve APP-1` to remember a sign-in for this Workngn connection. Repeat the command with each new ticket number. While the sign-in stays valid, only local approval is needed. Only one run can use this sign-in at a time.
3. Start the ticket within 30 minutes. You can cancel either unused approval with `workngn-runner codex-sign-in APP-1 --cancel`. Canceling leaves the remembered sign-in available for other approvals.
4. Check the result and request changes in the same session. Each ticket keeps its own history.

To revoke the remembered sign-in, run `workngn-runner codex-forget`. Disconnecting Codex also revokes it. This prevents future starts and feedback with that sign-in. A running agent continues until it stops. A crash can leave the private folder locked. The forget command lists folders that may still contain credentials or work. Wait for active work to finish. If a listed folder remains after restarting the computer, recover any unsaved work before removing that folder.

If Codex loses its sign-in, review the changes already made. Prepare another sign-in and choose Retry to start from the beginning. A new reservation never replaces the account in an earlier session. The runner compares a local fingerprint of the account email. This does not distinguish two ChatGPT workspaces with the same email.

### What the runner checks

- **One switch:** a runner can work with Codex only if it was built with `-X workbench/internal/runner/tool.codex=on`. No release is. Such a runner says that Codex is `ready`, and only then does the page offer it and the server accept it. A test runner can only start the simulated program it was built for. A real runner additionally needs the build setting `tool.may=start-real`.
- **The computer's owner allows it for each project,** in the terminal: `workngn-runner rules APP --change`. It's off until then, and the question names what can't be closed. The runner looks before each start, and it doesn't ask the server. The desktop app asks the same in its own window, if its runner says that it can start Codex.
- **The yes is for one tool.** It means another company, so the question before the start names Codex, and the run keeps its tool (`runs.tool`), also if the agent gets another one meanwhile. The runner says which tools it can start, and the server hands out no other run. So an older runner never starts Claude Code for an agent with Codex.
- **What it can't do yet:** use skills, use the workspace's own tools, ask for one command, and answer questions in channels. The run's log says if the agent's skills are missing.
- **Going on:** Codex goes on with its own memory. If the agent had another tool before, it starts anew with the summary.

- **How we talk to it:** `codex app-server`, one line of JSON for each message. First it says who it is, then what it loaded, then it confirms the account, then it opens a session, and the task comes last. If any answer isn't what we expect, it ends before the task, and nothing was paid.
- **Its own folder:** each session has its settings and its memory in a folder of ours, never in `~/.codex`. The agent can't open it. It goes away when no copy of its runs is left, so usually 7 days after the ticket is finished. A setting from anywhere else (the project, the system, a company) ends the run. So does anything in `/etc/codex`, because Codex loads rules from there without saying so.
- **What the agent can open:** the copy, its temporary folder, and the folders in the rules. `.git` and the places for keys stay closed. Codex enforces this with the system's sandbox.
- **Websites:** only those in the rules, and no others.
- **Commands are only advice.** In Codex, a rule that allows a command also takes it out of the sandbox. So we never write one, and we never answer yes when it asks for more.
- **ChatGPT sign-in.** Codex manages its own credentials in a private home. A remembered home holds only the credential file between runs. The runner moves one ticket’s history into it under an exclusive lock, returns that history after the process stops and checks the account before sending instructions or ticket text. It compares a local fingerprint of the email reported by Codex. Changes to that email stop the session. No sign-in or API key is sent by the workspace. The API key path in the simulated program uses a made-up value.
- **Plan usage.** Dollar figures are estimates based on API rates. They cannot tell you your remaining plan allowance or your actual charges.
- **The cost is our estimate:** Codex counts tokens, and [prices](../internal/prices/prices.go) has the price. Repeated text counts in full, so it is rather too high. A model without a known price doesn't start. Our prices hold only for requests of up to 100,000 tokens, so Codex shortens its memory at 80,000. The cost counts as unknown, and so as the whole limit, if a request is longer all the same, if one broke or the turn failed, and if Codex shortened its memory. Its count may miss a request then.
- **One request can pass the limit:** Codex counts a request only when it's over, and only then can we stop the run. With the most expensive models, one long answer can cost many dollars.
- **Never a dearer speed:** if Codex says that it uses another service tier than the usual one, the run ends before the task.
- **Models:** only the four in [models.go](../internal/models/models.go), because each needs a price.
- **Never silently another model:** if OpenAI answers with another one than the agent's, the run ends. If the agent has no model of its own, the log says so.

Before enabling this in a release, verify with the real Codex that

1. The sandbox really holds, on a Mac and on Linux.
2. It takes our settings, and says so in the shape that we expect.
3. Commands cannot read the sign-in, and removing a session also removes its credentials.
4. The offered models and thinking levels work on the chosen plan.
5. Token counts and service tier match Codex, and a plan limit stops the run.
6. It repeats the ID of a message, says its version as we read it, goes on with an earlier session, and ends when we ask it to.

## OpenCode as the third coding tool

This is off. A runner starts it only if it was built with `tool.openCode=on` ([real.go](../internal/runner/tool/real.go)), which no release is. Without that, a computer never says that OpenCode is ready there, so the form doesn't offer it and the server refuses it. Such a runner also needs the owner's yes for each project and an AI service. The adapter is the package [opencode](../internal/runner/opencode/opencode.go). It works with OpenCode 2.6.7 and Sandbox Runtime 0.0.84. No other version is accepted, not even a newer one.

- **How we talk to it:** `opencode acp`, one line of JSON for each message. First it says its version, then which models and rules it has, then we choose the model, and the task comes last. If any answer isn't what we expect, it ends before the task, and nothing was paid.
- **The sandbox isn't its own.** OpenCode's commands could do everything that the person can. So Sandbox Runtime starts it, with [our settings](../internal/runner/srt/srt.go). Without it, nothing starts. The agent can write only in the copy, its temporary folder and the memory of its session. In the home folder it can read only these, OpenCode itself and the folders in the rules.
- **Commands:** OpenCode refuses what isn't in the rules, so the list is more than advice. "Allow once" opens one command, and no file can be changed. OpenCode lets `cd` or a variable stand in front of it, and then the run ends as soon as that command is done. Our rules never ask, so if OpenCode asks for a permission, the run ends.
- **The key never reaches it.** A [relay](../internal/runner/relay/relay.go) in the runner stands between OpenCode and the AI service, only during the run. OpenCode gets its address and a random word. The relay adds the key, and passes on only the chosen model and fields that we know. It writes messages and tools [anew](../internal/runner/relay/content.go): texts, embedded pictures, and tools that OpenCode runs itself. A picture's address on the web or a tool of the AI service, such as a search, is refused, because it would be a way out past the closed websites.
- **The cost is our estimate:** the relay counts the tokens of each request, one request at a time, and lets no other through at the limit. One request can pass the limit, so its answer ends at 20,000 tokens and its text at 800 KB. A picture never goes to a company, because not all of them say what one costs at most. A model on this computer gets pictures. If a request breaks, has no count or is longer than 100,000 tokens, the cost is unknown, and the whole limit counts.
- **Which models:** those of OpenAI and Google with a price in our list, and any on this computer, which cost nothing and never get a key. `workngn-runner opencode <address> <model>` asks, and saves both in the runner's own folder ([opencode_ai.go](../internal/runner/opencode_ai.go)). It takes a company only by its exact address, with a model in our list, and after its key was entered. The question names the company and the price. The rules of a folder and the limits name the company too, as long as it's chosen. The desktop app has a window for it ([service.rs](../desktop/src/service.rs)) and leaves checking and saving to the runner, so both refuse the same. Before the yes, the runner looks whether a program on this computer listens at the address, and sends it nothing. It never tries a company. While the computer is online, the runner notices a new choice within seconds and tells the server whether OpenCode is ready. The server never gets the address. Only a runner that may start OpenCode has this command and names it in its help.
- **What it remembers** has a folder for each session in the runner's own folder. When the last copy of its runs is gone, that goes too (`tidyMemory` in [secrets.go](../internal/runner/secrets.go)), as with Codex.
- **What doesn't count:** the person's settings, because its home folder is ours, and the project's, because they are switched off. The real one keeps to that. Still, a project with `opencode.json` or `.opencode` doesn't start, and neither does a computer with a company's settings for OpenCode.
- **Not yet:** messages while it works, skills, our workspace tools and the thinking level.

**It holds less tightly than Claude Code.** OpenCode and its commands share one sandbox, so a command can change what OpenCode remembers of this session, and can ask the AI service itself, which counts. And on a Mac, commands reach every program that listens on this computer, such as a local database: `opencode acp` starts a second part of itself, always on a port that the system chooses, and for that Sandbox Runtime can only open all of them. It can open single ports for connecting (`allowLocalPorts`), so the relay could be the only one if OpenCode ever listens on a port that we choose. The [rules](../internal/runner/rules.go) of a folder have a yes of their own for OpenCode, which is off, and whose question names both points. The desktop app and the terminal ask it once a runner can start OpenCode.

**On a Mac, a command can read the environment of the person's other programs,** and keys often stand there. That isn't only so with OpenCode: we found no sandbox rule of macOS that closes it. We tried on macOS 27.2 with `sandbox-exec`, the system's own sandbox that Claude Code and Sandbox Runtime both use. A profile that forbids everything but a few harmless settings still let a script ask for it (`sysctl`, KERN_PROCARGS2), and so did profiles that forbid it by name. macOS hides only the environment of its own programs. So the question about commands says it for every coding tool. The real Claude Code wasn't started for this; the first real runs try it with [attack.sh](../internal/runner/claude/firstruns/attack.sh). On Linux, Sandbox Runtime hides other programs.

**Tried with the real programs** on 2026-12-25, OpenCode 2.6.7 and Sandbox Runtime 0.0.84, in a Linux container without any network and on a Mac, with a pretend AI service. A normal run, going on with a session, "allow once" and Stop work. No command got out, except on the Mac to programs that listen there and to the environment of others, as said above. A project's plugin and settings stayed out, also when they came after our own look. A command that leaves a program running in the background is ended on Linux. On a Mac, the run ends as "left behind", as with the other tools.

**In the tests,** a ticket goes from start to accepted result in a browser, with a runner that has it switched on ([otherTools.spec.ts](../web/e2e/otherTools.spec.ts)). OpenCode, Sandbox Runtime and the model are pretend ones ([opencodetest](../internal/runner/opencode/opencodetest/opencodetest.go)), so this says nothing about how well the real sandbox holds.

With a pretend company, its key and its price, a test in Go does the same without a browser, and a third run ends at its cost limit (`TestATicketWithOpenCodeAndACompany`).

[tryreal](../internal/runner/opencode/tryreal/main.go) tries the real programs again. A person starts it before we take a new version of one of the two, and looks at the local ports again too. **Still open:** a real AI service with a key and a price, a long session whose memory gets shortened, Macs with an Intel chip, and OpenCode as npm installs it, because we only tried the single file of its release on GitHub.

## Claude Code beside a Workngn

On a computer with a Workngn of its own, Claude Code works in the same kind of area as OpenCode. The code is in [beside.go](../internal/runner/claude/beside.go). Everywhere else, nothing about it is different. Only the pretend Claude Code was tried there so far, so a release starts nothing there.

- **Why another area:** Claude Code's own sandbox holds only its commands, not its other tools. And macOS refuses a sandbox inside of another one. So its own is off there, and only there, and Sandbox Runtime goes around the whole program. Its rules for files and commands stay as a second layer. If Claude Code says that its own sandbox is on, the run ends, because then it didn't read our settings.
- **What is open:** the copy, the temporary folder and the memory of this session for writing. Of the computer's own ports, only the one of the relay. All other folders in `/Users` and `/Volumes` are closed, except those that the rules open.
- **The key never reaches it.** The [relay](../internal/runner/relay/claude.go) speaks Anthropic's language here. A conversation goes on exactly as it came, because Anthropic checks that. What isn't allowed is refused, and wishes that cost more are left out. The answer of one request ends at 32,000 tokens. Each picture counts before a request goes out, with the most that it can cost, and PDFs are refused, because nothing says what they cost at most. If a request gets no answer, the ticket says why and what helps. The cost is our estimate, as with OpenCode, also for requests to a Haiku, which Claude Code uses for small work.
- **What it needs:** Node, Sandbox Runtime 0.0.84 and an API key, as [Agents](guides/agents.md#what-a-run-costs) says for every computer. A model without a price in our list doesn't start. Without the programs, "Agents" and the ticket name them before anybody starts an agent. A company's settings for Claude Code would count more than ours, so with them it doesn't start.
- **What it remembers** has a folder for each session in the runner's own folder, and goes away 30 days after its last run. A session from before there was a Workngn on this computer can't go on.
- **Our tools for the workspace** run in the area too. An agent's command could reach their socket as well, so it closes before the first command. Whoever is connected stays.
- **It works there as elsewhere:** asking for one command, going on, Stop work, the limits, messages, skills, connected tools, secrets and answers in a channel.
- **What it doesn't hold:** a command can change what Claude Code remembers of this session, and can ask the AI service itself, which counts toward the limit. The environment of other programs stays readable, as said above.
- **A program for tests can't reach Anthropic.** Only one that was built for the real Claude Code knows the address.

## Kimi, being built

Nothing can start Kimi yet, and no release may before its first runs with the real program. The computer only says that it found it. Its code is the package [kimi](../internal/runner/kimi/kimi.go), which the other coding tools don't need. It follows the public description and source of version 2.11.0, and takes no other version. **The real program was never started,** so none of this is known to work with it.

- **The switch:** a runner that was built with Kimi switched on tells the server about it. All others only name it to the person at the computer, because an older server refuses a tool that it doesn't know. **So before a release switches it on, the servers have to be new enough.**
- **What people read:** "What you send may be used to improve and train the services of Moonshot AI." It stands where they enter the key, connect Kimi, allow it in a project, choose it for an agent, and start a run.
- **What it needs:** a key of the Kimi Open Platform, not one of a subscription, which has no price for a request. Then a yes for the computer (`coding-tools connect kimi`) and one for each project (`rules APP --change`). An agent without a model of its own gets `kimi-k3.1-pro`.
- **The guide of the runner** has these points, and says that no version can start Kimi. The release that switches it on changes that sentence there, and in the guide of the Mac app.
- **How we talk to it:** `kimi acp`, one line of JSON for each message, in the same order as with OpenCode. Its program ends after each task, because it could otherwise go on by itself after its answer.
- **The sandbox isn't its own.** Sandbox Runtime starts it with [the same settings](../internal/runner/srt/srt.go) as OpenCode, but on a Mac only the relay's port is open, and not every port of the computer. Kimi keeps its settings and what was said in one folder, so that folder is open, and the settings in it can't be changed. Before each run they're written anew, and only what was said stays.
- **Beside a Workngn on the same Mac,** it starts through [area.mjs](../internal/runner/srt/area.mjs), as OpenCode does. The whole program is in the area, so its own tools for files are held like its commands. The list of attacks was tried with the real Sandbox Runtime, but without the real Kimi. As with OpenCode, files outside of the home folder can be read there, also on other disks, unless the system closes them.
- **It asks before each use of a tool,** also before it reads a file, because of the only rule in its settings. The runner answers by the project's rules ([allow.go](../internal/runner/kimi/allow.go)). A line for the shell is taken apart, and each command in it must be permitted. What we don't understand for sure is refused, such as variables, redirections and commands in the background. If a tool finishes without our yes, the run ends.
- **It has six tools:** to read, find, search, write and change files, and to run commands. Without the others, it searches no websites, starts no other agents, and plans nothing for later.
- **What doesn't count:** the person's settings, sign-in and skills, because both of its home folders are ours. A project with `.kimi-code` or `.agents` doesn't start, and neither does a computer with a company's settings for Kimi.
- **Only the Kimi of its own installer.** The one of npm is a script with many files around it, and the sandbox opens only the program itself.
- **Not yet:** messages while it works, skills, our workspace tools and the thinking level.
- **The relay is the one of OpenCode.** It sends requests only to the Kimi Open Platform for the whole world, and only for a model in our list of prices.
- **The cost:** Moonshot AI keeps repeated text for five minutes at the normal price of reading. An hour costs twice as much, so the relay leaves out that wish of a request. Text that it reads again costs a tenth, and we count it in full. So our number can be too high, as with the other companies.

## How the programs of a run end

An agent starts other programs, and those must not go on when the run is over. [process.go](../internal/runner/process/process.go) takes care of that. The runner calls it through `Launch` in [working.go](../internal/runner/tool/working.go).

- **A helper stands in between.** The runner starts itself a second time, and only this helper starts the coding tool. If the runner dies, the helper ends the run. If the helper dies or doesn't answer, the runner does it. If both are gone, `CleanUp` does it at the next start, from a list on disk.
- **We end a program only with proof that it belongs to the run:** its parent, also one that has ended since, the run's label in its environment, or its group or session. A group or session only counts while someone we know lives in it or was there at the last check less than five seconds ago, because the system gives its number out again later. So an old list on disk proves nothing about it.
- **A second lock sits right before every signal** (`mayEnd`). We never end ourselves, whoever started us, anyone older than the run, or someone who is only in our own group or session.
- **Without proof, we only name it.** A newer program that has the run's folders open could be the person's editor. [family.go](../internal/runner/process/family.go) waits up to 2 seconds for it to leave. If it stays, it's in `Left`, and nobody may save the copy until `Left` is empty.
- **Workngn ends every program that it can find, not every program.** On macOS, one that quickly starts twice and has nothing open in the run's folders isn't found. The system's sandbox still holds it, because every program inherits it. `TestSandboxHoldsWhoGetsAway` shows this with rules of our own. Claude Code's own rules are only tried in the first real runs.
- **Claude Code says another permission mode than we ask for.** We ask for `dontAsk`, and also that no command gets a key (`CLAUDE_CODE_SUBPROCESS_ENV_SCRUB`). Because of the second, it goes on in `default`. There it would ask a person before everything that isn't allowed. Nobody can answer in a run, so our setting `denyInsteadOfPrompting` and the argument `--permission-prompts none` refuse it at once. So `default` passes our check, and every other mode ends the run.
- **Claude Code's commands get a short temporary folder of their own in `/tmp`.** It is new for each run, only this person can open it, and it goes away with the run. If the path of the usual one is long, Claude Code takes `/tmp/claude-<user ID>`, where all its sessions keep files. That one stays closed.
- **The list of programs must describe ourselves correctly.** Otherwise a new macOS could have changed it, and we end nothing.
- **Every program names its area.** Workngn shall also run on somebody's own computer, right beside the agents, and the area keeps programs away from it. A program without an area doesn't start at all. On macOS, `Find` in [area.go](../internal/runner/area/area.go) checks the four locations in [keyplaces.go](../internal/runner/keyplaces/keyplaces.go) for [local servers](#workngn-on-one-computer). If any exists, the area covers existing folders, all four default ports and any other recorded ports. This also applies while the local server is stopped.
  - OpenCode works in our area: Sandbox Runtime with one more rule, which [area.mjs](../internal/runner/srt/area.mjs) adds. Checks of versions run in a light area, which closes only what belongs to Workngn.
  - The prepare command and programs on this computer that agents use as tools run in the light area too. Everything else stays open to them. A program that starts a sandbox of its own fails inside, for example `swift build` without `--disable-sandbox`. The runner then says so. Docker, OrbStack, Colima, Podman, Rancher Desktop and Apple's own program for containers stay closed too, because a container could open any folder. The files that a shell or a sign-in starts by itself can be read but not changed (`runLater`), because they would run outside of the area later. The same is true for our desktop apps and the runner itself (`ourPrograms`). Nobody there lays a disk or a disk image over such a folder. If one is a link, the file behind it is closed too. The rules also close the folders above by name, so the runner makes the missing ones first, such as `.config`: otherwise no program could. Git hooks and programs in the home folder stay open, and the text before the yes says so.
  - Claude Code works in our area too, see [Claude Code beside a Workngn](#claude-code-beside-a-workngn).
  - [Kimi](#kimi-being-built) uses the same area as OpenCode.
  - Codex cannot start beside a local server.
  - Before each start, a small probe tries to look into the folders and to reach the pages, in the same area. If anything works, or fails for another reason, nothing starts.
  - [areatest.go](../internal/runner/area/areatest/areatest.go) has one list of attacks for all areas. Each has to work without the area and fail in it.
- **Change this code only with care.** A mistake can end everything on your computer. First build the tests with a `kill` that only writes down whom it would end (`onlyWrite` in [proof_test.go](../internal/runner/process/proof_test.go)), and read that list. Start your tests' victims in a session of their own, and never invent a small `Birth`.

The runner cannot inspect every program owned by another person or the system. Tests do not cover every timing, missing process record or folder spelling.

## How direct messages work

A conversation of 2 to 8 people is a private channel without a name. So the same rule hides it, also from workspace owners, and messages, threads, reactions, mentions, unread marks and live updates work in it without code of their own. The code is in [direct.go](../internal/channels/direct.go).

- **Always the same one:** `direct_key` holds the IDs of its people in order, and the database allows each key once in a workspace. So two people who start one at the same moment get the same.
- **Its people never change.** To add someone, start another conversation. There is none with only yourself.
- **Opening one tells nobody.** It appears in the others' lists with its first message.
- **Inbox:** each message is an item, `direct`, or `mention` if it names the person. Replies that are only in a thread are `reply` items for its followers. Reading the conversation clears its `direct` items.
- **When someone is removed from the workspace,** the conversation is closed: the others can read it, but nobody can write, edit, delete or react. So nothing is said behind that person's back. When nobody is missing any more, it opens again for everyone. The others can start another conversation without them.
- **Not a channel:** `Find` and `LockPlace` refuse a conversation, so new code for channels is safe without thinking of it. Only use `FindAny` for something that direct messages should have too. So they can't be renamed, archived or made private, can't be a project's home and never reach an AI service.
- **On the page:** a conversation has the same kind of address as a channel, `/c/` and its ID. [DirectPages.tsx](../web/src/DirectPages.tsx) shows it, [NewConversation.tsx](../web/src/NewConversation.tsx) starts one, and [DirectLinks.tsx](../web/src/DirectLinks.tsx) draws the list in the sidebar. A conversation without a message isn't in the server's list, so a new one comes along with the address (`freshFrom` in [direct.ts](../web/src/direct.ts)) until its first message.

`TestEveryRequestInAConversation` tries every request as someone outside and as someone inside. A new request with a channel in its address needs a line in its list.

| Place that lists or counts channels | Direct messages |
|---|---|
| `List`, the list of channels | No. They have a list of their own, `ListDirect` |
| `visible_channels`, `Visible` and the live connection | Yes, for the people in them |
| Unread marks and the inbox | Yes |
| `People`, who is in a channel | Yes |
| The names that must be different | No, they have no name |
| Leaving everything when removed from the workspace | No. They are closed instead |

## How search works

Search finds messages by words, person, channel and date, newest first. The code is in [search.go](../internal/messages/search.go).

- **Who may find what:** `visible_channels` is part of the query that finds the messages, so nothing hidden leaves the database. A hidden channel gives the same answer as one that doesn't exist.
- **Words:** Postgres keeps the words of each message in the column `words` and fills it from the text itself. So an edit counts at once, and a deleted message leaves no words behind. The function `search_words` splits both the texts and what people search for. Every word must be there, whole or as the beginning of a longer one. Neither case nor accents matter: the function takes them off, and the page marks the words in the same way. The names of files have no such column, but an index of their words (`files_words`), which a second search in the same query uses.
- **What an agent answered** is a notice whose author is the person who asked. The search finds it for people, but not with "Written by", and the page shows the agent's name. The search that agents use leaves it out.
- **Names in mentions:** the text of a message only has the ID of whoever it mentions, because names change. So `message_words` also keeps each ID as a word that nobody can type. Each word of a search then also stands for the people and agents of the workspace whose name has it now. A former member with a membership record still counts. An ID with no matching record stays as it was typed and contributes no name to the search. Agents search without this.
- **Not found:** all other notices, and the middle of a word. In languages without spaces between words, such as Japanese, only the beginning of a run of text is found.
- **Speed:** `Search.Prepare` asks Postgres to plan each search anew, because the best way depends on how rare the words are.
- **On the page:** the tab stores the search under an ID, and the entry of [SearchPage.tsx](../web/src/SearchPage.tsx) in the browser's history only has that ID. So going back or reloading brings it back, until the person signs out. The page's address doesn't have it, and the request is a POST, because addresses often end up in a log. A result opens in the panel of its thread. The message to show comes along with the address (`goTo` in [useAddress.ts](../web/src/useAddress.ts)). What the page shows of a long message is in [search.ts](../web/src/search.ts).
- **Links to messages and tickets** in a text are asked for together, up to 100 IDs in one `/linked` ([linked.go](../internal/httpapi/linked.go)). It leaves out what the person can't see or what doesn't exist, without saying which. The page reads an address with `readPlace` in [links.ts](../web/src/links.ts), which accepts only this server and this workspace.
- **Tickets** have a request of their own, `/search/tickets`, in [search.go](../internal/tickets/search.go). It looks at the title and the description in the same way, and uses the tickets' own rule: the person must see both the project's home channel and the channel of the thread. A search for only a number, such as `APP-12`, gives that ticket first. The page shows tickets above messages, 10 at a time.

## Passwords

**The database never holds a password,** only a hash of it with a random salt of its own, made with Argon2id and the settings that OWASP recommends: [password.go](../internal/accounts/password.go). That is slow on purpose, so guessing is expensive for someone who steals the database.

**Changing the password or the email address** is in [change.go](../internal/accounts/change.go). The current password is checked before the change, which is slow, so the change itself only counts if the password is still the same one. It locks in the same order as a reset and a deletion: the reset link, the person, their sign-ins. A reset link that is made at the same moment waits for a new address, and then isn't made for the old one.

**A new email address waits in `email_changes`** until its link is used, if the server can send email: [confirm.go](../internal/accounts/confirm.go). Only a hash of the code is stored. The link needs a press on the page, because some mail programs open links by themselves, and it works only for the account that asked. Otherwise a typing mistake would give the account to whoever reads that mailbox. Whoever changes a line there locks the person first.

## Whose page it is

The tabs of a browser share the same session cookies. So when Bo signs out and Cy signs in in one tab, another tab still shows Bo's page. What it sends must not count as Cy's.

- **Requests from the signed-in page say whose page it is** in the header `Workbench-Account`. Public requests need no ID. The browser sends only its cookie when it loads a file or downloads an export. A browser can't add a header to a live connection, so there the account ID is in the address (`?account=`). It isn't a secret: the cookie decides who someone is, and the ID can only make the server refuse.
- **The server refuses a request from someone else's page** with 401, before it does anything: `signedIn` in [accounts.go](../internal/httpapi/accounts.go), and signing out and the live connection the same way. A request without an ID is still accepted, for programs that aren't a page.
- **A late answer can't sign out the next person.** Every session has a cookie with a name of its own ([sessions.go](../internal/httpapi/sessions.go)), so an answer to Bo's old page can only change Bo's cookie. On the page, an answer to a form that is gone is ignored ([useSubmit.ts](../web/src/useSubmit.ts)).
- **A browser has one session.** Signing in ends the one before, on the server too, and its live connections close at once. A wrong password ends nothing.
- **A new page can't forget it.** `connect` in [client.ts](../web/src/api/client.ts) needs the account ID, or `null` for a public request. `sendFile` in the same file adds the header to uploads. A test finds code that goes around it. [journey.ts](../web/e2e/journey.ts) checks the ID on requests that need it.
- **Nothing of Bo stays stored in the browser.** What the page stores about a person goes through [remembered.ts](../web/src/remembered.ts) and has their ID and the workspace's in its key. [App.tsx](../web/src/App.tsx) deletes it in every open tab as soon as that tab knows that Bo is out, and [SignedIn.tsx](../web/src/SignedIn.tsx) when Bo loses a workspace. The history of the browser can't be cleaned, so names of people and searches don't belong into an address, a title or the state of a page. Files are sent with `no-store`, like every other answer, so only the server decides who sees one. `Clear-Site-Data` wouldn't do: it needs HTTPS, and only reaches the browser that sends the request.
- **Bo's old tab** closes Bo's page and says that Cy signed in. Cy can go on as Cy, or Bo can sign in again. What Bo hadn't sent stays in that tab's memory, and only Bo sees it again: [unsaved.ts](../web/src/unsaved.ts). Closing or reloading the tab ends it, so the browser asks first if anything there isn't sent or saved. Signing out in that tab ends it too, after a question. It finds what is typed in a form's fields only if React doesn't control them. So a form whose fields have a `value` keeps its text there itself, as [projectChanges.ts](../web/src/projectChanges.ts) and [newTickets.ts](../web/src/newTickets.ts) do.

## Workngn on one computer

`server local POSTGRES-FOLDER` runs everything for the person at this Mac: the server, the page and a Postgres of its own. The desktop app for the Mac has [our small Postgres](postgres.md) inside and starts the command with it. How the two talk stands [below](#how-the-desktop-app-talks-to-the-server-on-the-same-computer). In a terminal, the command prints the address, and on a new Workngn the link for the first account. Ctrl+C stops all of it. The folder has Postgres's programs in `bin`.

[local.go](../internal/local/local.go) looks after the folder, and [postgres.go](../internal/local/postgres.go) after the database. [local.go](../cmd/server/local.go) of the server puts both together. The version of the program says which app it belongs to:

| App | Folder in `~/Library/Application Support` | Port |
|---|---|---|
| Workngn | `Workngn Local` | 8470 |
| Workngn Beta | `Workngn Local Beta` | 8471 |
| Workngn Canary | `Workngn Local Canary` | 8472 |
| The app in the [test build](release.md#test-builds) of pull request 549 | `Workngn Local Pull/549` | 8473 |

None opens, moves or updates the data of another one. If another program has the port, the command says so and never takes another port, because agents are kept away from these only. Agents stay away from all of `Workngn Local Pull`, so it has a file `port` of its own. Two apps of pull requests share a port, so only one of them runs at a time.

| In the folder | What it is |
|---|---|
| `port` | The port of the page. Only `lock` is there before it. With the port of another app in it, nothing starts |
| `lock` | Held while it runs. It says `serves` while the page answers. A second start reads that, names the address and ends. It never asks at the port, because another program can have it while the first one still saves |
| `secrets-key` | Encrypts keys in the database. Without it, people enter them again |
| `data`, `postgres.log` | The database and its log |
| `run` | The socket file, the only way to the database. It has no port |
| `files` | Uploaded files |
| `backups` | What it saved before each update, before going back and before opening a backup. The newest three from before an update stay, the newest three from before going back, and all from before opening a backup. Of tries that failed, one of each kind stays. Those that a person saved, `saved-…`, are never deleted either |

- **One program and its Postgres:** the server runs inside the command. If either ends, the other one stops too, and the command says why.
- **A killed command leaves its Postgres running.** The next start ends that one first. It looks at how the program was started, because the number in Postgres's lock file can belong to another program after a restart of the computer. It also asks at the socket in `run`, and never removes the lock while somebody answers there: two Postgres on the same data can destroy it.
- **A new database gets a folder with a name of its own,** and becomes `data` when it's complete. So a start that was cut off never harms the next one.
- **The first start waits for agents:** it refuses while the runner of any Workngn app is open, because an agent that already works wouldn't know that it has to stay away.
- **A full disk** has its own sentence, in the command and on the page. Reading still works while Postgres runs.

**An update** is a start with a newer version that has to change the database. [update.go](../internal/local/update.go) does it in this order:

1. It looks whether there is enough space: three times the database, the uploaded files and 100 MB. If not, it says how much is missing.
2. It saves a backup and reads it once more from the disk. Without a good one, the update doesn't begin. Uploads that were already missing only get a warning.
3. It loads this backup into a second database, `workngn_new`, and changes that one. So the backup can surely be loaded, and the first database is still untouched.
4. In one step, the second database takes the place of the first. Whatever fails before that, also a power cut, the version from before still finds everything as it was.

A backup keeps `unused-` before its name until step 4 is done. The next try replaces such a backup, so failed tries never push out one that people may need for the way back. In step 4, the database also notes the name of the backup that has what was there before. If the power goes right after that, the next start sees that this backup is in use, and gives it its lasting name. A database without such a note was made by a program from before it. There, a backup with another version of the database is in use.

A Workngn in which nobody has an account yet, or a version that changes nothing in the database, makes no backup.

**The way back:** an older version refuses the changed database, and names the command `server local-back POSTGRES-FOLDER`. Run with the older version, it saves what is there now, and then brings back the newest backup from before an update that it can open, in the same way as above. What people wrote since the update is only in the backup that it just made, which only the newer version can open. Uploaded files stay in their folder all the time, and missing ones come back from the backup. `secrets-key` is in no backup, but it stays in the folder.

**Opening a backup:** `server local-open-backup POSTGRES-FOLDER BACKUP` puts a backup of the folder `backups` that this version can open in the place of everything that is there now. `server local-back` names the command with the right backup, for the newer version. It works like an update: it saves what is there now, loads the chosen backup into a second database, changes that one if it's from an older version, and exchanges the two in one step. If anything fails, the database is as it was. The two are never mixed, and the same command brings back what was there before. A `before-opening-…` backup is never deleted by itself. If the data that it replaces is from an older version, that is an update too: its backup is named `before-update-…`, and `server local-back` finds it. Workngn has to be stopped for both commands. On a new computer, the folder may hold only `backups` before the first start: Workngn starts as new and leaves them there.

**Saving a backup at any time:** `server local-save-backup POSTGRES-FOLDER`, or "Backups…" in the desktop app. [backups.go](../internal/local/backups.go) writes it like the one before an update, but Workngn goes on running: the database gives one state of everything. It needs as much space as the database and the uploaded files, and 100 MB. If it fails, no half file is left. An uploaded file whose content is gone from the disk doesn't stop it: the backup is saved without it, and counts it. The app says so after saving and in its list. `Backups` also lists those that only a newer version opens and those that are damaged. Only opening one checks all of it.

The tests in [local_test.go](../cmd/server/local_test.go) kill the real program at several moments, and those in [update_test.go](../internal/local/update_test.go) cut off an update. They need Postgres in the `PATH`, or its folder in `TEST_LOCAL_POSTGRES`.

### How the desktop app talks to the server on the same computer

The app starts `server local --app POSTGRES-FOLDER`. As with [the runner](#how-the-desktop-app-talks-to-the-runner), both write one JSON object on each line, and ignore kinds and fields that they don't know. The code is in [local_app.go](../cmd/server/local_app.go).

| From the command | Meaning |
|---|---|
| `starting` | At once. If a command from before still saves, this one waits for it by itself, for up to 2 minutes |
| `updating` | This version first saves a backup and changes the data of an earlier one. With much data, that takes minutes |
| `ready` | The page answers at `address`. `account` is `none`, `name` (one that has only a name) or `password` |
| `signIn` | `link` signs the person in, once and within a minute |
| `nameAgain`, `signInFailed` | `text` for people. The app can ask again |
| `passwordNeeded` | The account has a password by now, or none belongs to this computer. People sign in on the page |
| `account` | The account with only a name got a password. `account` is `password` |
| `forgotten` | The answer to `openAccount` or `newPassword`. `link` works once: within a minute it opens the account, or within an hour it sets a new password |
| `notForgotten` | `text` for people, and the `reason` `noAccount` if no account with a password belongs to this computer |
| `backups` | The answer to `backups`, and after each saved one. `backups` is the list, the newest first: `name`, `path`, `why` (`saved`, `update`, `back`, `opening`), `made` in milliseconds, `size` in bytes, `files` that it holds, `missing`, `opens` if its beginning fits this version, and `newer` if only a newer one can. `kept` is how many stay from before an update, and as many from before going back |
| `backupSaved`, `backupNotSaved` | `backup`, as in the list, or `reason` and `text` |
| `opening` | Only after a start with `--open-backup`. It saves what is there now, and opens the backup |
| `backupOpened`, `backupNotOpened` | `reason` and `text` if it failed. Then the start goes on with the data from before |
| `running`, a last line | Another command serves already, at `address`. The app opens it and never stops it |
| `stopping` | At once, also if the database crashes. Soon another program can answer at `address`, so the app closes the page. Saving can take over a minute, so the app must not end the command by force |
| `ended`, otherwise the last line | `reason`, and `text` for people |

- **To the command:** `{"kind":"signIn","name":"Ana"}`, without a name if there is an account, `{"kind":"openAccount"}`, `{"kind":"newPassword"}`, `{"kind":"backups"}`, `{"kind":"saveBackup"}` and `{"kind":"stop"}`. A line longer than 8 KB doesn't count.
- **To open a backup,** the app stops the command and starts it once with `local --app --open-backup BACKUP POSTGRES-FOLDER`. The name is that of the list.
- **If the app is gone**, also after a crash, the pipe closes. That counts as `stop`. No other program holds an end of the pipe, so if the command is killed, the app notices at once too.
- **Why it ended:** `stopped`, `diskFull`, `noRights`, `portsTaken`, `agentsWork` (only at a first start), `busy`, `tooNew`, `crashed` (the database ended by itself, and the next start repairs it), `broken` (something is wrong with the folder) or `error`. If the output closes without a last line, the command was killed, and the next start repairs what is left.
- **An update that fails** ends with a reason such as `diskFull`, `noRights` or `error`, and the text says that nothing was changed.
- **`signIn` never opens an account with a password,** because the app also sends it by itself. `openAccount` and `newPassword` do, so the app sends them only after a click in its own window. No request over the network leads there: being signed in on a page isn't enough for a new password, it always needs the present one or such a link. Whoever can open the app as this person of the Mac can use it, and could read the data in the folder anyway.
- **Each link is a secret.** It goes only through this pipe. Logs go to the error output, and nobody is told the setup code.

## If a part of the page breaks

[SafetyNet.tsx](../web/src/SafetyNet.tsx) holds a part of the page. If something inside breaks while it is drawn, only that part says "Something went wrong here", and the rest goes on.

- **Where the nets hang:** around the open page, the menu's links, the notice about AI, a thread, a ticket beside the board, and each message's text. The last one, in [main.tsx](../web/src/main.tsx), holds everything, so nobody sees an empty page.
- **Trying again:** if the part breaks again within 10 seconds, it only offers to reload. Another address starts afresh.
- **What isn't sent:** drafts, waiting files and unsent messages live in [unsaved.ts](../web/src/unsaved.ts), outside of every net. What was typed in other forms of the broken part, such as an edit, stands above it to copy. Only a reload loses these, and the part says so first.
- **Workspace settings** live in [settingsDrafts.ts](../web/src/settingsDrafts.ts) in the memory of one tab for each account and workspace. The workspace name, invitation text and a new tool's name and address survive navigation. Saving or canceling clears the draft. Signing out or losing the owner role clears it too. The tab never puts these drafts in browser storage. Keys stay in the form, as do addresses containing `@`, `?` or `#`. Keep secrets out of names and URL paths.
- **Through a reload:** [keptUnsent.ts](../web/src/keptUnsent.ts) also writes unsent messages, drafts and the names and IDs of waiting files into the browser's storage for this one tab, under the account and the workspace. That goes through [remembered.ts](../web/src/remembered.ts), so it is cleared whenever the session ends, also from another tab or device, and when the person loses the workspace. It is written only while the writer's page is open, so a late answer can't bring anything back. If the same person signs in again in the open tab, what its memory still has is stored again. A message keeps its ID, so the server knows one that it saved before its answer got lost.
- **Tickets and runs, the same way:** [keptTickets.ts](../web/src/keptTickets.ts) has the forms for tickets, and [keptRunTexts.ts](../web/src/keptRunTexts.ts) has comments on a result, changes to them and answers to an agent.
- **Without a connection:** [outbox.ts](../web/src/outbox.ts) tells a refusal from a server that can't be reached. A refused message, or one older than 12 hours, waits for its writer and holds up nothing. Otherwise the whole channel waits, and is tried again after 2 seconds, then 4, up to 15, and at once when the live connection, the network or the person comes back. [uploads.ts](../web/src/uploads.ts) asks `/api/v1/health` in the same rhythm, and sends a file again only after an answer, once.
- **What was open before, without a connection:** [lastSeen.ts](../web/src/lastSeen.ts) keeps what the last 20 places showed, only in the memory of the tab. [useAnswer.ts](../web/src/useAnswer.ts) shows a copy only if a request got no answer at all (`NoReply` in [client.ts](../web/src/api/client.ts)). An error is an answer, so it shows no copy. Every copy knows which channels and projects decide who sees it. When one of them is missing in a new list from the server, the copy goes, and a late answer can't bring it back. A ticket and its runs count as one place. Runs from memory never reach the parts of the page that act on them, see `onRuns` in [TicketRuns.tsx](../web/src/TicketRuns.tsx). [remembered.ts](../web/src/remembered.ts) empties the rest when a person signs out, somebody else signs in, or a workspace is lost.
- **In other workspaces:** after a reload, [openOutbox.ts](../web/src/openOutbox.ts) also opens the outbox of every other workspace that has something stored, so it goes out without a visit.
- **For developers:** the browser's console gets the kind of error and the place in the code. The error's own message stays out, because it can quote what people wrote. Nothing is sent anywhere.
- **What it doesn't catch:** a problem in a click or in an answer from the server. That doesn't empty the page, and the code there shows its own message.

A new panel or a new area that works by itself gets its own net.

## How an AI service is asked

An owner connects a service on the page `/w/<workspace>/ai`, which is "AI help" in the menu. A test only asks a model to reply with "OK". Text of conversations goes out only when someone asks to summarize a thread or what is new in a channel, or to draft a ticket from a thread.

| Step | Where | What happens |
|---|---|---|
| 1 | [AIHelpPage.tsx](../web/src/AIHelpPage.tsx) | Sends the key once, if the service needs one. The page never gets it back |
| 2 | [services.go](../internal/ai/services.go) | Checks that the person is an owner before saving a new service |
| 3 | [secrets.go](../internal/secrets/secrets.go) | Encrypts the key with `SECRETS_KEY`, tied to its workspace, service, company and address. Changing any of those four things prevents the key from opening |
| 4 | [services.go](../internal/ai/services.go) | Stores the encrypted key. For a test, checks ownership again and opens the key. No transaction stays open while a company answers |
| 5 | [spending.go](../internal/ai/spending.go) | Before asking a model, reserves the highest possible cost. If that doesn't fit under the monthly limit, nothing is sent |
| 6 | [connection.go](../internal/addresses/connection.go) | Checks the numeric address at the moment of connecting, also after the name's address changed. Private addresses are refused unless `AI_LOCAL_SERVICES` lists them |
| 7 | [client.go](../internal/ai/client.go) | Asks, and turns every failure into one of the known problems. The company's error text stays out of the reply, because it can contain the key |
| 8 | [spending.go](../internal/ai/spending.go) | Replaces the highest cost with the real one, if the service reports it and it isn't higher |

- **Limits:** for each person, one running test and one answer, which is a summary or a draft. For each workspace, 2 tests and 5 answers. For the whole server, 4 tests and 20 answers. An answer is read up to 2 MB for a list of models, 256 KB for a text and 64 KB for an error.
- **Locks:** the member, then the channel, then the workspace's line in `ai_limits`, then all its AI services in the order of their IDs, then the workspace's counter. No change needs all of them. A request takes the limit before it reads the service, because it can wait there.
- **Money** is a whole number of billionths of a dollar, never a floating-point number.
- **If the real cost isn't known,** the highest one counts: after a broken connection, a timeout, an answer that makes no sense, or a stop of the server. Only a request that never went out or was clearly refused costs nothing. `refused` in [client.go](../internal/ai/client.go) lists those statuses, and only an empty body, a web page or a plain error in JSON counts as a refusal. If a failure reports what it used, that counts.
- **The month** changes at midnight in UTC. A request counts in the month in which it started, at the price from that moment. The use of someone who was removed still counts.
- **Prices** come from [prices.go](../internal/prices/prices.go), with the date and the companies' own pages. An owner's price for a model comes first. Without any price, the model can't be used.
- **It stays an estimate.** The highest cost counts one token for each byte, which is several times too much, so AI help can stop a little before the limit. If a service reports more than the highest cost, the highest cost counts too, and the page tells the owner to check the bill. So a wrong number can't use up the month, but a service that ignores our limit for the length of an answer can charge more than the page shows. Taxes, discounts and extra charges aren't known. An owner can enter a higher price for that.
- **The list of models** is only for owners. A name that shares 6 letters or digits with the key is left out. A bad service can still hide the key in a name, for example backwards. It has the key anyway.
- **A name that leads inside our network** gets the same words as one that doesn't exist, after at least 2 seconds. Two things still show: a lookup that itself takes longer than 2 seconds, and a service that the administrator listed, because it answers.

The server accepts `SECRETS_KEY` or `SECRETS_KEY_FILE` ([config.go](../internal/config/config.go)). An invalid setting stops startup. Without either, the server starts, but nothing that needs a stored key works.

## How a connected tool is asked

Owners connect tools on the page `/w/<workspace>/tools`.

| Step | Where | What happens |
|---|---|---|
| 1 | [connected.go](../internal/connected/connected.go) | Checks that the person is an owner. Encrypts the key, tied to its workspace, tool, address and header. The address never changes |
| 2 | [connection.go](../internal/addresses/connection.go) | Connects like an AI service: checked by number at that moment, without a redirect or a proxy. Private addresses must be in `TOOLS_LOCAL_ADDRESSES` |
| 3 | [client.go](../internal/connected/client.go) | Asks for the actions in the newest version of MCP. If the tool is older, it greets it and asks again. A failure becomes one of our own problems, and the tool's words go nowhere |
| 4 | [connected.go](../internal/connected/connected.go), [actions.go](../internal/mcp/actions.go) | Refuses the whole list if the key is in it. Writes out hidden characters, leaves out what can't be shown, and makes a fingerprint of each action |
| 5 | [connected.go](../internal/connected/connected.go) | Saves the actions. A changed one needs approval again, and a blocked one stays blocked, also if it was gone for a while |

- **Limits:** 20 tools in a workspace, 200 actions of each. One running check for each person, 2 for a workspace and 8 for the server. Asking for the list takes at most 30 seconds and reads 2 MB, and once more after a renewed sign-in.
- **Locks:** the member, then the tools, then the workspace.

## How an owner signs in to a tool

Some tools want a sign-in in the browser instead of a key. That is OAuth 2.1, as MCP describes it in its [chapter on authorization](https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization), version 2026-07-28. Only the server talks to the tool's service. The browser only shows its page.

| Step | Where | What happens |
|---|---|---|
| 1 | [connected.go](../internal/connected/connected.go) | A check without a key is refused, and the tool names a service. The page then offers the sign-in, and says whose account the agents will use |
| 2 | [oauth.go](../internal/connected/oauth.go) | Asks the service for its addresses. It either reads who we are at `/api/v1/tool-sign-in/client.json`, or we register there, once for each sign-in |
| 3 | [signin.go](../internal/connected/signin.go) | Keeps what is needed to finish, encrypted, for 10 minutes. The browser gets a cookie, and goes to the service |
| 4 | [signin.go](../internal/connected/signin.go) | The person comes back to `/api/v1/tool-sign-in/callback`. That works once, for the same person, with the same cookie. The server exchanges the code for an access |
| 5 | [signin.go](../internal/connected/signin.go) | Renews the access a minute before it ends, or if the tool refuses it |

- **Every address comes from a stranger.** So each one follows the rules for a tool's own address: HTTPS, checked by number when connecting, no redirect, no proxy. One from `TOOLS_LOCAL_ADDRESSES` only counts if the tool itself is at one.
- **What is stored:** the access, its renewal and the addresses that may get them, encrypted together and tied to the workspace, the tool and its address. None of it is in an address, a log or an answer of the API.
- **Some services only let in programs that somebody registered there.** Then the owner enters the client ID and the secret, and the page shows the return address to enter at the service. [program.go](../internal/connected/program.go) keeps them encrypted, together with the one service that they were entered for. If the tool names another one later, that one gets nothing, and the owner is asked again. Entering a key for the tool deletes them.
- **From the desktop app,** the person signs in with their own browser, which isn't signed in to Workngn and shares no cookie with the app. That browser alone finishes nothing, because the address could have been sent to somebody else, whose account would then be connected. So [handover.go](../internal/connected/handover.go) keeps the service's answer encrypted, and the browser gets a `workngn://` link with a word that works once. It opens the app on the same computer. The app sends the word with its session and the cookie from the beginning, and only then the server exchanges the code. A wrong word ends nothing, because any website can open such a link.
- **One renewal at a time:** many services end the whole sign-in if the same renewal comes twice. `connected_tools.renewing` says who does it, for 30 seconds at most, and everybody else waits for the result.
- **If the tool refuses an access,** the server renews it and sends the call once more. Nothing was done the first time, because the tool refused before it looked at the call.
- **If the service doesn't renew it any more,** owners read that they have to sign in again. Agents hear it too, and go on without the tool. The agent's page, the question before a start and the run's log say it too. They know only that an owner has to do something (`needsOwner`), not what. The same counts for a key that the tool refuses. Each owner of the workspace gets one message in the inbox when a start or a call notices it, however many notice it at once, and it goes when the tool works, gets another key or is removed. Before a refused call counts as that, we ask the tool once more for its actions, because some tools refuse single calls the same way.
- **Removing a tool or entering a key** deletes the sign-in, and asks the service to end the access. Nobody waits for that. Deleting a whole workspace only deletes it here.
- **People must open Workngn at `PUBLIC_URL`,** with HTTPS, or on this computer. The service sends them back there.

## How an agent calls a connected tool

No agent and no computer ever has the key of a tool. A call to a workspace tool goes from the agent to our helper, the runner, our server and then the tool.

| Step | Where | What happens |
|---|---|---|
| 1 | [agents.go](../internal/connected/agents.go) | The agent's owner turns a tool on, and can only be stricter than the workspace's owners |
| 2 | [tools.go](../internal/runs/tools.go) | The starter's yes names the tools, and the run keeps that list. For a ticket in a private channel, it's empty |
| 3 | [connected.go](../internal/runner/connected.go) | Before the agent starts, the runner opens each tool. The server asks the tool again, and the run keeps its actions and their levels |
| 4 | [connected.go](../internal/runner/workspace/connected.go) | The helper offers each action as a tool of ours. Known keys in the fields are hidden before they leave the computer, and then the call is refused |
| 5 | [tools.go](../internal/runs/tools.go) | `NoteCall` decides and writes the call down. It asks every right again, so losing one counts at once |
| 6 | [call.go](../internal/connected/call.go) | Sends it once, or once more after a refused access, each for up to 60 seconds, and hides the key in the answer. The answer is stored nowhere, and stops at 40,000 characters |

- **Never twice:** the computer counts the calls. The same number again gets how the call ended, without the tool's text, and nothing is sent. If the server crashed in between, the result is "unknown".
- **Two levels count:** the one from the start and today's, always the stricter one. So a stricter level counts at once, and a less strict one from the next start.
- **Removing:** the tool is gone for everyone at once, but runs that have opened it keep it. `Sweep` deletes the key after the last one. With `now=true` it goes at once.
- **Limits:** 200 calls in a run, and 64 KB for the fields of each.

**An action that needs approval** waits for the computer's owner:

1. `NoteCall` stores the exact call as "asked", and sends nothing. The agent is told to end and say why it needs it. Nobody is asked if the fields are over 2,000 characters, hold a known key, or if another call waits already. A run can ask 10 times, its other questions included.
2. When the agent has ended by itself, the runner pauses the run with only the number of the call and the agent's reason. The tool, the action and the fields on the page come from our own row ([pause.go](../internal/runs/pause.go)). If the agent also asked a question, the call goes first.
3. Only the computer's owner decides, within 30 minutes, and only "Allow once" or "Refuse" ([approve.go](../internal/runs/approve.go)).
4. Before the agent goes on, the runner opens the tools again and asks the server to make the allowed call. It doesn't say which one. `TakeAllowed` asks every right again, and refuses if the yes is older than 24 hours, or if the tool changed the action after the question.
5. The call is marked as "sending" before it leaves. So a second request never sends it again, also after a crash. The agent hears the result as text from outside.

**A program on a computer** is a tool without an address. Only the computer's owner adds one, with `workngn-runner tools add`, and it works only in runs that this person starts.

| | Connected tool | Program |
|---|---|---|
| Who knows what it is | The server | Only the computer. The server knows its name ([programs.go](../internal/computers/programs.go)) |
| Levels | On the page | In the terminal, saved in `tools.json` beside the approved folders ([tools_file.go](../internal/runner/tools_file.go)) |
| Who decides about a call | The server | Both. The server checks rights and writes the call down, and the runner checks its own list again ([tools_run.go](../internal/runner/tools_run.go)) |
| Who makes the call | The server | The runner, outside the agent's sandbox, with all rights of the person |

- **The yes counts for files:** the program and the scripts among its arguments. The runner compares their fingerprints at each start ([program.go](../internal/runner/localtools/program.go)). After a change, agents work without the program until a new yes.
- **An approval** also needs "Approve on the page" in the project's rules on that computer. The runner keeps the exact call itself. After the yes, it makes the call only if the server names the same one and nothing has changed. It notes that before the call, so a crash never leads to a second one.
- **Its processes** end with the agent. After a crash of the runner, the next cleaning ends them.
- **No keys:** a program that needs one is refused, and so are starters that fetch code, such as `npx`. A program gets only `HOME`, `PATH`, `LANG` and `TMPDIR`.

## How a thread is summarized

The button is at the top of a thread. Owners turn summaries on and off on the AI help page ([AIKinds.tsx](../web/src/AIKinds.tsx)), which says first what that means. The server part is in [summaries.go](../internal/ai/summaries.go), [threads.go](../internal/ai/threads.go) and [answers.go](../internal/ai/answers.go), the switch is in [kinds.go](../internal/ai/kinds.go), and the thread comes from [read_thread.go](../internal/messages/read_thread.go).

1. **An owner turns summaries on** and chooses a service and a model. A notice in `#general` names the company, because everyone's text can go there. Another service posts a new notice, and another model doesn't. A compatible service is named by its host and path, because at one host each path can belong to someone else. If the service is removed or gets a new address, summaries are off. Whenever they go off, another notice says so, because the one before still names the company.
2. **Someone asks,** and sends the ID and the name of the service that they agreed to. If either is different by now, nothing is sent. The ID alone isn't enough, because an owner can give a service another address. They agree to a service and not to a model, so another model at the same service doesn't stop the request.
3. **One transaction** checks that the person can see the channel, and that it's public or its people turned summaries on, reads the thread and reserves the highest cost. The channel can't become private until that is saved.
4. **The service gets** our orders, and for each message a number, the writer's name, the current text and the names of its files. Notices are left out, because they aren't the words of the person that they name. The whole request has a budget of 100,000 bytes, including the instructions. The newest replies that fit go along, and the first message unless it was deleted or is a notice. Without a reply that fits, nothing is sent.
5. **Right before the text leaves,** when the connection to the service stands, the server looks again: at the person, the channel, the chosen service and the messages. After an edit, a deletion or any other change that matters, nothing is sent and nothing is paid. Reaching a service can take 10 seconds, so this is as late as possible.
6. **The answer is checked** like text from a stranger. A point without a message that was really sent is dropped, and so is one that shares 12 letters or digits with the key, or in which nobody could see anything. The rest is plain text: at most 10 points of 300 characters. A malformed point or number doesn't spoil the others, because the answer is paid.
7. **Before the person gets it,** the server looks again. Someone who can't see the channel any more gets the same answer as for a missing one. If a message that was sent is deleted, there is no summary, and the person hears that it may have cost money. After an edit or a new reply, it's marked as outdated. What it cost counts in every case.

**What is left:** no lock waits for another company's computer. So a message that is deleted in the short moment between the last look and the first byte still goes out. If an owner replaces the key in these seconds, the request still uses the old one, at the same address, and the person gets the summary.

**On the page,** [summaries.ts](../web/src/summaries.ts) keeps the summary in memory until the page is loaded again, and [ThreadSummary.tsx](../web/src/ThreadSummary.tsx) shows it. The page asks before the first thread goes to a service, and again after a reload or when the service changes. When live updates say that a message in the summary was deleted, the whole summary disappears. The same happens if the page missed updates, because then nobody knows. After an edit or a new reply, it says that it is out of date.

The server stores the summary nowhere, not even in a log. A message can still talk the AI into a false point, so nothing in the product may act on a summary.

## How what is new in a channel is summarized

"Summarize new messages with …" stands beside "Show people" at the top of a channel, when at least 5 new messages can go to the service or the page hasn't loaded all the new messages yet. It goes the same way as the summary of a thread and has the same switch. `CatchUp` in [summaries.go](../internal/ai/summaries.go) and `ReadChannel` in [read_thread.go](../internal/messages/read_thread.go) have what differs:

- **The page says where it starts,** by the number right before the first new message. The server's own mark can't be used, because it moves while the person reads. A wrong number does no harm: everyone who can ask can read the whole channel.
- **What goes out** is what the channel shows from there on, so also the person's own messages, and replies that were also sent to the channel. The names of attached files go along, as with a thread, but never what is in them. Other replies stay out, and the question says so. If it's too much, the newest messages go. A channel summary can have up to 12 points.
- **A yes to threads doesn't count here,** because this can be much more text.
- **On the page,** the same [summaries.ts](../web/src/summaries.ts) keeps the summary, also after everything is read. `useNewSummary` in [ThreadSummary.tsx](../web/src/ThreadSummary.tsx) shows it.

## How a private channel gets AI help

It takes two decisions. An owner who belongs to the channel can make both. [private.go](../internal/ai/private.go) has all of it.

1. **An owner allows it for the workspace** on the AI help page ([AIPrivate.tsx](../web/src/AIPrivate.tsx)). That sends nothing yet. A notice in `#general` says so, and `private_channels` in `ai_limits` keeps it.
2. **Someone inside turns it on in their channel,** in the channel's settings ([ChannelAIHelp.tsx](../web/src/ChannelAIHelp.tsx)). They send every kind of help with the service that they saw. If anything is different by now, nothing changes. A notice in the channel names the person, what is sent and the company, and a mark stays at the top. Everyone in the channel can turn it off.

- **A line in `ai_channels` is a yes to one kind of help with one service.** Everything that ends one of the two deletes the lines: an owner leaves private channels out, turns the kind off, chooses another service, or removes it or gives it another address. So nothing comes back on by itself. `isOnIn` still asks for the owner's switch, the chosen service and the line together.
- **The last look counts here too.** For a private channel it also waits for an owner who is just ending it. Someone who loses the channel, or a switch that goes off, stops the text before it leaves, and nothing is paid.
- **Outside, nobody learns of it.** The switch of a channel is told as a change of that channel, which only its people hear, and never as `ai_changed`. Every request about it answers "not found" to anyone else, owners included. The list of use says who asked and what it cost, and never where.
- **A ticket from a private thread** can only go into a project at home in the same channel. The check is the same as without AI, and it runs before a draft is written.

## How a ticket is drafted from a thread

"Draft with AI" stands beside "Create ticket" at the top of a thread. It goes the same way as a summary, through `send` in [threads.go](../internal/ai/threads.go), with the same checks, last look and limits, but it needs no reply. [drafts.go](../internal/ai/drafts.go) has only what differs:

- **Its own switch.** Owners turn drafts on by themselves, with their own service and model. A yes to summaries doesn't count for drafts, on the server or on the page.
- **More text goes out:** besides the messages and the names of their writers and of attached files, also the names of the labels of the project that the ticket is for. The person must be able to create a ticket from this thread in that project. Otherwise nothing is sent. A draft for a private channel includes the labels of the chosen project in that channel.
- **The answer** is a title, a description, a priority and labels. The service gets the labels as numbers. A number or a priority that doesn't exist is dropped.
- **It creates nothing.** The server returns the draft and stores it nowhere. The page puts it into the form, where the person changes it and presses "Create ticket". That is the normal request for a ticket, with the normal checks. So a message that talks the AI into something can only change words that a person reads first.

[threadDrafts.ts](../web/src/threadDrafts.ts) keeps the draft, also when the thread is closed while the AI writes, because it is paid. In the same tab, it also survives a reload. A title that the person typed isn't replaced. If the thread changes after the AI got it, a note above the form says so. What stands in the form stays, because the person may have changed it.

## Where do I put...?

| I want to add | Do this |
|---|---|
| A request | Describe it in `api/openapi.yaml`, run `make generate`, then answer it in `internal/httpapi/`. The Go code won't build until you do |
| A request inside a workspace | Do the same, with an address that starts with `/api/v1/workspaces/{workspaceId}`. The access check in [access.go](../internal/httpapi/access.go) then runs first, and `workspaceOf(r)` gives you the workspace and the person's role. If the request changes something, call `Lock` from [members.go](../internal/members/members.go) first in the same transaction, and use the role it returns: the person may have been removed since the access check. Add the request to the list in [late_test.go](../internal/httpapi/late_test.go). If it is about something in a channel, use the rule in "Who can see a channel" |
| A database change | Add the next numbered file in `internal/database/migrations/`. Never edit one that is already on `main`. [check-migrations.sh](../scripts/check-migrations.sh) refuses that, and a number that isn't higher than all on `main` |
| A change that others should see live | Run it inside `Save` from [events.go](../internal/events/events.go), and call `Record` last, after every other lock. Only inbox items come after it. A new kind also goes into `LiveUpdate` in `api/openapi.yaml`. If your change is saved as part of a larger one, call `Announce` after that |
| Something only the person themselves should see live | Call `StateChanged` inside `Save`, and add it to `PersonState` in `api/openapi.yaml` and to `LoadOwnState` in [unread.go](../internal/httpapi/unread.go). It must load fast, because one message can change many people's state |
| Something on the page | Put what you see in a `.tsx` file in `web/src/`, and the logic in a `.ts` file with a test beside it |
| A browser test | Add a `.spec.ts` file in `web/e2e/`. [journey.ts](../web/e2e/journey.ts) shows how. Every test gets its own empty database. Three tests run at the same time, each with its own server, page and database, so a test never uses a fixed port or name outside them: see [worker.ts](../web/e2e/worker.ts). `E2E_WORKERS` changes the number. `newRunner` gives it a real runner with an empty settings folder. It runs in Chromium. See below for WebKit |
| A setting | Read and check it in [config.go](../internal/config/config.go), and explain it in [Settings](settings.md) |
| An email | Send it with [mail.go](../internal/mail/mail.go). Test it against the fake server in `internal/mailtest/`, never a real one |
| A secret to store | Encrypt it with a `Box` from [secrets.go](../internal/secrets/secrets.go), and tie it to where it belongs. Never put it in a log, an error or an answer |
| A request to a connected tool | Send it through `internal/connected/`. Test it against the pretend tool in `internal/connectedtest/`, never a real one |
| A request to an AI service | Send it through `internal/ai/`, never directly. Test it against the fake service in `internal/aitest/`, never a real one |
| Accounts and access | `internal/accounts/` signs people in, `internal/workspaces/` manages invitations and workspace lifetime, `internal/members/` locks membership during changes |
| Conversation | `internal/channels/` handles visibility and direct conversations, `internal/messages/` handles threads, reactions and search |
| Personal state | `internal/unread/` tracks reading positions, `internal/inbox/` groups notifications, `internal/events/` announces changes |
| Project work | `internal/projects/` manages projects and labels, `internal/tickets/` manages ticket changes and links |
| Agents | `internal/computers/` pairs machines, `internal/agents/` controls sharing, `internal/skills/` keeps versions of instructions, `internal/answers/` handles channel questions, `internal/runs/` queues ticket work and stores results |
| Storage | `internal/database/` connects and migrates, `internal/files/` handles uploads, `internal/export/` builds public archives, `internal/readable/` will turn one into pages, `internal/moving/` will read what comes from other programs: tickets in `internal/moving/tables/`, chat in `internal/moving/chat/`, `internal/backup/` saves and restores the server |
| Server and page | `internal/config/` reads settings, `internal/buildinfo/` identifies the build, `internal/local/` runs a local server, `internal/page/` serves built assets, `internal/compress/` compresses responses |
| API, email, text and secrets | `internal/api/` holds the generated Go interface and types, `internal/mail/` sends email. `internal/names/` validates names, `internal/visible/` renders untrusted text, `internal/known/` masks known values, `internal/secrets/` encrypts stored credentials |
| Requests to others, and prices | `internal/addresses/` checks destinations, `internal/places/` limits concurrency, `internal/mcp/` reads tool actions and replies. `internal/models/` validates choices, `internal/prices/` lists rates |
| Only for tests and trials | `internal/dbtest/` sets up databases, `internal/porttest/` assigns ports to tests. `internal/runner/testenv/` gives runner tests their own home folder and settings. `internal/runner/area/areatest/` checks isolation, `internal/runner/tool/tooltest/` checks adapters, `internal/runner/tool/testdata/` contains fixtures including `internal/runner/tool/testdata/ordinary/` for executable checks. `internal/runner/codex/codextest/`, `internal/runner/opencode/opencodetest/` and `internal/runner/kimi/kimitest/`. `internal/runner/claude/firstruns/` checks Claude Code, `internal/runner/opencode/tryreal/` checks OpenCode with a pretend service. `internal/backup/testdata/released/` keeps one backup of each published version, in `internal/backup/testdata/` |
| Runner | `internal/runner/` connects, checks project rules and coordinates work |
| Copies and programs of a run | `internal/runner/copies/` manages worktrees, `internal/runner/journal/` stores the separate disk log. `internal/runner/programs/` checks installations, `internal/runner/process/` starts and stops programs. `internal/runner/area/` protects local servers, `internal/runner/keyplaces/` lists sensitive locations, `internal/runner/srt/` configures Sandbox Runtime |
| Keys and tools of a run | `internal/runner/apikey/` handles personal keys, `internal/runner/keychain/` stores them in the Mac's Keychain, `internal/runner/apikey/pretend/` supplies test storage, `internal/runner/relay/` forwards model requests. `internal/runner/workspace/` serves workspace actions, `internal/runner/localtools/` runs tools on the computer |
| Coding tools | `internal/runner/tool/` defines the interface, `internal/runner/claude/`, `internal/runner/codex/`, `internal/runner/opencode/` and `internal/runner/kimi/` implement it |
| A decision | Add the next numbered note in `docs/decisions/` |

The [contributing guide](../CONTRIBUTING.md#4-check-it) lists local checks. [How we work](how-we-work.md#what-github-checks) covers pull requests, nightly checks and release rehearsals.

### Which browser tests run in WebKit too

Every test runs in Chromium. Safari and the desktop app on macOS and Linux use WebKit. [Playwright configuration](../web/playwright.config.ts) selects additional browser coverage by tag.

- **Add the tag** if the test is about layout, scrolling, focus, the keyboard, a phone, cookies, or a connection that is lost or a page that closes: `test("Bo scrolls", { tag: "@webkit" }, async ({ open }) => {`
- **`@webkit-first`** instead is for about 20 of them, on a phone or about scrolling and layout. `E2E_PROJECTS=webkit-first scripts/e2e.sh` runs only those, in about half a minute. So if you add one, take another away.
- **Leave it out** if the test is about our own logic, such as a late answer, a wrong code or who may do something.
- **To move with the keyboard,** press `tabKey(page)` from [keys.ts](../web/e2e/keys.ts) and not "Tab". On a Mac, WebKit skips links and buttons without Option.
- **If a test can't work in another browser,** call `leaveOut` from the same file and say why.

`make check` runs all tests in Chromium and tagged tests in WebKit. The [main checks](../.github/workflows/check.yml) run Chromium on Linux each night. The [browser workflow](../.github/workflows/browsers.yml) runs tagged tests in WebKit on a Mac and Firefox on Linux. Pull requests use Chromium only and warn if the nightly run failed.

`E2E_PROJECTS` chooses the browsers: `scripts/e2e.sh` has the normal choice, and the files in `.github/workflows` set their own. To try every test in one of the others, run `E2E_PROJECTS=webkit-all scripts/e2e.sh` or `E2E_PROJECTS=firefox-all scripts/e2e.sh`.

## Three rules

1. **Never edit generated files.** They are `internal/api/api.gen.go` and `web/src/api/schema.gen.ts`. Change the description instead.
2. **Check permissions on the server.** The page can hide a button, but only the server can refuse a request. [access.go](../internal/httpapi/access.go) checks the workspace, and [one function in the database](#who-can-see-a-channel) the channel.
3. **Save first, then announce.** A change is stored in the database before anyone is told about it live, so a lost connection never loses data. The code is in [events.go](../internal/events/events.go).
