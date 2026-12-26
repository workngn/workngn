# Roadmap

What comes in which order, and why. The [features document](features.md) gives the exact behaviour behind each ID.

**Where we are:** chat and tickets, phases 1 to 3, work. Much of phases 4 to 8 is built, but agents can't work with a real coding tool yet, and there is no release. The [features](https://workngn.ai/features/) on the website say what works today. We don't promise dates.

## How to read this

- **ID** is permanent. Issues and pull requests use it.
- **Needs** lists the features that must exist first. A feature also assumes that earlier phases are finished.
- **Size** counts reviewable changes, each about 400 lines: **S** is 1, **M** is 2 or 3, **L** is 4 to 6. These are first guesses, corrected when each phase is designed.
- Phases 0 to 8 are the first version, with Claude Code as the only coding tool. F6.2 and F6.3 come after it. Phases 9 to 13 are direction, not commitment, and real use should reorder them.

## The phases

| Phase | What you can do at the end |
|---|---|
| 0. Proof and groundwork | Trust that Go can control Claude Code reliably, and change the code safely |
| 1. Foundation | Sign in, invite someone, and talk in a live channel |
| 2. Conversation | Use it as the team's daily chat |
| 3. Tickets | Turn a conversation into tracked work |
| 4. Agent runs | Assign a ticket to Claude Code and watch it work |
| 5. Review and steering | Review, redirect and accept an agent's work |
| 6. AI integrations | Choose the coding tool, model and tools for each agent, and get AI help in chat and tickets |
| 7. Desktop | Install one app that does everything |
| 8. Public release | Let strangers install it and contribute |
| 9. Code hosting and more agents | Go from ticket to pull request, and use more coding tools |
| 10. Planning | Run sprints, custom workflows and roadmaps |
| 11. Automation | Have agents work on schedules and in teams |
| 12. Moving in | Bring over Slack, Jira and Linear data |
| 13. Paid extras | Sell what larger organizations need |

### Why this order

- **The riskiest question goes first.** Phase 0 tests agent control before anything depends on it.
- **Chat comes before tickets**, because tickets are created from threads and report back to them.
- **Tickets come before agents**, because a ticket is what an agent is assigned.
- **Running comes before reviewing.** Phase 4 proves a run finishes reliably. Phase 5 makes the result useful.
- **AI integrations come after one tool works end to end.** The shared connection is designed from real experience with Claude Code, then proven with two more tools.
- **Desktop comes after the runner works from the command line**, so the app only has to package something proven.
- **Planning comes after release.** Sprints are worth building only once people track real work here.

---

## Phase 0: Proof and groundwork

**Goal:** remove the biggest unknown, then set up a codebase that is easy to keep healthy.

| ID | Feature | Done when | Needs | Size |
|---|---|---|---|---|
| F0.1 | Agent test (throwaway) | A small Go program starts the `claude` command, streams its progress, sends it a message while it works, answers a permission request, stops it cleanly, resumes it and collects its changes. We write down what we learned and delete the code | none | S |
| F0.2 | Decision notes | One-page notes exist for Go, Postgres, the desktop app, the license, the API description format and how the runner controls coding tools | F0.1 | S |
| F0.3 | Repository layout | Server, runner, interface and shared API description each have a clear place, and one command starts everything | F0.2 | M |
| F0.4 | Automatic checks | Every change is formatted, checked and tested before it can be merged | F0.3 | S |
| F0.5 | Database changes | Database structure changes are numbered, repeatable and tested on an empty database | F0.3 | S |
| F0.6 | Shared API types | Every request, response and live update is described once. That description generates the Go and TypeScript types, and a mismatch fails the checks | F0.3, F0.4 | M |
| F0.7 | Architecture page | One page explains the parts and how a request travels through them | F0.3 | S |

**Finished when:** a person can explain the layout, and a deliberately broken change is rejected automatically.

**Stop and rethink if:** F0.1 can't stop, resume and track Claude Code reliably from Go.

**Status:** finished on 2026-12-24. The [architecture page](architecture.md) explains the main path.

**What we learned:**

- Go can control Claude Code reliably. No single option keeps a person's own plugins and accounts out of a run. Five together do, and every run needs them.
- If our runner is killed, Claude Code carries on alone. The runner must save what it started, and clean up after a restart.
- [Note 0001](decisions/0001-controlling-coding-tools.md) lists what phases 4 and 5 must do because of this.

---

## Phase 1: Foundation

**Goal:** two people in one workspace, talking live.

