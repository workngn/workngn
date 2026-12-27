---

title: Agents
summary: Connect your computer, prepare an agent and give it a ticket.
group: workspace
order: 6
---

An agent uses a coding tool on a computer that you own. You connect the computer, prepare an agent and give it a ticket. It works in its own copy of the project, and a person decides about the result. [How agents work, and how they stay safe](/agents/) says more.

**So far, agents work on a Mac that has no Workngn of its own.** On Linux, and [beside your own Workngn](/docs/own-computer/), you can prepare them, but a run waits. Agents don't answer questions in channels yet, and they can't use the workspace's search or your own tools yet.

**Begin with a small ticket and a low limit.** We tested the whole way with a program that plays Claude Code, and tried the real one by hand. Nobody has gone the whole way with a real API key yet.

**Already using a coding chat?** Open a ticket and choose **Copy for Claude Code or Codex…**. You can [review the text before copying it](/docs/tickets/) and paste it into your own chat. Workngn does not connect to your subscription or start an agent when you copy. Your provider's limits and charges still apply.

## From no agent to the first result

You need a Mac without a Workngn of its own. It has Claude Code, Git that knows your name and email address, and a Git project with at least one commit. You also need an API key from Anthropic, and each run costs money. Get [Workngn's app](/docs/mac-app/) and open your workspace in it. Or stay in your browser and get [the runner](/docs/runner/).

1. **Start to connect.** Open "Computers" in the menu and choose "Connect a computer". In the app, choose "Connect this computer", and a window asks you. In a browser, run the command and enter its code, as "Connect a computer" below says.
2. **Say yes on the computer.** Check the workspace and your email address. Choose "Connect computer" in the app's window, or type yes in the terminal. The page says that your computer is connected. Leave the app or the terminal open.
3. **Prepare Claude Code.** In the app, open the menu "Workngn", then "This Computer…" and "Check programs". Choose "Add key" and enter your API key. Then choose "Coding tools" and "Connect…" beside Claude Code, and read what it costs and who gets what it reads. The commands for a terminal are under **What a run costs** and **Say yes to Claude Code** below.
4. **Create the project.** Open "All projects" and choose "Create project". Its page opens. Remember the prefix, such as APP.
5. **Approve the folder.** In the app, go back to "This Computer…" and choose "Folders for agents". Choose the folder and "Allow folder". The list shows its path. Without the app, use a second terminal, as **Approve a folder** below says. It answers that the folder is allowed.
6. **Create the agent.** Open "Agents" and choose "Create an agent". Give it a name, such as Sam, and choose your computer. Its page shows your folder under "Approved folders".
7. **Create a ticket.** On the project's page, choose "Create ticket". Take something small, such as a welcome line in README.md. The ticket opens.
8. **Start the agent.** Set the ticket to Todo, choose Sam under "Assignee" and confirm the start. "Work by agents" shows its steps. From here on, it costs money.
9. **Answer it.** The ticket is In progress. If the agent asks something, answer on the ticket.
10. **Look at the result.** The ticket is In review. Choose "Read the changes". To see the changed lines there, and not only the names of the files, turn on **Show changes** in the project's rules before.
11. **Accept it.** Below the changes, choose "Accept result", and again after the question. The ticket is Done. Your project hasn't changed yet, so the page shows a command.
12. **Bring it into your project.** Open the branch that should get the work and run that command. **Merge an accepted result** below helps if Git refuses. Now the new line is in your own README.md.

## If something stops you

| You see | Do this |
| --- | --- |
| "This code no longer works." | Run the command again and enter the new code. |
| "Git isn't installed." | Install Git, then choose "Check again" under "Computers". |
| "We didn't find Claude Code." | Choose "Install Claude Code" beside it, and "Check again" afterwards. |
| "this folder has no .git folder" | Repeat step 5 in the top folder of the main copy. |
| A run waits because your computer is offline. | Open the app, or run the command below it and keep the terminal open. |

## Find an agent

Open "Agents" to see your default agent first, then the others you can use. With ten or more agents, type parts of the agent's name or its owner's name in "Find an agent" and choose "All", "You can use", "Yours" or "Needs a computer". "Show archived agents" includes matches from the archive. Open an agent and choose "See all agents" to come back to the same row.

The agent's name, state and owner are at the top, along with "Edit agent" for the owner. Use "On this page" to jump to "Instructions", "Who may use it", "Approved folders" or another section you can see. Choose "Show all instructions" to read a long set of instructions.

## What a run costs

As a member, open "Agents" and choose "Your use of agents" to see the runs you started, their working time and their estimated cost by month. This works even when AI help is off. Workspace owners can see everyone's totals under "AI help" → "Use by agents".

**A waiting run doesn't use Claude Code.** Running Claude Code through Workngn requires a key from Anthropic, which it calls an API key. Being signed in to Claude Code on your computer, for example with a subscription, isn't enough. The key belongs to the owner of the computer, who pays for its use even when somebody else starts a shared agent.

Save the key once on the Mac where the agent works. In the Mac app, open "This Computer…", then "Check programs", and choose "Add key". Without the app, run `workngn-runner key` in a terminal and type the key there. It stays invisible, and lies in the Mac's Keychain. Other programs that you start could read it there too. `workngn-runner key --delete` removes it from the Mac.

Never write the key into a command, a message or an agent's instructions.

## Say yes to Claude Code

A key alone doesn't let agents start. You also connect Claude Code, once for each computer. First you read which company gets what an agent reads, and what a run can cost.

In the Mac app, open "This Computer…", then "Check programs" and "Coding tools", and choose "Connect…" beside Claude Code. Without the app, run `workngn-runner coding-tools connect claude` in a terminal, and type yes. `workngn-runner coding-tools disconnect claude` takes it back.

## Connect a computer

In the app, the first two steps at the top of this page are enough. In a browser:

1. On your own computer, run the command that the page shows, in a terminal. It starts the program `workngn-runner` and prints a code that works for 10 minutes.
2. Enter the code on the page and choose "Check code". Enter only a code from your own computer, never one that somebody sent you.
3. The page shows the computer's name and system. If it is yours, choose "Connect computer". Check the workspace and your email address in the terminal before you type yes.

If the page shows a command that begins with `workngn-runner-beta` or `workngn-runner-canary`, use that name in all commands of these guides.

Ctrl+C takes the computer offline, and `workngn-runner run` brings it back. You can also disconnect a computer. After that, it needs a new code, and you approve its folders again.

## Prepare an agent

"Create an agent" asks for a name and for:

- **Computer.** One of your own computers. If you move an agent to another one later, a run that waits for an answer stops, because only the old computer has its copy.
- **Coding tool.** You can choose only Claude Code so far. The others say "not available yet".
- **Model and Thinking level.** You can leave both at the tool's defaults.
- **Instructions.** What it should always keep in mind. Everyone in the workspace can read them, so don't write passwords or anything private. Earlier runs keep the text they got, even after you change it.

Choose "Create agent". Its page lists what is missing under "Before this agent can work". You can do everything below without Claude Code.

## Give it a ticket

1. Assign the ticket to the agent. If the ticket is in Backlog, choose "Start agent…" under Status or select Todo. You can cancel the start and keep the ticket in Backlog.
2. Read the question. It says on whose computer the agent works, for how long and how much money at most, and which text it gets. Then choose the button that starts it.
3. Follow the steps on the ticket. You can stop the agent there at any time.
4. When it's done, the ticket goes to In review. Read the changed lines, comment on them and send the work back, or accept it. Nothing counts as done until a person accepts it.

If something is missing, such as the key, your yes to Claude Code or a folder, nothing starts and nothing is paid. The ticket says what to do.

## Who may use it

At first only you can use your agent. On the agent's page, choose a person under "Share with" and then "Share agent". "Stop sharing" takes that back. Their runs with this agent stop then. Everyone can see who may use an agent.

**Do you use one agent most?** Choose "Make it your default" on its page. On a ticket in Todo that nobody has, you can then choose it and confirm the start. If you may use others too, the question before the start offers "Use another agent this time". Only you see your default. If you may no longer use that agent, nothing is suggested.

## Approve a folder

Agents on your computer may work only in copies of folders that you approved. Choose the top folder of the Git project's main copy. It must contain a `.git` directory. A linked worktree has a `.git` file instead, so the runner refuses it. Git must know your name and email address there, as for every commit.

In a terminal:

1. On the computer, open the project's folder in a second terminal window. The runner needs the first one.
2. Type `workngn-runner allow APP .`, where APP is the project's prefix. The page of an agent shows this command too.
3. Read what it asks, and type yes.

For project rules, the runner checks files committed in the project's top folder. It looks for `CLAUDE.md` first, then `AGENTS.md`, and sends at most 40,000 characters. Everyone who can see the ticket can read the text the agent gets.

## While an agent works

If your browser loses its connection, "Work by agents" shows runs as they were at the last contact. This works for tickets among the last 20 places kept in this tab, until you reload.

Keep the computer awake and the runner's window open. The run ends if you close the window, or if the computer sleeps or can't reach the server for about 4 minutes. What the agent has changed until then stays on the computer, and the ticket offers to continue from there.

If the agent asks you something, waiting for your answer doesn't count towards its time limit. After 24 hours without an answer, the run stops, and you can continue it later.

## Choose rules for the project

By default, the rules allow changes in the copy but no test commands. To choose what it may do, type `workngn-runner rules APP --change` on the computer and answer the questions. Press Enter to keep what is shown. It asks which branch a run starts from, what prepares a copy, and which other folders and websites an agent may reach. The command that prepares a copy runs with all your rights. It only runs if you chose a branch, can't ask you anything, and may take at most 10 minutes. It also asks about:

- **Commands** it may run without asking, such as `go test *`. Even without any, it can create, move and remove files in its copy. An allowed command can start other programs.
- **Show changes**, so that people can read the changed lines on the page.
- **Approve on the page**, so that it can ask you for one more command, and you decide in Workngn. Without this, the runner refuses requests for extra commands and tool actions that need approval. After 30 minutes without a decision, the answer is no.

Before you type yes, it says what these rules mean. New rules count when a run starts, or goes on after a question. “Show changes” counts at once, also for a run that works now.

## Read the changes

If **Show changes** is on for the project, choose **Read the changes** on the ticket. Otherwise people see only the names of the files. From five files on, **Files by folder** lets you jump to a file. From 10 on, you can also search by name.

**Preparation** means the command that set up the project changed this file before the agent started. The agent may have edited it too. The totals include both sets of changes. Review the whole file before accepting the result. Older runners and servers do not show this label.

**Mark as read** closes the file. **Mark as unread** opens it again. **Next unread file** goes through the files and starts again at the top if you missed one. You can accept a result without marking any files.

This browser remembers your marks, the open files and your place for each run until you sign out. Nobody else on the team sees your marks.

## Merge an accepted result

**Accept result** shows commands to run in your project. Check the current branch with `git status` and switch to the one that should get the work, for example with `git switch main`. If that branch is open in another folder, find it with `git worktree list` and run the merge there.

If Git says your changes would be overwritten, commit them or set them aside with `git stash push -u` before trying again. After a successful merge, `git stash apply` brings them back and keeps a saved copy even if you have to resolve a conflict.

If the merge stops with a conflict, `git merge --abort` takes you back. You can still merge or push the accepted result even after the runner removes its copy.

## Let it use more

**Agents can't use any of this yet,** but you can prepare it. On the agent's page, "Let it use the workspace" will allow it to search and read public channels and their tickets, comment on its ticket, create others and suggest changes to them. If its ticket and the ticket's thread are in the same private channel, it can read that one too. "Programs on your computer" lists [the programs that you added](/docs/runner/). What it reads goes to its AI company.

**Agent secrets are not in the first version.** No computer can use a secret yet, so the page doesn't offer them.

## Choose the limits

Without a change, a run may work for 60 minutes and cost an estimated US$10, and all runs on the computer together may cost an estimated US$50 a day. To change this, type `workngn-runner rules --change` on the computer. The highest you can choose is 240 minutes, US$50 for a run and US$200 a day. New limits count from the next run on. Before each start, the page names the limits for one run on that computer.

If a run is stopped or cut off, the runner may not know what it cost. Then it counts the whole limit of that run. A new run waits until the next day if there isn't room for its whole limit in what's left today. You can raise the limit if you don't want to wait.

## Give it skills

Use a skill for a task several agents repeat, such as adding tables.
Put a rule for every run of one agent in its instructions.
Put rules for everyone working on one project in its `CLAUDE.md` or `AGENTS.md`.
Keep each rule in one place so you only have to change it once.

A skill is a text that says how your team does something, such as "how we write database changes". You find them under "Skills" in the menu. On the agent's page, choose one under "Give a skill" and then "Read it". You read all of it before the agent gets it. If somebody changes the skill later, the agent keeps the old version until you have read the new one and said yes. Everyone in the workspace can read a skill, so don't write passwords or anything private.

With ten or more skills, type part of a name or of the sentence about when to use it in "Find a skill". You can sort by name or by what changed last. Choose "Show archived skills" to see matches there too. Go back to return to the same row.

Open a skill and choose "See what changed" under a version to compare it with the one before. Use "Compare with" to pick another version. A plus marks added lines and a minus marks removed lines. Open a group of unchanged lines to read more. You can share the address with anyone in the workspace.

## Archive an agent

An agent that you don't need can be archived. Nobody can use it then, until you restore it.
