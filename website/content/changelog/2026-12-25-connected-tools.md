---

title: Connect the tools that your team uses
labels: New
summary: Owners connect other software and say what agents may do with it. You turn it on for each of your agents. Agents can't work yet.
order: 53
notes: **Connect the tools that your team uses.** Owners connect other software and say what agents may do with it. You turn it on for each of your agents.
---

Agents can't work on real tickets yet. When they can, they will also use other software, such as Sentry or Figma. You can prepare that now:

- **Connect a tool** by its address. Owners of a workspace do that, in the workspace settings. The tool has to speak MCP, a common language between AI agents and other software. The key is stored encrypted, stays on the server, and nobody can see it again.
- **Set a level for each action:** allowed, needs approval or blocked. Everything starts as "needs approval". If the tool changes an action, it needs approval again.
- **Turn it on for an agent.** A new tool belongs to no agent. You do this on the page of your own agent, and you can be stricter there than the owners.
- **Allow one call at a time.** If an action needs approval, the run pauses. The owner of the computer sees the tool, the action and every field, and has 30 minutes to allow it once or refuse it. After a yes, exactly that call is made, once.
- **See every call.** The ticket shows what the agent wanted from the tool, how it ended, and who allowed it.

**A program on your own computer** can be a tool too, if it speaks MCP and needs no key. You add it in the terminal with `workbench-runner tools add`, which shows you everything first and asks. Such a program works with all your rights, so only your own agents can get it, and only in runs that you start. If the program changes, it's off until you say yes again.

Neither kind works for tickets in private channels, because their text could go to another company.