| ID | Feature | Done when | Needs | Size |
|---|---|---|---|---|
| F1.1 | Accounts | A person can sign up, sign in and sign out. Passwords are safely hashed, and repeated attempts are slowed down | F0.5, F0.6 | M |
| F1.2 | Workspaces | A person can create a workspace and switch between several | F1.1 | S |
| F1.3 | Roles and access check | Owner and member roles exist. One shared check guards every request, with tests that try to cross workspaces | F1.2 | M |
| F1.4 | Invitations | An owner creates an invite link that expires and can be cancelled | F1.3 | S |
| F1.5 | App frame | Sidebar, main area and side panel work with a keyboard, in light and dark | F1.1 | M |
| F1.6 | Channels | Members can create, rename, join, leave and archive public channels | F1.3, F1.5 | M |
| F1.7 | Messages | Members can send, edit and delete messages, and scroll back through history | F1.6 | M |
| F1.8 | Live updates | New messages appear without refreshing. After a lost connection, missed messages arrive once and in order | F1.7 | L |
| F1.9 | Members page | Owners can see members, change roles and remove people. Removal ends access immediately | F1.4, F1.8 | S |
| F1.10 | Account recovery | A forgotten password can be reset by email, or by an administrator's command where email isn't set up | F1.1 | S |

**Finished when:** two people on two computers hold a conversation, one loses connection, and nothing is lost or repeated.

**Main risk:** F1.8. Every later live feature relies on it.

---

## Phase 2: Conversation

**Goal:** good enough to replace the team's daily chat.

| ID | Feature | Done when | Needs | Size |
|---|---|---|---|---|
| F2.1 | Threads | A reply opens a thread in the side panel, and the channel shows its reply count | F1.8 | M |
| F2.2 | Formatting | Messages support bold, lists, links, quotes and code blocks, with unsafe content removed | F1.7 | M |
| F2.3 | Mentions | Typing `@` suggests people, and mentioned people are notified | F1.9, F2.2, F2.7 | M |
| F2.4 | Unread state | Channels and threads show what's unread, and it matches across devices | F2.1 | M |
| F2.5 | Inbox | Mentions and replies are gathered in one list that can be cleared | F2.3, F2.4 | M |
| F2.6 | Direct messages | People can message one person or a small group privately | F2.4 | M |
| F2.7 | Private channels | Only invited members can see that the channel exists or read it | F2.4 | M |
| F2.8 | Reactions | People can add and remove emoji reactions | F1.8 | S |
| F2.9 | Files and images | Files can be attached, previewed and downloaded only by people with access, with a size limit | F2.7 | L |
| F2.10 | Search | Messages can be searched by text, person and channel, and private results never leak | F2.6, F2.7 | M |
| F2.11 | Notification choices | People can mute channels and choose all messages, mentions only or nothing | F2.5 | S |

**Finished when:** we use it for all project conversation for a week without going back to another tool.

---

## Phase 3: Tickets

**Goal:** a conversation becomes tracked work without copying anything.

**Order:** most of it can start when threads are on `main`, before phase 2 is finished.

| ID | Feature | Done when | Needs | Size |
|---|---|---|---|---|
| F3.1 | Projects | A project has a name, a ticket prefix such as `APP`, and a home channel | F2.7 | S |
| F3.2 | Tickets | A ticket has a number, title, description, status, priority and assignee. Numbers never repeat | F3.1, F2.2 | L |
| F3.3 | Ticket thread | Every ticket has one thread, visible from the ticket and from the channel | F3.2, F2.1 | M |
| F3.4 | Ticket from a thread | One action turns a thread into a ticket and links both ways. Access follows the channel | F3.3 | M |
| F3.5 | Board | Tickets move between status columns by dragging or by keyboard, live for everyone | F3.2 | L |
| F3.6 | List and filters | Tickets can be filtered by status, person, label and priority, and sorted | F3.2 | M |
| F3.7 | Labels | Projects have colored labels that can be used as filters | F3.6 | S |
| F3.8 | History | A ticket shows who changed what and when | F3.2 | M |
| F3.9 | Links between tickets | A ticket can have sub-tickets, and can block or relate to another | F3.8 | M |
| F3.10 | Ticket links in chat | Writing `APP-12` shows a live card with its title and status | F3.4 | S |
| F3.11 | My work | One page shows everything assigned to me | F3.6 | S |
| F3.12 | Tickets in search and inbox | Search finds tickets, and assignments reach the inbox | F3.8, F2.5, F2.10 | M |

**Finished when:** the rest of this roadmap lives here as tickets, and a thread becomes an assigned ticket in under 10 seconds.

---

## Phase 4: Agent runs

**Goal:** Claude Code takes a ticket, works safely on a person's own computer, and reports back.

