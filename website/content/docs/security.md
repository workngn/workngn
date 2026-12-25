---

title: Security and privacy
summary: What the server stores, who sees what, and what an agent may do on a computer.
group: server
order: 5
---

Workngn runs on your own server. The server sends no usage data to us or to anyone.

## What the server stores

- **Accounts:** names, email addresses, passwords, and the browsers that are signed in.
- **What people write:** messages, threads, reactions, tickets with their history, and uploaded files.
- **The workspace:** its members, invite links, channels and projects.
- **Agents:** their names and instructions, and the connected computers with the last part of each approved folder's path.
- **Keys of AI services** that an owner connected. They are encrypted with a key that only the server has.

The person who runs the server can read its database and files. Choose that person as you would for your team's email.

## What the browser remembers

**On a shared computer, use a private window and close all private windows when you finish.** Signing out leaves some things behind.

- **Sign-in.** A cookie keeps you signed in for 30 days after your last use. Choosing "Sign out" removes the cookie and clears your drafts from that tab's memory.
- **Local storage.** Workngn keeps the IDs of your last 20 places per workspace until you sign out. Your theme and your preferred view of code changes stay until you change them or clear site data. Up to 200 inbox item IDs also stay until newer ones replace them or you clear site data. They keep tabs from showing the same notification twice.
- **Cache.** Signing out leaves the browser's cache alone. It can reuse the site's scripts, styles, fonts and pictures for a year. It can keep the page and attachments you open until it clears them, but must check with the server before using them again. Workngn tells the browser not to cache messages or tickets and uses no service worker.
- **History.** The browser's history keeps the address and title of each page you opened, also after you sign out. A title can hold the name of a channel, project or person, or the title of a ticket. What you searched for isn't in the address. It stays with the tab until you close it.

## Who sees what

- **Public channels:** everyone in the workspace.
- **Private channels and direct messages:** only the people in them. Owners of the workspace get no exception, and neither does anyone through search, the inbox, a copied link or a file's address.
- **Something private that you can't see looks the same as something that doesn't exist.** The page never says "you may not see this".
- **Projects and tickets:** everyone who sees the project's home channel. A ticket from a thread also needs its thread's channel.
- **Files:** whoever can see the message that a file belongs to, at that moment.
- **Workspaces share nothing** with each other.

## What goes to an AI company

Nothing, until an owner of the workspace connects an AI service and turns on a kind of AI help. There are two kinds, summaries and ticket drafts. Each has its own switch and may use another company. "AI help" in the menu shows everyone which ones are on and which company gets the text, and a message in #general tells everyone when an owner turns one on.

Even then, text is only sent when a person asks for it:

| When someone asks for     | What goes to the company                                                                                                                   |
| ------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------ |
| A summary of a thread     | The text of the thread, and the names of its writers and of attached files                                                                 |
| A summary of new messages | The text of the new messages in one channel, and the names of their writers and of attached files. No replies that only their threads show |
| A draft of a ticket       | The text of the thread, the names of its writers and of attached files, and the names of the project's labels                              |

- **Direct messages are never sent.** No setting changes that.
- **Private channels are left out** until an owner allows them for the workspace and someone in the channel then turns AI help on there. After that, the company gets the same as in the table when someone in the channel asks. Everyone in the channel is told, sees which company gets the text, and can turn it off. Owners who aren't in the channel don't learn that it uses AI help.
- **Never what is in a file,** only its name.
- **How long the company keeps the text** depends on the company. The page says what we know about it when an owner connects one.

Once agents can work, the coding tool will also send what an agent reads to its AI company.

Removing someone from a workspace ends their access at once. It also disconnects their computers. What they wrote stays under their name.

## Signing in

- A password has at least 12 characters.
- Your password is never saved. The database only holds a hash of it, made with Argon2id and a random salt of its own, so whoever steals the database can't read it and guessing is slow.
- After several wrong passwords, the next tries are slowed down.
- A reset link works once and for 1 hour. A new password signs out every device and disconnects the person's computers.
- A new person needs an invite link from an owner, or the setup code for the very first account.

## Uploaded files

Nothing that people upload runs in the page. Pictures and PDF files may open in the browser. Everything else, web pages included, is only downloaded.

## What an agent may do on a computer

**Agents can't work on tickets yet.** These rules are built for the time when they can:

- **The computer belongs to a person, and that person decides.** They connect it with a short code, which works once and for 10 minutes. Owners of the workspace get no right to use someone else's computer.
- **An agent is nobody.** It has no account and no role, so it can't open the workspace as a person could.
- **Only approved folders.** The computer's owner approves each project folder with a command on the computer itself. The page can only take an approval away. Folders that hold keys, such as `~/.ssh`, and the home folder are always refused.
- **Never in your own files.** Each run works in its own copy of the folder, on its own Git branch. The agent never pushes or merges.
- **Its owner reads each skill first.** The agent gets a changed skill only after another yes.
- **No command without permission.** A command that the computer's rules don't permit is refused. The owner of the computer can choose to be asked instead, and then nobody else can say yes, not even an owner of the workspace.
- **A yes before every start.** The person is asked which agent, on whose computer, and for how long and how much money at most.
- **Limits.** Without a change, a run stops after 60 minutes or an estimated US$10, and all runs on a computer together at an estimated US$50 a day. The computer's owner can change this on the computer, up to 240 minutes, US$50 for a run and US$200 a day. The computer counts this itself.
- **The API key for the coding tool stays on the computer.** Agents need one, and every run costs money on it. It's sent only to the AI company, never to your server.

What does leave the computer: the log of a run, which can include source code, goes to your server, so that people can follow along. So does the project's `CLAUDE.md` or `AGENTS.md`, and the changed lines if the owner of the computer allows it. Everyone who can see the ticket can read them. Known forms of keys are hidden, but that can't catch everything.

## What isn't there yet

- The server doesn't offer `https` itself. Put a program in front of it, as in [Https and settings](/docs/settings/).
- Signing in through your company's own sign-in, an audit log and rules for how long things are kept. They are planned for later, as paid extras.
