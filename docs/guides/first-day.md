---

title: Your first day
summary: For whoever sets it up. From the first account to the first channel, the first invited person and the first ticket.
group: start
order: 1
---

Working alone on a Mac? [Start on your own computer](/docs/own-computer/) with just your name.

This guide is for the first person on a new team server. If someone else set the server up and sent you a link, read [First steps](/docs/first-steps/) instead.

You need a running server and its address. [Install the server](/docs/install/) says how to start one.

Use a browser updated within the last two years with JavaScript turned on.

## 1. Create the first account

1. Find the link for the first account. The server prints it when it starts, after "Open this link to create the first one". With Docker, `docker compose logs server` shows it. With open sign-up there is no link: use the server's address.
2. Open that link or address. It shows "Create an account". If you opened the server's address and it asks for the "Setup code", use the code below the link in the log.
3. Enter your name, your email address and a password of at least 12 characters. A few random words work well.
4. Choose "Create account".

The link works for one account. If the code fails after a restart, use the newest one in the log.

## 2. Create a workspace

A workspace is the place for one team. The next page welcomes you by name and has "Create a workspace". Enter a name, such as "Acme", and choose "Create workspace". You are its owner. If the server doesn't reply, reload Home and check for the workspace before trying again.

If you see "Invite people", choose "Not now" to invite people in section 4. Or choose "Copy link", save the link and choose "Go on". If you write a sentence there, people read it before they join, and it becomes your first message in `#general`. At an address that only your computer can reach, such as `localhost`, this page doesn't appear.

Then a small made-up example shows what Workngn is for. "Go to # general" leads on.

`#general` is the workspace's first channel. Write a message there, in the field "Message #general". Press Enter to send it, or tap "Send" on a touch screen.

## 3. Create a channel of your own

`#general` is for everyone. Add a channel for each topic or team.

1. Choose "All channels" in the menu, and then "Create channel".
2. Enter a name, such as `app`. Capitals become small letters, and spaces become hyphens.
3. Leave "Who can see it" at "Everyone in the workspace", and choose "Create channel" below.

The new channel opens, and it's in the menu.

## 4. Invite the first person

If you saved a link in section 2, send it now. Otherwise, make one here.

1. Open Workngn at an address your colleague can reach and choose "Members" in the menu.
2. Under "Invite people", choose "Create invite link".
3. Choose "Copy link" now and send it. It's shown only once.

Your colleague opens the link, creates an account and is in the workspace. They don't need a code. A link works for up to 7 days and for as many people as you like. [Run a workspace](/docs/workspace/) says more.

## 5. Create the first ticket

Tickets live in projects, and each project belongs to a channel.

1. Choose "All projects" in the menu, and then "Create project".
2. Enter a name such as "App". Keep the suggested prefix APP or enter your own 2 to 6 letters from A to Z. It can't change once the project has a ticket.
3. Under "Home channel", pick a channel or choose "New channel". For a new one, check the suggested name and choose who can see it. Everyone who sees the channel sees the project. You can't change the home channel later.
4. Choose "Create project" below. The project opens, and it's in the menu.
5. Choose "Create ticket", give it a title, and choose "Create ticket" again. The ticket opens. It's now APP-1.

You can also make a ticket from a thread in a channel. Choose "Create ticket" there, check the project and the title, and choose "Create ticket" again. You can't do this in direct messages.

## Next

- [Chat](/docs/chat/) and [Tickets](/docs/tickets/) for every day.
- [Https and settings](/docs/settings/), before people outside your computer use the server.
- Agents can't work on tickets yet. [Agents](/docs/agents/) says what you can prepare.