**Order:** F4.2 needs only phase 1, so it is built beside phase 2.

| ID | Feature | Done when | Needs | Size |
|---|---|---|---|---|
| F4.1 | Confirm the terms | Anthropic has confirmed how a person's own Claude Code sign-in may be used, or we use API keys only | F0.1 | S |
| F4.2 | Connect a computer | The runner is a single Go program that pairs with a short code. The computer shows as online or offline and can be disconnected | F1.3, F1.8 | L |
| F4.3 | Agents as members | An agent has a name, sign, instructions and computer, and is clearly labelled as an agent | F4.2, F3.2 | M |
| F4.4 | Who may use an agent | Only the computer's owner can start its agents, until they share them with named people | F4.3 | M |
| F4.5 | Approved folders | The owner links a project to a folder on the computer and approves it before any run. Other folders are refused | F4.2, F3.1 | M |
| F4.6 | Run queue | A ticket in Todo that is assigned to an agent creates one run. It is claimed exactly once, waits while the computer is offline, and has a clear set of states | F4.4, F4.5 | L |
| F4.7 | Separate working copy | Each run gets its own Git branch and worktree, cleaned up safely afterwards | F4.6 | M |
| F4.8 | Claude Code adapter | The runner starts Claude Code, turns its output into our own events, and handles exit, failure and missing sign-in | F4.1, F4.7 | L |
| F4.9 | Permission limits | Runs begin with limited tools. Disallowed actions are refused and logged. Sandboxing is assessed and its result written down | F4.8 | M |
| F4.10 | Task context | The agent receives the ticket, its thread and the project instructions, and people can see exactly what was sent | F4.8, F3.3 | M |
| F4.11 | Live run log | The ticket shows each step as it happens, and the full log afterwards | F4.8 | L |
| F4.12 | Thread updates | The agent posts when it starts, needs help, fails or finishes, and nothing more | F4.11 | S |
| F4.13 | Stop and limits | Anyone allowed to start a run can stop it. Time and cost limits end it cleanly | F4.8 | M |
| F4.14 | Recovery | After a crash, restart or lost connection, a run resumes reporting or is marked interrupted. It never runs twice | F4.11, F4.13 | L |

**Finished when:** ten real tickets run in a row with no lost, stuck or repeated run, including one where we unplug the network and one where we kill the runner.

**Settled:** the runner reads a project's own `CLAUDE.md` from the commit and adds it to the task (F4.10), because our protections make Claude Code ignore it.

**Main risks:** the terms in F4.1, reliability in F4.14, and hostile text in tickets reaching an agent that can run commands (F4.5 and F4.9).

---

## Phase 5: Review and steering

**Goal:** people stay in control of what the agent produces.

| ID | Feature | Done when | Needs | Size |
|---|---|---|---|---|
| F5.1 | Result summary | A finished run shows what changed, what was tested and what is uncertain | F4.12 | S |
| F5.2 | Change viewer | Changed files can be read side by side or inline, including large changes | F4.7 | L |
| F5.3 | Accept or send back | Accepting keeps the branch for a person to merge. Sending back needs a comment and starts a follow-up run | F5.1, F5.2 | M |
| F5.4 | Comments on lines | Comments on particular lines are collected and sent back together | F5.3 | M |
| F5.5 | Follow-up runs | A follow-up continues the earlier session and branch, with the new comments | F5.3, F4.14 | M |
| F5.6 | Ask a person | An agent can pause with a question, and an answer in the thread continues the run | F5.5 | L |
| F5.7 | Approve an action | A risky action can be approved or refused from the ticket, with a time limit that refuses by default | F4.9, F5.6 | L |
| F5.8 | Steer a running agent | A message can be added to a run while it is working | F5.6 | M |
| F5.9 | Mention an agent | Mentioning an agent in a channel gets an answer in the thread, without a ticket or code changes | F4.10, F2.3 | M |
| F5.10 | Cost and time | Each run and ticket shows its duration and estimated cost, labelled as an estimate | F4.13 | S |

**Settled:** Claude Code never waits for an answer (F5.7). It ends, and the answer starts it again.

**Finished when:** a feature of this product goes from conversation to merged code, with at least one round of feedback, without opening a terminal except to merge.

---

## Phase 6: AI integrations

**Goal:** no lock-in to one AI company, agents that can use the team's tools, and AI help inside chat and tickets.

**Order:** the built-in help (F6.10 to F6.14) doesn't need agents. It starts when threads are on `main`.

