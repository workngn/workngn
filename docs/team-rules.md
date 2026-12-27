# Team rules

For everyone who builds a part of this project at the same time as others, person or agent. [How we work](how-we-work.md) shows the way from an idea to `main`, and [Work on Workngn](../CONTRIBUTING.md) says how to start and check the project.

## Before you start

1. Read the [architecture page](architecture.md), then the parts of the [features](features.md) and the [roadmap](roadmap.md) that your task names.
2. Give your copy of the project its own number from 1 to 99, so its ports and database don't clash with other copies: `mkdir -p .dev && echo 1 > .dev/copy`. A copy without a number uses the usual ports.

Every piece of work begins with an issue that has the label `ready`. When you start, set `in-progress` instead of `ready`.

## While you work

3. Stay inside your task and the folders of its area. [AGENTS.md](../AGENTS.md#find-your-work) lists the areas. If you find another problem, open an issue for it without `ready`, or write it in your report, instead of fixing it. A security hole never goes into an issue: [report it privately](../SECURITY.md).
4. Write the test first, and see it fail. Afterwards, you can break your code on purpose to see that a test notices, as often as the table under "How much testing and review" allows.
5. Use only the libraries that are here already. Ask before adding any other.
6. Give a database change the next free number. If another change with that number reaches `main` first, yours gets a new one before it's merged, because the server doesn't start if a lower number reaches a database after a higher one. Then search the code, the tests and the documents for the old number. A change that is already on `main` never gets another number or other content. `scripts/check-migrations.sh` refuses all that in a pull request. There is one exception: if two pull requests were green and the later merge brought the same or a lower number, a new one gives that change the next free number.
7. Lock in the same order everywhere: invite link, then sign-in, then member, then channel, then message, then project, then `ai_limits`, then `ai_services` in the order of their IDs, then pairing, then computers, then agents, then runs, then answers of agents, then the workspace's counter last. Only people's inbox items come after the counter, and the functions in `internal/inbox` take care of that: call them as the very last step. `accounts.LockSignIn` takes the sign-in, `members.Lock` takes the member, and `events.Record` takes the counter. Every change inside a workspace calls `members.Lock`, and uses the role it returns. A change that gives something to other people too, such as a place in a channel, calls `members.LockWith` instead, which locks them all in the order of their IDs. Only changes to the members themselves call `lockMembers` instead. Three kinds of change to a run call neither: the step in which a ticket follows its run, because the person who started it may be gone; a computer's requests about one run, where the computer's key is checked each time; and the regular check that closes runs whose computer, agent or people are gone.
8. Every new request needs a line in `api/openapi.yaml`. Run `make generate`, and never edit generated files.
9. Write plain, short English in code, comments, pages and documents. Follow the style of the code around you.
10. Never put a tool's or an AI's name as author or credit in code, documents, commits or pull requests. This includes "Co-Authored-By" and "Generated with" lines, also when a tool adds them by default. [How we work](how-we-work.md) says openly that agents build Workngn, and that is enough.
11. No secrets, real passwords or real email addresses in code, tests, logs or reports. Tests use `example.com`.

## Before you say it's finished

12. Try it in a real browser if people can see it, also on a narrow screen and with the keyboard. Use a throwaway database. Take one wide and one narrow picture, in light colors, and in dark ones only if colors changed.
13. Run what your change can break: the style and type checks, all page tests, the Go tests of the packages you changed, and the browser tests that touch it. Browser tests go through the queue that all copies share: `scripts/queue.sh scripts/e2e.sh <files>`. Whoever comes first goes first. With `--release`, whoever merges goes before everyone who waits. Two copies with the same number in `.dev/copy` use the same ports, so give every copy its own number; the queue never runs two with the same one at once. `scripts/queue.sh --list` shows who runs and who waits. Don't run the full `make check`: GitHub runs its parts, first those that fit the pull request, and all on `main`.
14. Hand your work in as a pull request:
    - **One topic each,** on a branch of its own that starts from the newest `main`. Its title says what people can do now, because it becomes the commit on `main`. The template asks for the rest, and it ends with "Closes #" and the number of its issue. Then set `in-review` on the issue.
    - **Push when a piece is ready,** not after every commit. A newer push stops the older run.
    - **Don't wait for the result.** Go on, and look later. The job "All checks" must be green. If it isn't, the names of the other jobs say what failed, and repairing it is your job.
    - **Only the coordinating agent merges,** for the owner: once the checks are green, and dangerous work only after a second reader's written yes. Nobody pushes to `main`. Never push with force to a branch that others use, and never skip a check with `--no-verify` or `--admin`.
    - Commits carry the name that is set in this project. [AGENTS.md](../AGENTS.md#hand-it-in) says how to set it in a new clone.
15. Stop what you started: servers, the page, and the database with `make stop`. Remove your throwaway databases.
16. Report in plain language, in at most 15 lines: what people can do now, the files to read first, what you tested and what you didn't, the choices you made, and what is missing or unsure.

## How much testing and review

As much as this stage needs. There is no release yet.

| Kind of work | Tests | Review |
|---|---|---|
| **Dangerous:** who may see what, sign-in, keys, losing people's work, money, database changes, and the runner's code that ends programs or deletes files | What people do, what must be refused, and two people at once. One storm of at most 30 seconds, and at most 5 deliberate breaks | One review of at most 45 minutes, only of the dangerous part |
| **Normal:** all other features | What people do, and the most likely mistakes. No storms. At most 2 breaks | None. Whoever merges reads the change |
| **Looks and words** | Types, style, and a look at the page | None |

A storm is many requests at the same moment. A break is a mistake that you put into your code on purpose.

- **Would a real person run into it within the next months?** If not, don't build it, test it or fix it now. Write one line under "Later" in your report.
- Never repeat a test to be sure, unless it failed by chance. Then repeat only that one, at most three times.
- A review reports only what matters: people lose something, see something they shouldn't, pay for something, or can't go on. It has at most five findings. Everything else is one line under "Later".
- There is one round of review. After the fixes, the author's own test is enough. Only a hole in security or lost work is looked at again.
