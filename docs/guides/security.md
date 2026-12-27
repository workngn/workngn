---

title: Security and privacy
summary: What the server stores, who sees what, and what an agent may do on a computer.
group: server
order: 5
---

Workngn runs on your own server. The server sends no usage data to us or to anyone.

## What the server stores

- **Accounts:** names, up to 20 former names, email addresses, password hashes and the browsers that are signed in. The database never stores the passwords themselves.
- **What people write:** messages, threads, reactions, tickets with their history, and uploaded files.
- **The workspace:** its members, invite links, channels and projects.
- **Tries to sign in:** separate counts by email and network address (a /64 for IPv6). An hour without tries resets the count. Hourly cleanup removes old counts.
- **Agents:** their names and instructions, skills with their versions, the logs and changed lines of their runs, and the connected computers with the last part of each approved folder's path.
- **Keys of AI services and connected tools** that an owner connected. They are encrypted with a key that only the server has.

The person who runs the server can read its database and files. Choose that person as you would for your team's email.

## What the browser remembers

Signing out removes what Workngn stored about you in that browser: the places you used last, your searches, which notifications you have seen, messages, comments and answers you haven't sent, and ticket drafts. The same happens when another person signs in, or when your session ends in another way, such as on another device. Other open tabs do the same as soon as they hear of it, so an offline tab does it once it's connected again. If you lose a workspace, everything stored about that one goes.

- **Sign-in.** A cookie keeps you signed in for about 30 days after your last use. "Sign out" removes it.
- **Unsent messages, message drafts, unsaved message edits and the names of waiting files** survive a reload in the same tab. So do **new tickets, tickets started from a thread and unsaved changes to tickets**, and **comments on an agent's result, changes to them and answers to an agent**. Closing the tab clears them. Other unsent text, such as changes to agent settings, stays in the open tab's memory.
- **Unsent text when you're signed out.** If you sign out in that tab, Workngn asks first and then deletes it. If you sign out in another tab, or your session ends in another way, nothing unsent stays stored. The open tab says who was signed in and keeps the text in its memory until you close or reload it. It only shows the text if you sign in again.
- **Files.** The server tells the browser not to keep the files, messages and tickets that you open. A file you downloaded is yours to delete.
- **What stays** says nothing about you: light or dark, keyboard shortcut preferences, how you like to see changes in code, and the parts of the page itself.

Three things are out of our hands:

- **The browser's history** keeps the addresses and titles of the pages you opened. A title can have the name of a channel, a ticket or an agent, for example. Your searches and the names of people in direct messages aren't in them.
- **A tab or window with an open file** stays open when you sign out.
- **What you let the browser save,** such as your email address or password, stays until you delete it there.

**On a shared computer, use a private window, and close all private windows when you finish.** Then the history goes too.

## Who sees what

- **Public channels:** everyone in the workspace.
- **Private channels and direct messages:** only the people in them. Owners of the workspace get no exception, and neither does anyone through search, the inbox, a copied link or a file's address.
- **Something private that you can't see looks the same as something that doesn't exist.** The page never says "you may not see this". In both cases, it says that you can ask whoever sent you the link.
- **Projects and tickets:** everyone who sees the project's home channel. A ticket from a thread also needs its thread's channel.
- **Files:** whoever can see the message that a file belongs to, at that moment.
- **Workspaces** on the same server share storage space. Membership in one gives you no access to files in another.

## What goes to an AI company

Even before an owner turns on AI help, choosing and testing a model contacts the AI company. Testing a service, for example with "Test Anthropic", asks the company for a list of models. "Ask this model" asks the model to reply with "OK". These requests send no conversations.

An owner can turn on summaries and ticket drafts separately. Each may use another company. "AI help" in the menu shows everyone which ones are on and which company gets the text, and a message in #general tells everyone when an owner turns one on or off.

Only then can someone ask to send conversation text. Long conversations may be cut short. Notices are left out.

| When someone asks for     | What goes to the company                                                                                                                   |
| ------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------ |
| A summary of a thread     | The text of the thread, and the names of its writers and of attached files                                                                 |
| A summary of new messages | The text of the new messages in one channel, and the names of their writers and of attached files. No replies that only their threads show |
| A draft of a ticket       | The text of the thread, the names of its writers and of attached files, and the names of the project's labels                              |

- **Direct messages are never sent.** No setting changes that.
- **Private channels are left out** until an owner allows them for the workspace and someone in the channel then turns AI help on there. After that, the company gets the same as in the table when someone in the channel asks. Everyone in the channel is told, sees which company gets the text, and can turn it off. Owners who aren't in the channel don't learn that it uses AI help.
- **Never what is in a file,** only its name.
- **How long the company keeps the text** depends on the company. The page says what we know about it when an owner connects one.

The coding tool also sends what an agent reads to its AI company. With Kimi, which comes in a later version, that is Moonshot AI, and what you send may be used to improve and train its services. [The runner](/docs/runner/) says more.

Removing someone from a workspace ends their access at once. It also disconnects their computers. What they wrote stays under their name.

## Signing in

