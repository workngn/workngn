# Product features

This document says exactly how the product should behave. [Architecture](architecture.md) says how the code does it, and the [roadmap](roadmap.md) says when. If they disagree about behaviour, this document wins.

**Not everything here works yet.** The [README](../README.md#what-works-today) and the [website](https://workngn.ai/features/) say what does. Agents work with Claude Code on a Mac so far.

- Sections 1 to 11 are the plan for the first version. The [notes of a version](releases/README.md) say what it lacks and which bugs we know. Section 12 lists what comes later.
- IDs such as F3.4 match the roadmap.

## 1. Words we use

| Word | Meaning |
|---|---|
| **Workspace** | One team's private space |
| **Channel** | A named conversation, public to the workspace or private |
| **Thread** | A message and its replies |
| **Project** | A set of tickets with a prefix, such as `APP`, and a home channel |
| **Ticket** | A piece of work, such as `APP-12`, with exactly one thread |
| **Agent** | An AI teammate that can be assigned tickets. It works through a coding tool |
| **Computer** | A machine connected to the workspace that agents run on. The program on it is the runner |
| **Coding tool** | The program that does an agent's work. In 0.1, that's only Claude Code |
| **AI service** | An AI company's service, connected with a key, that powers built-in help such as summaries |
| **Run** | One attempt by an agent at a ticket |

## 2. Who can do what

There are two roles. The person who creates a workspace is its first **owner**, and everyone else joins as a **member**.

| Action | Member | Owner |
|---|---|---|
| Read and post in public channels | Yes | Yes |
| Create channels, projects and tickets | Yes | Yes |
| Rename, archive and restore a channel they can see | Yes, except `#general` | Yes, except `#general` |
| Edit any ticket they can see | Yes | Yes |
| Edit their own messages | Yes | Yes |
| Delete messages | Their own, and what agents on their computer or in their runs wrote | Any they can see |
| Read private channels and direct messages | Only if they're in them | Only if they're in them |
| Connect their own computer and create agents on it | Yes | Yes |
| Use an agent | If its computer's owner allows it | If its computer's owner allows it |
| Disconnect a computer | Their own | Any |
| Leave the workspace | Yes | Yes, unless they're the only owner |
| Invite and remove people, and change roles | No | Yes |
| Connect AI services and shared tools, and see all AI usage | No | Yes |
| Create and edit skills | Yes | Yes |
| Change workspace settings and export data | No | Yes |
| Delete the workspace, and bring it back within 30 days | No | Yes |

- A workspace always has at least one owner. The last owner can't leave or be demoted.
- Workspace owners get no automatic right to use someone else's computer.
- A private item someone can't access looks the same as one that doesn't exist.

## 3. Accounts and workspaces

**Accounts (F1.1, F1.10)**
- Sign up with name, email and a password of at least 12 characters.
- On a server that the desktop app started on the same computer, a name is enough for the first account. Only the app opens it, until the person adds an email address and a password.
- After 5 failed sign-ins, further attempts are slowed down.
- **A forgotten password on one's own computer:** in the menu of the desktop app, "Forgot Your Password…" opens the account, or a page for a new password. Only the app that runs this server has it. If no account with a password belongs to this computer, the app says so.
- Only the newest password reset link works. It works once and expires after 1 hour. Resetting a password signs out every device and disconnects the person's computers.
- A signed-in person changes their own password or email address with their current password. A new password signs out every other device, and their computers stay connected. A new email address signs out nobody. If the server can send email, it counts only after the person has used a link that was sent there, signed in to the same account, and the old address gets an email about the change. The link works once, for 1 hour. Without email, a new address counts at once. Both changes end a reset link that is still open. An account with only a name adds an address and a password first.
- **Deleting one's own account:** the person types their password, or their name if the account has none. It's for good, and the page says so first. Name, email address, password, sign-ins, inbox, personal settings, connections to computers and agents' secrets are deleted at once. Only a counter of emails that were just sent to an address stays for up to about two hours, with a hash instead of the address. Their agents are archived, and no agent goes on for them. Messages, tickets and files in workspaces with others stay, under the name "Deleted person", and so do keys that they entered there for AI services and connected tools. A name that somebody typed into a message stays too. Whoever is the only owner of a workspace with others has to make someone else an owner first, or delete the workspace. A workspace with nobody else in it is deleted with the account, without the 30 days. If it was the last account, the server asks for a new setup code, which it prints when it starts again. Older backups still have the account.
- Without email set up, the server's administrator can create a reset link by command.

**Workspaces (F1.2, F1.3)**
- A new workspace has a small example for the person who made it: a made-up talk, a ticket, and an agent's result to accept or send back. It opens first. Every part is marked as an example, nothing in it starts an agent or costs anything, and nobody else sees it.
- The example is no real project, ticket or run, so it is never in the inbox, the search, the costs or a list. One click removes it for good, and nothing else changes. Workspaces from before it have none.
- With just one workspace, opening Workngn takes you straight there.
- A person can belong to several workspaces and switch between them. Each workspace keeps its content private from the others.
- A workspace that takes longer than half a second to load says so. If it can't be loaded, the page says why, keeps trying, and has a button to try again.
- **Deleting a workspace:** an owner types its name and their password. Whoever has only a name, because the app opens their account, has no password and types only the name. It closes for everyone at once, computers are disconnected and agents stop. For 30 days, everyone who was an owner can bring it back from Home, with its people, messages, tickets and files. Computers have to be connected again, invite links made again, and keys and secrets entered again. After that, everything in it is deleted for good. Code on people's computers is never deleted.

**Invitations and members (F1.4, F1.9)**
- With 10 people or more, the Members page lets you find a name, show only owners or put the newest members first.
- After naming a workspace, a page offers the invite link, and "Not now" skips it. It doesn't come at an address that only this computer reaches. A sentence written there is also the first message in # general.
- Whoever makes a link can write one sentence of at most 200 characters. Everybody with the link reads it before they join, with the name of whoever wrote it. It isn't shown once that person has left.
- An invite link says who made it and for which workspace. It expires after 7 days and can be cancelled at any time. If the page is open at an address that only its own computer reaches, such as `localhost`, it says before a link is made that nobody else could open it. Removing someone ends all links of the workspace, because that person may still have one.
- Removing someone ends their access immediately, disconnects their computers, archives their agents and stops the agents' runs. Their messages and tickets stay under their name.
- After a removal, the page says how many open tickets the person and their agents still have, and leads to a list of them from every project. If somebody leaves by themselves or deletes their account, each owner who can open at least one of these tickets gets one item in the inbox that leads to the same list. Owners only see and count tickets that they can open. Results in review come first, and tickets in archived channels are left out.
- Everyone can leave by themselves, except the only owner. It has the same effect as being removed.

**App frame (F1.5)**
- Sidebar: inbox, my work, channels, direct messages, projects and agents. The main area shows the current page, and a side panel shows threads and tickets.
- You can fold Channels, Direct messages, Projects and Workspace. The menu remembers which you folded.
- When the server has a new version, the page offers to reload. You can dismiss the notice unless the page is already missing changes.
- Light and dark follow the system unless changed. The choice and "Sign out" are behind the person's name at the foot of the menu.

## 4. Conversation

**Channels (F1.6, F2.7)**
- Every workspace starts with `#general`, which can't be renamed, left, archived or made private.
- Public channels have unique names. A channel name has up to 80 letters, numbers, `-` or `_`. Capitals become lowercase and spaces become `-`.
- Find channels by name, show only those you joined or those you haven't joined, and join one from the list. Archived channels stand last.
- In a channel with 10 people or more, you can find someone by name in the list of people.
- Archived channels are read-only, stay searchable and can be restored. Archiving also stops the agents' runs in the channel's projects.
- A public channel can become private. A private one can't become public, so past messages are never exposed.
- New members of a private channel can read its earlier messages, and are told so when they join.
- Only the people in a private channel can see it, workspace owners included. For everyone else it doesn't exist.
- Private channels may share a name with each other and with a public one.
- Only a workspace owner who is in the channel can make it private, because it can't be undone and takes the earlier messages away from everyone else. An archived channel must be restored first, as for renaming.
- Everyone in a channel can add people from the workspace and remove others, except from `#general`. A line in the channel says who added whom.
- The last person can't leave a private channel, but can archive it.
- If the last person leaves the workspace or is removed from it, nobody can open the channel any more.

**Messages (F1.7, F1.8, F2.2)**
- Up to 10,000 characters, with bold, italics, lists, links, quotes and code blocks.
- Code or a text of more than 100 lines is folded. It can be opened, copied and closed again, and what stands around a long log stays in view.
- With a mouse or trackpad, Enter sends or saves and Shift+Enter adds a line. When touch is the main pointer and nothing can hover, Return adds a line in a message, reply or edit. Tap Send or Save changes to finish. If the list of names is open, Enter or Return picks the highlighted name.
- People edit and delete their own messages. A workspace owner can also delete those of others, where they can see them.
- Someone who edits a message in two tabs is shown both versions, and chooses. If the message is deleted meanwhile, what they wrote stays until they discard it.
- Edited messages are marked. Deleted messages disappear, but leave "Message deleted" if they had replies.
- Several messages of one person within five minutes of the first stand together, with the name and picture once. A new day, the line for new messages, a line by the product, a deleted message and a reply shown in the channel end such a group. The time of each later one shows with the mouse or the keyboard, and always on a phone, and screen readers always hear who wrote it.
- On a phone, a small button with three dots at the end of a message opens its buttons below it. Only one message is open at a time, and a tap elsewhere or Escape closes it. A computer with a mouse and a touch screen has this too while somebody uses a finger.
- "Copy link" is on every sent message, reply and ticket. The link opens at that message, also after signing in first. If the browser refuses to copy, the link stands selected in a field.
- In a message, such a link shows what it leads to, and opens in the same window: a ticket as its live card, and a message as "Message in # shop" or "Direct message", never its text or author. A link with words of its own keeps them. To someone who can't see the target it's a plain address, exactly like one that leads nowhere, also after they lose a channel. A link to a deleted message says "Message deleted".
- A message that can't be sent stays visible with a retry button. Retrying never posts it twice.
- Without a connection, messages say that the server can't be reached, and go out by themselves once it can. They keep their order: later ones in the same channel wait for the earlier ones.
- Unsent messages and typed drafts survive a reload of the page, because a phone throws a sleeping page away. They stay in that browser tab, only for the person who wrote them, until the tab closes or their session ends. If they didn't sign out in that tab themselves, the open page still has them for their return, but a reload ends that. A message from more than 12 hours ago waits for "Try again" instead of going out by itself. Another workspace doesn't have to be opened for that: what waits there goes out too.
- Files that aren't in a message yet also survive a reload, once they are uploaded. One whose upload was cut off is still listed by name, says so, and has to be added again. Until then the message can't be sent without removing it.
- If the page stays open, an interrupted upload starts again once when the server answers. After that, "Try again" does it.
- After a lost connection, missed messages appear in order without refreshing.
- While the server can't be reached, the last 20 channels, conversations, threads, tickets, ticket lists and boards that were open in this tab still show what was there. A line on top says since when it may be old. A ticket also shows what agents did. A run that hadn't ended says "Unknown" instead of "Working", there may be newer ones, and nobody can stop, answer or decide anything there until the server answers. It's never stored: it goes with a reload, with signing out, and as soon as the server says that the person can't see it any more.

**Threads (F2.1)**
- Replies open in the side panel. The channel shows the number of replies and the latest reply time. Lines that the product writes itself, such as "Claude started on APP-12", don't count.
- You follow a thread when you start it, reply to it or are mentioned in it by name, and you can stop following it. In a conversation, everyone follows a thread from its next reply on, because all of them are meant. After you stopped, a mention, someone else's reply or a ticket assignment doesn't start it again, but a reply of your own does.
- When you create a ticket, even from someone else's thread, or become its assignee, you follow its thread from then on unless you stopped following it. You keep following when the assignment changes or ends. Agents don't follow threads. The inbox names the ticket by number and current title for replies if you can see the ticket.
- A reply can also be sent to the channel.
- With the keyboard, the buttons of one message are one stop for Tab, and the arrow keys move between them. Screen readers hear what others write in the open channel or thread. More than three messages at once are only counted.
- Screen readers also hear when chosen files are ready to send, when someone else or an agent changes the status, priority or assignee of the open ticket, and when a run begins, asks something or ends. The log of a run isn't read out while it grows. Whoever reads a line in it with the keyboard keeps their place.

**Mentions (F2.3)**
- `@name` notifies one person, and `@channel` notifies everyone in the channel after a confirmation.
- A name typed in full by hand counts like a chosen one, whatever its capitals, but not in code or in an address. If it can mean two people, it notifies nobody, and the page says so before sending. An agent's name typed by hand is only a name: only choosing it from the list asks the agent.
- Mentioning someone who isn't in a private channel or conversation doesn't notify them. The sender is told, also while they type the name by hand.
- Adding a mention to a sent message notifies that person, and taking it out takes the mention from their inbox. The message stays there if it reaches them for another reason, such as a thread that they follow.

**Direct messages (F2.6)**
- Find conversations by the names of the people in them, show only groups or only conversations with new messages, or start one with someone you find.
- Between 2 and 8 people. Nobody can be added later. Whoever wants one more person in it starts a new conversation with all of them, so earlier messages stay private.
- The same people always have the same conversation. It has no name, and can't be left or archived.
- The others see it after its first message, not when somebody opens it.
- When someone is removed from the workspace, the others can still read the conversation, but nobody can write in it. It opens again when that person returns.
- Reading a conversation clears its messages from the inbox, except mentions.

**Reactions (F2.8)**
- Any standard emoji. The names show on hover, and with "Show names" on a touch screen. Hover shows 20 of them, then "and 181 others". After more than 20, "Show all names" is there for everyone. Reactions don't send notifications.
- Who can write in the channel can react there, but not to a line from the product, such as "Bo joined". A message can have 20 different emoji.
- Deleting a message deletes its reactions, and nobody can add new ones, also when it stays for its thread.

**Files (F2.9)**
- Up to 25 MB each and 10 for each message. A PDF shows its name and size, and opens in a tab of its own.
- All workspaces on a server share its file storage. Each person can have up to 20 unsent files across all those workspaces.
- Access follows the message. Deleting the message deletes the file.
- People add files with the button, by dropping them on the box to write in, or by pasting. If a paste also has text, only the text counts.
- Files go up as soon as they're chosen, and wait with the unsent text. Each shows its progress, "Remove", and "Try again" if it failed.
- "Send" sends nothing while a file goes up or after one failed. The text stays, and the page says why.
- If the server cleared a file away because it waited too long, Workngn uploads it again automatically only if the page stays open. After a reload, add the file again.
- Signing out, or losing the channel, drops the files that wait and stops what is going up.
- Whoever signs out with something that isn't sent or saved is asked first, because signing out deletes it.
- "Not sent" stands beside a channel or conversation in the menu while a message there couldn't be sent. On a phone, the button of the menu says it too.
- A message can have only files. Then the inbox and the notification show their names. Whoever hides the text in notifications hides these names too.
- The server removes the place where a photo was taken, before anyone else can open it. This covers JPEG, HEIC, AVIF, PNG, WebP and GIF. The picture, its turn, the camera and the time stay. If the notes in a JPEG, PNG or WebP are damaged or written in an unusual way, all of them go, apart from the turn. A picture with more notes than any real one has is refused. It doesn't cover movies, PDFs, TIFF and a camera's raw files, nor the name of a place, such as a city that a photo program or a person wrote in, nor a camera maker's own notes. Pictures that were uploaded before this came keep their place.
- Only PNG, JPEG, GIF and WebP pictures have previews. HEIC and AVIF files can only be downloaded. Click a preview to see the picture large, over the page. A PDF only opens in a tab of its own, because it can ask for text, and that must never look like a question from Workngn. Other files are only downloaded.
- A search result names the files of its message, and finds a message by the name of a file. All words must be in the text, or all in one name. An agent's search finds only texts.
- Without a folder for files on the server, the button is missing.

**Search (F2.10)**
- Search by words, person, channel and date, across messages the person can access, and by the names of their files. File contents aren't searched.
- All words must fit, whole or at the start of a word.
- Accents don't matter: "ubersicht" finds "Übersicht", and the other way round. A word with a typing mistake finds nothing.
- Channels, conversations, projects and people whose names fit stand above tickets and messages, unless a person, a place or a day was chosen. The names fit as in "Jump to…", and nothing hidden is found or counted.
- Back and reload bring the search back in the same tab.
- The newest messages come first. A result opens in the panel for its thread, at that message.

## 5. Notifications

**Unread and inbox (F2.4, F2.5)**
- Reading on one device marks it as read on all of them.
- The inbox collects these events. Items can be opened, marked as done or cleared together.
- The number of open items stands next to "Inbox" in the sidebar, in the color for "needs you". On a phone, the closed menu shows the same number, or "New" if only channels have something new.
- In the menu, a channel, conversation or thread where something new mentions the person has an "@" in place of "New". It goes once they have read that far or marked the mention as done. A muted channel shows it too, because a mention by name still reaches the inbox.
- A message from another day says its day beside the time.
- A mention or a reply opens in the panel for its thread, so an old one is in view at once. A direct message opens its conversation, and an item from "all messages" its channel or, for a reply, its thread, because reading there clears them.
- Reading a thread clears its replies from the inbox. Mentions stay until they're marked as done.
- What a person decides is done for them at once: when they accept a result or move its ticket to another status, the ends of its runs leave their own inbox. Everyone else keeps theirs.
- From an open item, go to the previous one or the next one still waiting. You can mark it as done or take it back without leaving the message or ticket.
- A done item can be put back for 30 days. "Done items" under the inbox leads to all of them.
- The direct messages of a conversation are one row, with the newest line and their number. "Mark as done" covers the messages up to that line, so one that arrives in the meantime stays. Taking it back brings back the same messages. The number beside "Inbox" counts these rows.
- The mentions and replies of one thread are one row too. It says how many messages there are and how many of them mention the person, and opens the first one they haven't read. Opening it counts nothing as read that wasn't in view.
- "Mark all as done" asks nothing first. "Undo" stands beside it until the person leaves the inbox, so nobody has to be quick. It brings back exactly what was cleared.
- Whoever loses sight of a channel loses its items too. If someone else took them out of a private channel, one line says so, with the name that the channel had then and nothing else from it. Whoever leaves a channel that they still can see finds its messages and replies under the done items. Mentions stay, because somebody may wait for an answer.

| Event | Inbox | System notification |
|---|---|---|
| You're mentioned | Yes | Yes |
| You get a direct message | Yes | Yes |
| Reply in a thread of a conversation | Yes, unless you stopped following it | Yes |
| Reply in a thread you follow in a channel | Yes. An agent's answer only for the person who asked | No |
| A ticket is assigned to you | Yes | Yes |
| Someone else finishes or cancels a ticket you created | Yes | No |
| An agent you started has a question | Yes | Yes |
| Someone else answers the question of an agent you started, or nobody decides in time about a command | Only under the done items | No |
| Someone else takes back work that an agent hadn't begun for you | Only under the done items | No |
| An agent on your computer wants to run a command that needs your yes | Yes | Yes |
| An agent you started finishes, fails or is interrupted | Yes | Yes |
| A limit or someone else stops an agent you started, while it works | Yes | Yes |
| Someone else accepts changes to files by an agent on your computer | Yes | No |
| Someone else takes you out of a private channel | Yes | No |
| Someone shares an agent with you, or stops sharing it | Yes, only the newest of the two | No |
| Someone leaves the workspace, and you're an owner who can open one of their open tickets | Yes | Yes |
| An AI service or a connected tool needs an owner, and you're one | Yes | Yes |
| Other messages in a channel | Only with "all messages" | No |

**Choices (F2.11)**
- Each channel can be set to all messages, mentions only (the default) or muted. An archived one can't, because nothing new comes there.
- Everyone chooses for themselves, and nobody else sees it. Leaving a channel forgets the choice.
- "All messages": every message that the channel shows reaches the inbox, and reading the channel clears it. Lines that the product writes itself don't count, and neither do replies that are only in a thread.
- "Muted": the channel stays in the menu, more quietly and without a mark for new messages. A mention by name still reaches the inbox, and @channel doesn't. Replies in a thread that the person follows still do, because they can stop following it.
- A quieter choice leaves what is already in the inbox, until it's read or done.
- Whoever reads a public channel without joining has the default. Direct messages have no choice, because all of them reach the inbox.
- System notifications can be paused for a time or turned off. "An agent needs you" still reaches the inbox.
- Each person chooses that for a workspace, and it counts on all their devices. "Pause until tomorrow, 8:00" follows the clock of their own device.
- The browser asks for permission only after a click on "Allow notifications". Over plain HTTP, browsers don't show any, and the page says so.
- One event gives one notification, also with several tabs open, and none for what the person is looking at. More than three at once become one with the number. So do more than three results or questions of agents that come one after another, such as in the night. In a browser, that one goes as soon as the first of them is settled.
- Right before showing one, the page asks the server again. So nothing appears from a channel the person has lost, or after they signed out. In a browser, a notification goes when its item is read or done. The desktop app takes them all away together, once nothing is unread or the person loses a channel. It shows at most five in a minute. About a minute later, one more says how many of the others still wait, and leads to the inbox.
- "Show the message in notifications" can be switched off. Then they say only "New message in Workngn", or how many new things there are.

## 6. Tickets

**Projects (F3.1)**
- A project has a name, a home channel and a prefix of 2 to 6 letters from A to Z, unique in the workspace. The prefix can't change once a ticket exists.
- While the project's home channel is archived, you can only read its tickets and labels. Its tickets don't appear in **My work**.

**Tickets (F3.2)**

| Field | Rule |
|---|---|
| Number | Given in order within the project and never reused |
| Title | Required, up to 200 characters |
| Description | Optional, up to 10,000 characters, same formatting as messages |
| Status | Backlog, Todo, In progress, In review, Done or Cancelled |
| Priority | None, Low, Medium, High or Urgent |
| Assignee | One person or one agent, or nobody |
| Labels | Any number |

- **Somebody who left** the workspace, or the private channel of a project: their open tickets stay assigned to them, so everyone sees who had the work. The ticket, the list, the board and the filter say "(left)" after the name, until somebody else gets the ticket or the person comes back. An archived agent keeps its open tickets in the same way, with "(archived)" after its name.
- A ticket can move between any two statuses unless that would start a second run while one is still working or paused.
- Tickets are cancelled, not deleted.
- If two people edit the same title or description, the second is warned and shown both versions. The same goes for the name and prefix of a project, and the names of a channel and the workspace.

**The ticket's thread (F3.3, F3.4)**
- **Create ticket** links the ticket and thread both ways and suggests the first line without formatting as the title. It drops leading mentions unless nothing else remains.
- Archived channels are left out. A public thread can join any public project. A private thread can only join a project whose home is that channel. The page selects the only project at home there, or the only choice if none is at home there.
- The thread stays where it is and becomes the ticket's thread. Tickets made this way start in **Todo**.
- A ticket created from the board gets a new thread in the project's home channel, and starts in the column where it was created.
- A thread can have only one ticket. Direct messages can't become tickets, because that could expose private messages.
- Anyone who can see the thread's channel can see the ticket, unless the project's home channel has become private and they aren't in it. Everyone else can't see it on the board, in search or as a link.

**Board and list (F3.5, F3.6, F3.7)**
- The board has one column for each status. Cards move by dragging or by keyboard, and the order is shared by everyone.
- "Create ticket" above the board starts a ticket in Todo, and "Add" does so in any column. On a phone, which shows one column, the board opens on one with tickets in it, work before what is over.
- A project opens as the board or the list, whichever the person chose last in this browser. A saved address shows what it names.
- The board and list share filters for status, assignee, priority and label. Filters are part of the page address, so they can be shared. On the board, the columns take the place of the filter for the status.
- Choose several labels to find tickets with any of them. You can also find tickets that nobody has.
- The list starts with the newest ticket. It can also start with the oldest, or with the highest priority. The address keeps that too.
- Done and Cancelled show the last 14 days unless expanded.
- From a ticket, go to the previous or next one in the filtered list or board column.
- Change priority in the list and labels too in **My work**. Unless an agent has the ticket, you can also change its status or give it to a person.
- A label has a name of up to 30 characters and a color, and belongs to one project. Everyone who can see the project can add, change and delete its labels unless its home channel is archived. The history of a ticket keeps the name that a label had at the time. Deleting a label leaves a line on every ticket that had it.

**History and links (F3.8, F3.9, F3.10)**
- The ticket's history shows who changed what and when. Nobody can edit it. Moving a ticket within the same column leaves no entry in the history. For a description, the history says only that it changed. The old text isn't kept, so a password pasted by mistake can be removed.
- A ticket can have sub-tickets one level deep, and can block, be blocked by or relate to others. Blocking links that would form a loop are refused.
- Find a ticket to link by number or words. For a new sub-ticket, you can use those words as its title, right on its parent's page.
- Anyone who sees both tickets can link them if both projects are open and the same people see both. They can remove the link from either open project. A sub-ticket belongs to the same project as its parent.
- If one of them becomes private later, people who can't see it don't find it on the other one or in its history. If it blocks theirs, it says "Blocked by: A ticket you can't see", without a number or a title, and that someone in the project can help. Otherwise nobody would understand why nothing moves.
- A link can be refused because of a ticket that the person can't see, for example if it would close a loop. The answer never names one.
- Blocked tickets are marked on the board, in the list and on their own page, until every ticket that blocks them is done or cancelled. An agent won't start one until it's unblocked.
- Writing `APP-12` in a message shows a live card to people with access, and plain text to others.

**Finding work (F3.11, F3.12)**
- **My work** lists runs waiting for you above your open tickets. Tickets assigned to you come in order of status, then priority. In progress and In review come first, then Todo, then Backlog.
- For runs you started, questions come first, then runs that ended without a result, then runs that wait to start, then results for review. Each run says why it waits or ended, when, and how long it worked. They stay until someone answers, accepts, moves the ticket or takes it over. Approvals wait for the computer's owner instead. Within each group, higher priority comes first, then the longest wait.
- If you lose use of the agent, only runs without a result stay, while the ticket is still in progress with that agent.
- Search covers ticket numbers, titles and descriptions. Tickets stand above messages. `APP-12` and `app12` both put that ticket first. "Written by" is who created the ticket.
- Whoever is given a ticket finds that in their inbox, unless they took it themselves. If it's taken back or given to someone else, the item goes. Once the ticket is done or cancelled, whoever did that, the item is done too.
- Reopening a ticket clears the creator's inbox item about someone else finishing or cancelling it.

## 7. Agents

**Connecting a computer (F4.1, F4.2)**
- Install the runner, then enter the short code it shows. The code works once and expires after 10 minutes. Check the person and workspace on the computer and type yes there. Closing the runner takes the computer offline.
- Before connecting, the person is told that run logs, which can include source code, are sent to the server.
- The computer shows as online, offline or disconnected.
- Resetting a password also disconnects all of the person's computers. Each needs a new code afterwards.
- The coding tool's sign-in stays on the computer and is never sent to the server. The accepted sign-in methods depend on each AI company's terms.

**Creating an agent (F4.3)**
- An agent has a name of up to 80 characters, a computer, a coding tool, a model and up to 10,000 characters of standing instructions. Its sign shows its first letter, and it always carries an **Agent** label. It has no picture.
- It belongs to the person who created it, who can move it to another of their own computers.
- Everyone in the workspace can read its instructions and see who may use it.
- An agent and its computer each work on one run at a time, and can take other work while a run needs someone. Runs ready to resume come first, then new work. Each group goes in order of arrival, whatever the ticket's priority. A waiting run says why.
- Find agents by their name or their owner's. You can show only yours, those you can use or those that need a computer. An agent's page shows its owner what is still missing.
- You can choose a default agent. It comes first when you give an unassigned ticket to an agent.
- An archived agent takes no new work, and its history stays. Its owner can restore it.

**Who may use it (F4.4)**
- At first, only the computer's owner. They can add named people, and remove them at any time.
- Someone who is added can use the agent in every folder approved on its computer, for projects that both people can see.
- Only people who may use an agent can assign it to a ticket, also in Backlog.
- "Using" means starting, stopping, steering and answering runs. Approving risky actions stays with the computer's owner.
- An agent can work on a ticket only if both the person starting it and the computer's owner can see that ticket.

**Approved folders (F4.5)**
- The computer's owner links a project to a Git folder and approves it there, in the app or with a command. Until then, runs wait. The page can only take an approval away.
- Approval warns that the project's own scripts and settings may run on the computer.

**Starting a run (F4.6)**
- A run joins the queue when a ticket is in **Todo** and assigned to an agent, whichever happens last.
- The person whose action starts it must be allowed to use the agent. Otherwise the change is refused with an explanation.
- Assigning an agent to a **Backlog** ticket only prepares it. Nothing runs.
- Anyone who may use the agent can press **Stop**. Queued and paused runs end at once, but only a queued run sends its ticket to Backlog. A working run ends when the computer stops the agent.
- Before you start a run, you see the agent, the time and cost limits and whose computer it will use, if known. Without your yes, nothing starts and the ticket stays as it was. If those details change before you say yes, you see the question again.
- If the ticket has a result that nobody has accepted, the question says that the agent starts without it, and where it stays.
- If the agent has no connected computer yet, its owner can choose one after you say yes. The run waits for that choice. Nobody needs to approve it again.
- If the ticket is blocked, the question says by which tickets. After the yes, the run waits, and the ticket says why. It starts by itself once nothing open blocks the ticket any more. A run that already works goes on if somebody blocks its ticket.

**States of a run**

| State | Meaning | Ticket status |
|---|---|---|
| Waiting | Work hasn't begun, for example because the agent is busy, the computer is offline or the ticket is blocked | Todo |
| Waiting | A paused run needs someone else or waits to resume | In progress |
| Working | The agent is running | In progress |
| Needs you | You can answer the question or decide about the request | In progress |
| Finished | A result is ready to review | In review |
| Failed | It couldn't finish, and the reason is shown | In progress, marked "Needs attention" |
| Stopped | Someone pressed Stop before work began | Backlog |
| Stopped | The project or agent was archived before work began | Todo |
| Stopped | Work stopped after it began, for example at a limit | In progress, marked "Needs attention" if the same agent still has it |
| Interrupted | The runner stops work after 4 minutes without the server. The server marks the run interrupted after 6 minutes without word from the runner, or if the runner crashes. | In progress, marked "Needs attention" |

- If moving a ticket stops a run, the ticket keeps the status you chose.
- Failed, stopped and interrupted runs never restart by themselves. For a ticket still in progress, **Retry** moves the ticket back to Todo, which starts a new run with a new copy. **Continue** goes on with the earlier work (F5.5).
- When a project's home channel is archived, its waiting runs end, and working ones are asked to stop. Their work is saved first.
- A queued run ends as soon as its ticket leaves Todo.
- The page asks before you stop a run by changing the assignee or moving the ticket to Backlog, In review, Done or Cancelled. Moving a queued run's ticket to In progress also stops it. If another run starts meanwhile, the page asks again. This holds on the board, on the ticket and for suggestions.

**Working copy (F4.7)**
- Each new attempt starts on its own Git branch and in its own folder. A follow-up uses the earlier branch and can reuse its folder. The person's own files are never touched.
- The agent never pushes or merges.
- After 7 days in Done or Cancelled, the computer removes the folder between runs if all the ticket's runs have ended. The branch is kept. A folder with work that is on no branch, or with files that a person changed there, stays. `workngn-runner copies` lists all folders and how much room they use, and with `--remove` it removes one. It asks before work goes that is on no branch.
- The ticket names the branch. It warns about changed files that Git would start by itself, and says which files aren't on the branch. If the work couldn't be saved, it says on which computer it still is.

**What the agent receives (F4.8, F4.10)**
- Its standing instructions, the ticket, up to 40,000 characters of the thread and linked tickets that everyone who can see this ticket can see too. The first message and the newest replies that fit go along. Files in the thread aren't sent yet.
- The project's own rules: for Claude Code the file `CLAUDE.md` in the project's top folder, or `AGENTS.md` if there is none. The computer reads it as people committed it before the first run of the ticket, never from the open folder, and follows no link. At most 40,000 characters are sent, and known kinds of secrets are hidden. Like the ticket, it can't change our rules, permissions or limits. If the rules can't be read or saved, the log says the agent went without them.
- Of linked tickets, it gets the title and the description. Descriptions stop after 20,000 characters together, and at most 50 tickets are sent. If a linked ticket changes, or not everyone here can see it any more, its text goes away here too.
- The ticket shows exactly what was sent.
- Later edits and replies aren't sent unless someone steers the agent. If the title, description or agreed computer changes before work begins, the run waits. To use the change, stop the run and move the ticket to Todo again. A follow-up also waits if all chosen comments changed or disappeared.
- If the original of a text is changed or deleted later, it isn't shown in "What the agent received" any more, because it could be a password. The page says that something was there, and whether it was changed or deleted.
- Changing an agent's instructions leaves the copies in earlier runs as they were. The agent's owner can delete those copies from all earlier runs in one step, also of an archived agent, for example because of a password. Each run then says who did it and when, and shows everything else as before. It isn't possible while a run of the agent waits, works or needs someone. What the AI service and the agent's computer already got can't be taken back. What the agent wrote itself, such as its log or its summary, and backups can still repeat it.

**Limits (F4.9, F4.13)**
- By default, an agent can read and change files in its working copy and run the commands the owner has allowed. Anything else needs approval or is refused.
- A run stops after 60 minutes of work or an estimated US$10, whichever comes first. The daily limit for all runs on a computer is US$50. A run starts only if the computer's per-run limit fits in what's left for the day. So new runs can wait even before you reach the daily limit. The computer's owner can change all three on the computer, up to 240 minutes, US$50 for a run and US$200 a day. The question before a start shows the limits for one run. If the cost stays unknown, the full allowance counts for that day.
- Stopping keeps the work done so far.

**Following along (F4.11, F4.12, F4.14)**
- The log holds up to 10 MB per run. The ticket shows each step live: messages, files changed, commands and their output. Known secret formats are hidden, but this can't catch everything.
- Once work begins, Workngn posts a line in the thread at the start, when the agent needs someone and when the run ends. It stays silent if the thread's channel is archived or some readers can't see the project. Comments by the agent itself are marked separately.
- A short connection loss doesn't affect the run, and missing log entries are filled in afterwards.
- The log and the text that was sent are deleted 90 days after the run. Its summary, state, time, cost and branch stay.

## 8. Reviewing and steering

**The result (F5.1, F5.2, F5.10)**
- A summary of what changed, what was tested and its outcome, and anything uncertain. The agent's own words stand apart from what the log shows, such as its last commands and whether they failed. If it ran no command, the page says that nothing was tested. It also says if files changed after the last command.
- Changed files can be viewed side by side or inline, by everyone who can see the ticket. This is off until the computer's owner switches on **Show changes** for the project, on the computer itself. Until then, people see only the names of the files and the number of lines.
- Known kinds of keys are hidden, and each hidden place is marked. Files that usually hold keys show only their names. This can't catch everything, and the page says so.
- Mark files as read and go to the next unread file. The browser remembers which you read and where you were, until you sign out.
- The changed lines are on the server for 90 days after the run, at most 5 MB for a run and 200 KB for a file. The list shows up to 500 files and says how many are missing. The computer's owner and workspace owners can delete them earlier. The branch stays on the computer.
- Runs show working time and, once over, estimated cost or “cost unknown”. The ticket totals runs that worked and ended, giving a lower bound if only some costs are known.

**Deciding (F5.3, F5.4, F5.5)**
- The way to the changed lines stands first, above the summary. The log is open while the agent works and closes when it ends, unless the person has opened or closed it themselves.
- Anyone who can see the ticket can read the result and comment. Accepting or sending back needs permission to use the agent.
- You can edit or remove your own comments before they go to the agent. A run can have up to 200 comments, with at most 10,000 characters each and 40,000 in all.
- **Accept result** moves the ticket to **Done** and says that nothing was merged. If files changed, it names the branch and lets you copy commands to merge it or push it for a pull request. If the computer belongs to someone else, they get an inbox item about those files.
- On a ticket in review you can accept the last finished result if it was saved, even if later attempts ended without a result.
- With **Send back to** the agent, you can leave out individual comments, including comments on lines of code. You must send the agent at least one comment. It continues on the same branch and remembers its earlier work. If the memory is gone, it starts a new one with its earlier summary. If the branch is gone or the agent moved to another computer, the agent can only start from the beginning: with **Retry**, or after a finished run by moving the ticket to Todo.
- After a failed, stopped or interrupted run, **Continue with** the agent resumes saved work on the same computer without a comment.

**Questions (F5.6)**
- The agent can ask a question in the thread. A reply from someone allowed to use the agent, chosen as the answer, continues the run. An ordinary reply never does. Someone who may use the agent can also choose the reply of a person who may not.
- While this run waits, the computer can take other work or be switched off. The answer continues the same run on the same branch once the computer is online.
- Waiting for an answer doesn't count towards the time limit. All parts of a run together stay within its limits for time and cost. If the computer's owner has lowered a limit meanwhile, the earlier parts count against the new one too. If nothing is left, the run stops, and the page says which limit it reached. After 24 hours without an answer, the run stops and can be continued later.
- An answer never permits anything. The page says so, and warns against writing passwords.
- Questions and approval requests share a limit of 10 per run. A question can offer up to four answers.

**Approvals (F5.7)**
- A request shows the exact command and marks the agent's reason as its own words. Only the computer's owner can allow it once, allow it for this run or refuse it. Workspace owners have no extra rights here. If files changed, the request shows how many and links to saved changes.
- **Allow once** is a step of its own: the agent runs that command one time, can't change files itself meanwhile, and then goes on with its work. **Allow for this run** ends with the run and doesn't count for a follow-up.
- Only the computer's owner gets the request in their inbox, because only they can decide. It leaves there after a decision or when the time is over. With no answer after 30 minutes, it's refused and the agent is told. If a yes reaches the computer more than 24 hours after the request, it counts as a no.
- This is off until the computer's owner switches on **Approve on the page** for the project, on the computer itself. Until then, a command that isn't permitted is simply refused. Switching it off also ends what was allowed for a run.
- People must see all that would run. The command must fit on one line of up to 200 bytes. That means fewer characters in some languages. It can't include signs that join commands or stand for others. If it doesn't fit, nobody is asked, and the agent is told why.
- A yes is always a button. Text in a ticket, a thread or an answer never counts as one.
- A yes opens one command, inside the same protections. It never opens a folder, keys, pushing or a higher limit. Whether it may open a website isn't decided yet, so it doesn't.

**Steering (F5.8)**
- With coding tools that support it (section 9), **Send to** followed by the agent's name sends a thread message while the agent works or waits for an answer. Ordinary replies never reach a working agent by themselves.
- The message shows whether the agent has it. If the agent had already finished, it can be sent back with the result.

**Asking an agent in chat (F5.9)**
- These plans are on hold until it's decided whether an answer may quote code that will stay in the channel.
- Mentioning an agent in a channel gets an answer in a thread, if the person may use it.
- It can read the approved folder of the channel's project, but can't change files or run commands. To make changes, create a ticket.
- It gets the thread and the files that Git knows in that project, and nothing else: no other channel, no ticket and no memory. So it never knows more than the person who asked, or the channel, may see. The computer's owner must be able to see the channel too.
- The computer's owner switches this on for each project, on the computer itself. An answer takes at most 5 minutes and US$1, and all answers of a day at most US$10.

## 9. AI integrations

AI is used in two separate ways:

| | Coding agents | Built-in AI help |
|---|---|---|
| **What it does** | Works on tickets | Drafts tickets and writes summaries |
| **Runs on** | A connected computer | The server |
| **Uses** | A coding tool and an API key of the computer's owner | An AI service and a workspace key, if the service needs one |
| **Who pays** | The computer's owner, through that key | The workspace, through its key |

The two never share keys. The key for a coding tool stays on the computer and goes only to its AI company. Everything outside these two uses works with no AI connected.

**Coding tools (F6.1, F6.2, F6.3, F6.4)**
- **Version 0.1 starts only Claude Code,** and only on a Mac that has no Workngn of its own. More coding tools come later.
- Each computer shows which tools it found. Once a version can start one, it also shows the tool's version, and whether it is ready, has no key yet or is too old.
- With Claude Code, an agent works on a ticket, shows a log, asks questions, can be stopped, goes on after a review and hands over a result. It can use skills. The workspace's tools and connected tools aren't switched on in 0.1.
- For Claude Code, being signed in on the computer isn't enough. It needs an API key.
- Once there are more, an agent's coding tool can be changed. Its next run then starts a new session with the ticket's history, not the old tool's memory.

**Model and effort (F6.5)**
- "Tool's default" is the initial choice. For Claude Code, its short names are in the list, and the agent's owner can type a full name.
- A thinking level can be chosen too.
- For a single run, whoever starts it can choose another thinking level and another model from the list. A full name is only there if it is the agent's own. A run records the model it used, as soon as the tool says it.
- If a model is no longer available, the run fails with a clear reason. It never switches silently.

**Agent secrets (F6.6)**
- **Not in the first version.** No computer can use a secret yet, so the page doesn't offer them. The rest of this part says how it will be.
- The computer's owner can give an agent named secrets, such as `NPM_TOKEN`, each for one website. Only runs that this owner starts get them.
- Secrets are encrypted, can be replaced but never viewed again, and are sent only to that agent's computer during a run.
- Their exact values are hidden in logs and messages. The person adding one is warned that the agent itself can read it.

**Connected tools, or MCP (F6.7)**
- MCP is a common standard for giving AI agents access to other software, such as Figma, Sentry or a database.
- A workspace owner adds a shared tool once, with a key or by signing in to it in the browser. Both are stored like agent secrets.
- In the desktop app, the person signs in with their own browser, and the app finishes it.
- After a sign-in, agents use that person's account at the tool, for everybody in the workspace. The page says so before.
- A new tool is assigned to no agent. The computer's owner chooses which of their agents get it.
- Each tool action can be allowed, need approval or be blocked. Actions start as needing approval.
- They work only on tickets that everyone in the workspace can see.
- Tools already set up on the computer aren't used unless its owner turns them on.
- Every tool action appears in the run log. A removed tool is gone for new runs. Runs that already use it keep it until they end, unless the owner chooses to end that access too.

**Skills (F6.8)**
- A skill is a reusable set of instructions, with optional files, such as "how we write database changes".
- Skills can be written here or imported from a folder or a GitHub address. Imported scripts are shown for review before the skill can be used.
- One skill can be given to many agents. The computer's owner decides which skills their agents use.
- Each edit makes a new version. Runs record the version they used, and earlier versions can be restored.
- If a skill changes, agents keep the old version until the computer's owner accepts the new one.
- Skills already in a project's own folder still work.

**Workspace tools for agents (F6.9)**
- They're off until the agent's owner turns on "Let it use the workspace".
- An agent can search messages and tickets, read threads and tickets, comment on its ticket, create tickets and suggest changes to other tickets.
- It can reach only what both the person who started the run and everyone who can see the ticket can access. This stops private information leaking into a public thread.
- For each run it can look things up 100 times, post 5 comments, create 10 tickets and suggest 10 changes. A person accepts or refuses each suggestion.
- Tickets it creates start in Backlog, are marked as created by an agent, and belong to the project of its ticket.
- It can't invite people, change permissions, start other agents, or accept its own work.

**AI services (F6.10)**
- Anthropic, OpenAI, Google, or any service that accepts the OpenAI format, including one running on your own server. An address on the private network works only if the server's administrator has listed it.
- An owner adds a key, tests it, and chooses a service and model for drafts and for summaries, each on its own. A service in the OpenAI format may need no key. A key from Google must belong to a paid account.
- Keys are encrypted, can be replaced but never viewed again, and are never sent to browsers or connected computers.
- If a service fails, the person sees the reason and can retry. It never switches to another company without being told to.

**Draft a ticket (F6.11)**
- **Draft with AI**, next to **Create ticket**, suggests a title, description, priority and labels from the thread.
- A draft leaves a title that you wrote yourself alone. If the thread changed since, the form says so.
- Nothing is created until a person confirms.

**Summaries (F6.12)**
- Available in channels with AI help, for a thread with at least one reply and for at least five new messages in a channel. Only the person who asked sees the result.
- A summary says when it is out of date. Deleting a message it used clears it.
- Summaries are labelled as AI-written and may be wrong. Each point links back to its sources.

**Usage and limits (F6.13)**
- Owners see what built-in help used: requests, tokens and estimated cost by person, service and model. In a second list, they see what agents used: finished runs, time and estimated cost by agent, person, coding tool and model. Members see their own.
- You can go back to earlier months.
- Built-in help has a monthly limit, at first an estimated US$50. A request that could go over the limit isn't sent. Owners are told at 80% or earlier if there's already too little left for another request.
- Costs are estimates. The AI company's bill is the real figure.

**Data settings (F6.14)**
- All built-in help is off until an owner connects a service and turns it on. Each kind can be turned off separately.
- What is sent: the text of the thread or the new messages, and the names of their writers and of attached files, never what is in a file. For a draft, also the names of the project's labels. The settings page names the company that receives it.
- Direct messages are never sent. Private channels are left out unless an owner allows them for the workspace and someone in the channel then turns AI help on there. Everyone in that channel is told.

## 10. Desktop app

- **Systems (F7.1, F7.2, F7.9):** macOS, Windows and Linux, with everything the web version has. The first version has no app for Windows. Agents can't work on Windows yet, so a computer with it can't be connected either.
- **Server (F7.3):** to join a team, paste an invite link or enter the server's address. The app remembers it.
- On a Mac, "Use it on this computer" starts a server for one person. The app stops it when you quit. You can save a backup with messages, tickets and uploaded files while you work. Before opening a backup or updating the database, Workngn saves what you have now.
- **Window:** it opens where you left it, with the same size, and filling the screen if it did. If that screen is gone, it opens on one that is there. Some Linux desktops (Wayland) don't let an app choose its place, so only the size comes back.
- **Built-in runner (F7.4):** choose "Connect this computer" and confirm in the app's own window, with the same warning as above. You don't need to type a code.
- **Folders (F7.11):** the owner approves a folder in the app's own window, with the same rules as above. They also choose there what agents may do in each project, with the same choices and warnings as in the terminal, and the limits of time and money for this computer.
- **Setup check (F7.5):** shows whether Git and Claude Code are there and whether there is a key, with a fix for each problem.
- **Notifications (F7.6):** follow section 5. Clicking one opens the exact message, ticket or question. The app shows them itself, so the browser is never asked. The number on its icon is the one of the inbox. Windows shows only a dot, and not every Linux desktop shows a number. Whoever loses a channel or signs out loses all notifications on the screen at once.
- **Background (F7.7):** closing the window keeps runs going, and an icon shows their status. Quitting during a run asks first.
  - Some Linux desktops have no place for such an icon. There, the first closing asks whether Workngn should keep running, and says that opening it again brings the window back. Where even that can't work, closing the window quits the app.
- **Shortcuts (F7.8):** ? opens a window with the shortcuts, and so does "Keyboard shortcuts" in the menu of one's own account. The [guide](guides/keyboard.md) has every key. Links to the workspace can open in the app.
  - G then I leads to the inbox, G then M to "My work", and / to the search. Alt+Shift+Down and Alt+Shift+Up go to the next and the previous conversation with something unread, and into its box to write in. Escape marks the open one as read, if nothing is written and no window, panel or list was open.
  - C makes a ticket in the open project. In an open ticket, A, S and P lead to the assignee, the status and the priority, L opens the labels, and I takes the ticket. They do what the buttons do, with the same rights and questions.
  - Letters follow the character that was typed, so they also work on a French or German keyboard. They do nothing while somebody writes or picks a word, while a window or a list is open, or with Cmd, Ctrl or Alt.
  - The window can switch off single keys on this device, Escape for reading too. The hints on buttons then don't name them any more.
  - Cmd+K on a Mac, iPhone or iPad and Ctrl+K elsewhere jump to any channel, person, project or ticket.
  - "Jump to…" works on every page, in the browser and in the app. The button at the top of the menu opens the same window, also on a phone. On a Mac it is only Cmd+K, because Ctrl+K deletes the rest of a line there.
  - Before anyone types, it shows up to 8 places used last, without the open one. The browser keeps only their IDs, and signing out forgets them.
  - It finds names by any part of a word, without accents, and tickets like the search does. A ticket's number, such as APP-12, comes first. It only finds what the person can see.
  - Choosing a person opens the conversation with them. The others see it after its first message, as always.
  - It also leads to the person's other workspaces.
  - The desktop app also lets you choose a shortcut to bring its window to the front.
  - Escape closes it. The text and the cursor are where they were.
- **Updates (F7.10):** downloaded in the background and installed when you choose "Restart to update", never during a run.
  - The app takes only a newer version that our own key has signed. It looks once a day, or an hour after a try that failed, and a switch turns that off.
  - Where it can't replace itself, for example on Linux, it links to the new version.

## 11. Running your own server

- **Install (F8.3):** one Docker Compose file. Unless the server allows open sign-up, the first person opens the link that the server prints, or types its setup code, and everyone after that needs an invite link to sign up. The first account has no special rights. Whoever creates a workspace owns it.
- **Backup and upgrade (F8.4):** documented commands to back up, restore and upgrade.
- **Export (F8.7):** an owner can export public channels, also archived ones, their tickets, and members of now and before as JSON, plus the files. Private channels and direct messages are left out, and the export says so.
- **Privacy:** the server sends no usage data to us.
- **Accessibility and speed (F8.6):** all main tasks work by keyboard and screen reader. Pages stay quick with 100,000 messages and 10,000 tickets.

Phase 0 and features F8.1, F8.2, F8.5 and F8.8 to F8.10 are project work rather than product behaviour, so they appear only in the roadmap.

## 12. Later features

These are named, not yet specified. Each gets exact behaviour here before we build it.

| Area | Features | Phase |
|---|---|---|
| Code hosting | GitHub, pull requests from accepted work, test results on tickets, GitLab | 9 |
| More AI connections | More coding tools such as Cursor and GitHub Copilot, runners on Linux servers, and access to the workspace from outside AI apps | 9 |
| Planning | Custom fields and workflows, estimates, sprints, epics, timeline, saved views, reports | 10 |
| Automation | Schedules, rules, agents reviewing agents, agent teams, agent budgets, suggested labels, assignees and duplicates, search by meaning | 11 |
| Moving in | Public API, Jira, Linear and Slack imports, Slack connection, guests | 12 |
| Paid extras | Company sign-in, audit log, retention rules, organization-wide agent rules | 13 |

## 13. Not planned

- Voice and video calls
- Documents or a wiki
- Our own AI model or code editor
- Agents that merge or publish code without a person's agreement
- Tracking how individual people work, beyond the ticket reports in phase 10 and AI usage
