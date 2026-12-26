# 0001: Controlling coding tools from Go

- **Status:** accepted on 2026-12-24
- **Date:** 2026-12-24
- **Tested with:** Claude Code 2.1.358, Go 1.27.5, one Mac with Apple silicon

## Decision

Go ahead with Go for the runner. It starts Claude Code as a separate program and exchanges one JSON message per line with it.

All five must-pass tests passed: following a run, stopping it, resuming it, continuing after a crash, and collecting its changes. The evidence comes from a throwaway program and 25 short runs. Four of them reported no cost, because they were killed or failed early.

## Results

| Test | Runs | Result |
|---|---|---|
| Follow a run (`stream`) | 1 | Passed. Messages arrived in order, and the fixed project's test passed |
| Stop (`stop`) | 3 | Passed 3 of 3. Everything ended within 0.3 seconds |
| Resume (`resume`) | 6 | Passed 3 of 3 pairs. It remembered a random word each time |
| Continue after a forced kill (`crash`) | 3 | Passed. One run showed what a kill leaves behind; two showed that the session continues |
| Collect changes (`changes`) | 1 | Passed. Edited, new and deleted files were collected, and the original folder was untouched |
| Message during a run (`steer`) | 1 | Passed. It was handled in the same run, after the current command ended |
| Approve and refuse (`allow`, `deny`) | 2 | Passed. Both answers were respected, and the refusal reason reached the agent |
| Keep out plugins and project scripts (`trust`) | 5 | Passed with the five protections below. No single option was enough |
| Our own program killed (`orphan`) | 1 | Claude Code carried on without us and finished its work |
| Signed out (`signed-out`) | 1 | Clear error, no waiting, no cost |
| Very long line (`long-line`) | 1 | Passed. A line of 150,963 characters arrived whole |

Two tests differed from the plan. The long line came from reading a 71 KB file, not from printing a 200 KB one. Killing our own program was tested with one short job only.

## Message formats

Samples are shortened, and IDs are replaced.

What we send:

```json
{"type":"user","message":{"role":"user","content":"Fix the bug in add.go"},"parent_tool_use_id":null}
```

What we receive, in this order:

```json
{"type":"system","subtype":"init","session_id":"<id>","tools":["Bash","Read"],"mcp_servers":[],"plugins":[],"skills":[]}
{"type":"assistant","message":{"content":[{"type":"tool_use","id":"<tool id>","name":"Bash","input":{"command":"go test ./..."}}]}}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"<tool id>","content":"ok"}]}}
{"type":"result","subtype":"success","is_error":false,"session_id":"<id>","num_turns":5,"total_cost_usd":0.13,"result":"Fixed."}
```

Other message types also appear, such as `rate_limit_event`. The runner must ignore types it doesn't know.

An approval request, and our two possible answers:

```json
{"tool_name":"Bash","input":{"command":"touch deny.txt","description":"Create an empty file"},"tool_use_id":"<tool id>"}
{"behavior":"allow"}
{"behavior":"deny","message":"The owner refused."}
```

The answer is returned as one text block, without `structuredContent`.

## Protections for every run

| Option | What it does |
|---|---|
| `--setting-sources ""` | Loads no settings files, neither the person's nor the project's. Account plugins stay out too |
| `--strict-mcp-config` | Connects only the tool servers we name |
| `--settings '{"disableAllHooks": true}'` | Runs no startup scripts |
| `--disable-slash-commands` | Loads no skills |
| `--tools "Bash,Read,Edit,Write"` | Limits which built-in tools exist |

They were tested together, so we don't know which one blocked what. In normal mode without `--strict-mcp-config`, a run was connected to the person's own accounts at other services. None of them was used.

`--safe-mode` isn't suitable, because it also switches off the approval tool.

## Surprises

**Reading results**
- `subtype` can be `success` when the run failed. Check `is_error` first.
- A stopped run exits with code 0. Read its `result` message, not only the exit code.
- A killed run sends no `result` at all.
- Go's `bufio.Scanner` refuses lines over 64 KB with its normal settings. Use `bufio.Reader`.

**Processes**
- Claude Code puts each command in its own process group. Signalling Claude Code's group doesn't reach those commands, so the plan's approach was wrong.
- After a forced kill, a running command carries on without a parent.

**Permissions**
- Commands that only read, such as `cat`, ran without asking us. So did the Read tool on a file inside the project.
- When one command was refused, the agent looked for another way to reach the same goal. Rules must cover outcomes, not only commands.

**Work and cost**
- A separate copy starts from the last commit, so uncommitted work isn't in it.
- The project's `CLAUDE.md` is ignored under these protections.
- A resumed run's cost probably includes the earlier part. The same short answer was reported as US$0.133 after a polite stop, and US$0.008 after a kill that recorded no cost. This wasn't tested on its own.

## What phase 4 must do

1. Start every run with the five protections. Compare the `init` message with what we asked for, and stop the run if anything extra is loaded.
2. Save the session ID, process number and start time to disk as soon as they are known.
3. Stop politely with SIGINT first. Force only if that fails, then stop everything on the saved list of processes.
4. Keep that list current during the run. Match both number and start time, because numbers are reused.
5. After a restart, stop leftovers before accepting work. Mark the run interrupted, collect its changes, and let a person choose what happens next.
6. Work out a run's state from the `result` message, `is_error` and the exit code together.
7. Read lines without the 64 KB limit, but set a generous limit of our own.
8. Match tool results to requests by ID, because several tools can run at once.
9. Give each run its own Git worktree and branch. Warn the owner about uncommitted work.
10. Recognise `authentication_failed` and say that Claude Code is signed out on that computer.
11. Repeat these tests automatically for each Claude Code version we support.

For phase 5: show that a sent message is waiting (F5.8), and count only the added cost of a follow-up (F5.10).

## Limits

- These were short runs on one Mac with one version. Linux and Windows are untested.
- The protections don't lock an agent in. `Bash` can still reach the internet and files outside the project. Real isolation needs a sandbox or a separate computer.
- Settings managed by a company administrator may still apply.

## Open questions

| Question | Settle before |
|---|---|
| Do Anthropic's terms allow our product to start someone's Claude Code under their own subscription? API keys are the fallback | Phase 4 |
| Will Claude Code wait up to 30 minutes for an approval? | Building approvals (F5.7) |
| How should agents receive a project's `CLAUDE.md`? **Settled:** the runner reads it from the commit and adds it to the task | Phase 4 |

## What would change our mind

- Claude Code removes or changes its JSON messages in a way we can't follow.
- The terms don't allow this use, and API keys aren't acceptable to users.
- A later version can no longer be stopped or resumed reliably.

## Since then

2026-12-26

On this day, only a [runner built with a pretend tool](../architecture.md#how-an-agent-gets-to-work) takes tickets. A person starts the [real trials](../../internal/runner/claude/firstruns/main.go) by hand. The runner now [uses a helper to stop processes](../architecture.md#how-the-programs-of-a-run-end) and [limits tools and network access by task](../../internal/runner/claude/settings.go).

Claude Code [stops when it asks for approval](../architecture.md#how-an-agent-gets-to-work). An answer starts it again. A [follow-up](../architecture.md#how-a-run-gets-its-copy) can reuse the branch and copy. The runner subtracts earlier costs and reads the committed [project rules](../features.md#7-agents), falling back to `AGENTS.md`.