- A password has at least 12 characters and at most 1,024 bytes.
- Your password is never saved. The database only holds a hash of it, made with Argon2id and a random salt of its own, so whoever steals the database can't read it and guessing is slow.
- After several wrong passwords, the next tries are slowed down. That also counts where you change your password or email address.
- Only the newest password reset link works. You can use it once, within 1 hour. A new password from such a link signs out every device and disconnects the person's computers. They need a new code then, and their folders have to be approved again.
- **A forgotten password on your own computer:** if the Workngn app runs your server, choose "Forgot Your Password…" in the app's menu. It opens your account, or lets you choose a new password. So whoever can use your account on this computer can open your Workngn too. Lock your screen when you leave.
- **Changing your password:** open the menu with your name and choose "Change email or password". You need your current password. You stay signed in there and are signed out everywhere else. A reset link that is still open stops working. Your computers stay connected. If somebody else knew your password, look at "Computers" in each workspace and disconnect what you don't know.
- **Changing your email address:** in the same place, also with your current password. You stay signed in everywhere, and with the change a reset link that is still open stops working.
  - **If the server can send email,** it sends a link to the new address. The new address counts only after you have opened the link and pressed the button there, signed in to your account. The link works once, for 1 hour. It ends earlier if you ask for another address, give it up or get a new password. The old address gets a message about the change. After 5 messages from one account or to one address you have to wait. If somebody else has the address, only whoever opens the link finds out.
  - **If the server can't send email,** the new address counts at once, so check it for typing mistakes. An address that you can't use is refused without a reason, and after 5 tries you have to wait.
- Nobody can change these for somebody else, not even an owner of the workspace.
- With open sign-up (`OPEN_SIGN_UP=true`), anyone can create an account without an invitation or a setup code. Otherwise, the first person needs the link or the setup code from the server's log, and everyone after that needs an invite link from an owner.

If a reset link fails, use the newest one or [ask for another](/docs/commands/).

## Uploaded files

Nothing that people upload runs in the page. Only PNG, JPEG, GIF and WebP pictures appear in the page. PDFs open in a separate tab. Other files, including HEIC and AVIF pictures and web pages, can only be downloaded.

## What an agent may do on a computer

So far, agents work with Claude Code on a Mac that has no Workngn of its own. These rules hold there:

- **The computer belongs to a person, and that person decides.** They connect it in the Mac app or with a code that works once for 10 minutes. Owners of the workspace get no right to use someone else's computer.
- **An agent is nobody.** It has no account and no role, so it can't open the workspace as a person could.
- **Only coding tools that they connected.** On a new computer, that's none. Before the yes, they read which AI company gets what an agent reads, and what a run can cost.
- **Only approved folders.** The computer's owner approves each project folder in the Mac app or with a command on the computer itself. The page can only take an approval away. Folders that hold keys, such as `~/.ssh`, and the home folder are always refused.
- **Never in your own files.** Each run works in its own copy of the folder, on its own Git branch. A run that goes on with earlier work keeps that copy and branch. Workngn never pushes or merges the work, and Git's data isn't in the copy while the agent works. Agents can't use connected tools yet. Later, such a tool can do more outside the copy, as far as its settings allow.
- **Its owner reads each skill first.** The agent gets a changed skill only after another yes.
- **No command without permission.** A command that the computer's rules don't permit is refused. The owner of the computer can choose to be asked instead, and then nobody else can say yes, not even an owner of the workspace.
- **A yes before every start.** The person sees which agent, on whose computer, for how many minutes at most, and at about what cost it stops. If the agent's computer or the ticket's text changes before the start, the run waits for a new yes. An answer to an agent's question only lets the same run go on, with what is left of its time and money.
- **Limits.** Without a change, a run stops after 60 minutes or an estimated US$10, and all runs on a computer together at an estimated US$50 a day. The computer's owner can change this on the computer, up to 240 minutes, US$50 for a run and US$200 a day. The computer counts this itself. What a request costs is known only afterwards, so a run can go a little past that limit.
- **Beside a Workngn on the same Mac,** no agent works yet. Later, Claude Code and its commands will work in a closed area there. The messages there stay closed to them. [Workngn on your own computer](/docs/own-computer/) says what this area holds and what it doesn't.
- **The key for the coding tool stays on the computer,** in the Mac's Keychain. Other programs that you start could read it there. Agents need one, and every run costs money on it. It's sent only to the AI company, never to your server. We haven't tried yet with the real Claude Code whether an agent's command is kept from reading it in the Keychain. So use a key of its own for agents, with a spending limit.

What does leave the computer: the log of a run, which can include source code, goes to your server, so that people can follow along. So does the project's `CLAUDE.md` or `AGENTS.md`, and the changed lines if the owner of the computer allows it. Everyone who can see the ticket can read them. Known forms of keys are hidden, but that can't catch everything.

## What isn't there yet

- The server doesn't offer `https` itself. Put a program in front of it, as in [Https and settings](/docs/settings/).
- Signing in through your company's own sign-in, an audit log and rules for how long things are kept. They are planned for later, as paid extras.