| ID | Feature | Done when | Needs | Size |
|---|---|---|---|---|
| F6.1 | Common agent connection | Claude Code runs through one shared interface that states what each coding tool supports. One set of tests applies to every tool | F5.7, F5.8 | L |
| F6.2 | OpenAI Codex | An agent can use Codex for a full run, review and follow-up | F6.1 | M |
| F6.3 | OpenCode | An agent can use OpenCode, which also opens the way to other AI companies' models and local ones | F6.1 | M |
| F6.4 | Tool detection | Each computer lists its supported coding tools, their versions and whether they're ready | F6.2, F6.3 | S |
| F6.5 | Model and effort | Each agent has a model and, where supported, a thinking level, which can be changed for one run | F6.4 | M |
| F6.6 | Agent secrets | Keys an agent needs are stored encrypted, never shown again, and hidden in logs | F4.9 | M |
| F6.7 | Connected tools (MCP) | Owners add shared tools once, and each agent gets only those assigned to it | F6.1, F6.6 | L |
| F6.8 | Skills | Reusable instructions can be written, imported, versioned and given to several agents | F6.1 | M |
| F6.9 | Workspace tools for agents | Agents can search, comment, create tickets and suggest changes to others, only where the person who started them could | F6.1, F5.9, F3.12 | L |
| F6.10 | AI services | Owners can connect Anthropic, OpenAI, Google or a compatible service for built-in AI help | F1.3 | L |
| F6.11 | Draft a ticket | AI drafts a ticket from a thread, and a person edits it before it's created | F6.10, F3.4 | S |
| F6.12 | Summaries | AI summarizes a thread or unread messages, with links to its sources | F6.10, F2.1; F2.7 for private channels | M |
| F6.13 | AI usage and limits | Owners see use by agent, tool and service, and can cap spending on built-in help | F6.10, F5.10 | M |
| F6.14 | AI data settings | Owners choose which AI help is on and whether private channels may use it. The switches come with the first summary, before any text is sent | F6.10; F2.7 for private channels | S |

**Finished when:** the same ticket can be completed by Claude Code, Codex and OpenCode without changing anything but the agent, and the product still works fully with every AI service disconnected.

**Main risks:** coding tools change often, so F6.1 needs tests that notice. Connected tools and skills also give hostile text more ways to cause harm.

---

## Phase 7: Desktop

**Goal:** one download that contains everything.

| ID | Feature | Done when | Needs | Size |
|---|---|---|---|---|
| F7.1 | Try Tauri | A small app shows our real interface correctly on macOS, Windows and Linux, and its size and memory are measured. The choice is in [note 0007](decisions/0007-tauri.md) | F4.2 | S |
| F7.2 | App shell | The web interface runs in a window that is isolated from the operating system | F7.1 | M |
| F7.3 | Choose a server | The app connects to any self-hosted server and remembers it | F7.2 | S |
| F7.4 | Built-in runner | The app includes, starts, watches and stops the runner. Pairing takes one click, and the computer stays online with the window closed | F7.3 | M |
| F7.5 | Setup check | The app reports whether Git and a supported coding tool are installed and signed in, and how to fix problems | F7.4, F6.4 | M |
| F7.6 | Notifications | System notifications follow the person's choices and open the right place | F7.2, F2.11 | M |
| F7.7 | Background running | Closing the window keeps the agent working, with a menu bar or tray icon showing status | F7.11 | M |
| F7.8 | Shortcuts and links | A quick switcher, a global shortcut and links that open the app all work | F7.2 | M |
| F7.9 | Installers | Signed installers exist for macOS and Windows, and packages for Linux | F7.5, F7.7 | L |
| F7.10 | Updates | The app updates itself safely and never interrupts a run | F7.9 | M |
| F7.11 | Runs in the app | The app shows active runs, asks before quitting stops one, and lets the owner approve a folder in its own window | F7.4, F4.14 | M |

**Finished when:** someone new goes from download to a completed agent run in 10 minutes without help.

---

## Phase 8: Public release

**Goal:** strangers can install it and trust it. Contributing code comes later, with the agreement.

