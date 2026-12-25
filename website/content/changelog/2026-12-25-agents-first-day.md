---

title: An agent's first day is clearer
labels: Improved
summary: A run says who stopped it, counts all its commands, and new limits show at once.
order: 85

---

We connected a computer, made an agent and gave it a ticket, as somebody who has never had one. Agents can't work with the real Claude Code yet, so a pretend one did the work. This is better now:

- **All commands count.** If an agent asked you something in between, "From the log" only named the commands after your answer. It could say that nothing was tested, although a test had failed before. Now it covers the whole run.
- **Who stopped it.** A stopped run names the person. If only the runner's window was closed, it says that instead of "Somebody stopped it".
- **New limits show at once.** After you change the limits on your computer, the question before the next start names the new ones. Before, it could show the old ones for half a minute. The run itself always kept to the new ones.
- **The runner explains itself.** `workbench-runner help` lists its commands.
- **The guide** says that a project comes before a folder, what happens when the computer sleeps, and why a stopped run counts with its whole cost limit.