| ID | Feature | Done when | Needs | Size |
|---|---|---|---|---|
| F8.1 | Name and brand | The name is checked for conflicts and contains no other company's brand | F7.9 | S |
| F8.2 | License and contributor agreement | The license is in place. The agreement comes after 0.1, and code from outside waits for it | F8.1 | S |
| F8.3 | Self-hosting | One Docker Compose file starts a working server, with secure defaults | F1.10, F2.9 | M |
| F8.4 | Backup and upgrade | Backup, restore and upgrade are documented and tested on real data | F8.3 | M |
| F8.5 | Security review | Our own reviews are done, serious problems are fixed, and there is a private way to report issues. An independent review isn't part of 0.1 | F8.3, F5.7 | L |
| F8.6 | Accessibility and speed | Main tasks work by keyboard and screen reader, and stay quick with 100,000 messages and 10,000 tickets | F3.12, F5.4 | M |
| F8.7 | Data export | An owner can export public channels, their tickets and members in an open format, without private conversations | F3.9, F5.10 | M |
| F8.8 | Documentation | Install, first run, security and architecture guides are tested by someone new | F8.4, F8.7 | M |
| F8.9 | Contributor guide | A newcomer can set up the project and find their way. Submitting a change waits for the agreement | F8.2, F0.7 | S |
| F8.10 | Release process | Version 0.1 is published from an automatic, repeatable process with release notes | F8.5, F8.6, F8.8, F8.9 | M |

**Finished when:** five people outside the project install it and complete an agent run from the documentation alone.

---

# After the first version

These phases are less detailed on purpose. Each gets the same detail as above when it is next.

## Phase 9: Code hosting and more agents

| ID | Feature | Needs | Size |
|---|---|---|---|
| F9.1 | Connect GitHub, with access limited to chosen repositories | F8.10 | L |
| F9.2 | Accepting work can open a pull request | F9.1, F5.3 | M |
| F9.3 | Pull request and test status appear on the ticket, and merging closes it | F9.2 | M |
| F9.4 | Failed tests and review comments can start a follow-up run | F9.3, F5.5 | M |
| F9.5 | More coding tools, by demand: Cursor, GitHub Copilot and others | F6.1 | L |
| F9.6 | Runner as a service on Linux servers | F4.14 | M |
| F9.7 | GitLab | F9.3 | L |
| F9.8 | Workspace access for outside AI apps, such as Claude or ChatGPT (our own MCP server) | F6.9 | L |

## Phase 10: Planning

| ID | Feature | Needs | Size |
|---|---|---|---|
| F10.1 | Custom fields | F3.6 | L |
| F10.2 | Custom statuses and workflows for each project | F3.5 | L |
| F10.3 | Estimates and ordered backlog | F10.1 | M |
| F10.4 | Sprints with start, finish and carry-over | F10.3 | L |
| F10.5 | Larger goals (epics) and milestones | F3.9 | M |
| F10.6 | Timeline and roadmap view | F10.5 | L |
| F10.7 | Saved and shared views | F10.1 | M |
| F10.8 | Reports: progress, speed, and people's and agents' work | F10.4 | L |

## Phase 11: Automation

| ID | Feature | Needs | Size |
|---|---|---|---|
| F11.1 | Scheduled runs | F4.14 | M |
| F11.2 | Rules, such as "when a ticket reaches Todo, assign this agent" | F10.2, F11.1 | L |
| F11.3 | Agent review: one agent checks another's work before a person does | F5.3, F6.1 | M |
| F11.4 | Agent teams, where a lead splits work into sub-tickets for approval | F11.3, F3.9 | L |
| F11.5 | Budgets for each agent, project and month | F6.13 | M |
| F11.6 | Suggestions for duplicate tickets, labels and assignees | F6.10 | M |
| F11.7 | Search by meaning, and answers with sources | F6.10, F2.10 | L |

## Phase 12: Moving in

| ID | Feature | Needs | Size |
|---|---|---|---|
| F12.1 | Public API, access tokens and outgoing webhooks | F8.10 | L |
| F12.2 | Import from Jira | F10.2, F10.5 | L |
| F12.3 | Import from Linear | F10.4 | M |
| F12.4 | Import a Slack export | F2.9 | L |
| F12.5 | Two-way Slack connection, for teams not ready to switch | F12.1 | L |
| F12.6 | Guest access limited to chosen channels and projects | F2.7, F3.1 | M |
| F12.7 | Mobile-friendly web app | F8.6 | L |

## Phase 13: Paid extras

| ID | Feature | Needs | Size |
|---|---|---|---|
| F13.1 | Separate commercial package that the core never depends on | F8.2 | M |
| F13.2 | Company sign-in (SSO) and automatic user management | F13.1 | L |
| F13.3 | Audit log and export | F13.1 | L |
| F13.4 | Data retention rules | F13.3 | M |
| F13.5 | Organization-wide agent rules and limits | F13.1, F11.5 | L |

Basic security, export and self-hosting always stay in the free core.

---

## How we work through it

Each phase is cut into small pieces, and each piece goes [from an issue to `main`](how-we-work.md#from-an-idea-to-main). At the end, we run the phase's "Finished when" test for real and write down here what we learned. A new idea goes into a later phase, unless the current phase can't finish without it.
