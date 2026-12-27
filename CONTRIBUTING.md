# Work on Workngn

This page takes you from an empty folder to a finished change. "Workbench" is the project's older name, and still stands in the code.

**We can't accept changes from outside yet.** An agreement about who may use your work has to be ready first, and the [license note](docs/decisions/0005-license.md) explains why. Until then, you can run the project, read it and change your own copy under its [license](LICENSE).

**Found a security hole?** Don't write about it in public. Read [SECURITY.md](SECURITY.md) first.

## What helps us today

| You have | Do this |
|---|---|
| A question, or an idea that isn't clear yet | Start a [discussion](https://github.com/workngn/workngn/discussions) |
| Something that doesn't work | Open an [issue](https://github.com/workngn/workngn/issues/new/choose) with the steps |
| A larger idea, such as a new feature, a library or a change to the database | Talk about it with us first, before you write code. It may not fit, or somebody may be working on it already |
| A finished change | Please keep it in your own copy for now. We close pull requests from outside without reading the code, until the agreement is ready |

**What answer you can expect:** we read everything, but we're few, so we promise no time. We say yes, no or "not now", and why. If we ask you something and hear nothing for a month, we may close the issue. You can always open it again by answering.

Everybody here follows the [code of conduct](CODE_OF_CONDUCT.md). [Who decides](GOVERNANCE.md) says how decisions are made.

## 1. Start it

On macOS or Linux, install Git, Make and Bash. Then get the code:

```bash
git clone https://github.com/workngn/workngn.git
cd workngn
```

Run commands in this folder. **To change only a guide,** you need just Node.js, and can go on with [step 3](#3-make-a-change).

| Tool | Version | Check it with |
|---|---|---|
| [Go](https://go.dev/dl/) | 1.27 or newer | `go version` |
| [Node.js](https://nodejs.org/) | 26 | `node --version` |
| [pnpm](https://pnpm.io/installation) | 12 | `pnpm --version` |
| [Postgres](https://www.postgresql.org/download/) | 19. 18 works too | `pg_ctl --version` |

If a command isn't found, such as `pg_ctl`, add its `bin` folder to your `PATH`. You don't need to set up Postgres: the project runs its own copy, with its data in `.dev/`. Without `nc`, no script notices a port in use. Without `jq` or `shasum`, Go skips the tests for the release scripts.

```bash
make dev
```

The first start needs the internet and a few minutes. It's ready when it prints "Listening on". For the first account, open the link that it prints. Later, the page is at <http://127.0.0.1:5173>, and other people need an invite link. Open one in a private window to see live updates.

- **"Port … is already in use":** stop the other program, or give this copy other ports, with a number from 1 to 99: `mkdir -p .dev && echo 1 > .dev/copy`. `make dev` prints the new address.
- **"The data in .dev/postgres is from Postgres …":** put that version first in your `PATH`. Or delete the data with `scripts/db.sh reset`.

Press Ctrl+C to stop the server and the page. The database keeps running until you run `make stop`. Its data stays.

## 2. Find your way

| You want to | Read |
|---|---|
| See how the parts fit together | [Architecture](docs/architecture.md) |
| Know where new code goes | [Where do I put...?](docs/architecture.md#where-do-i-put) |
| Know how something should behave | [Features](docs/features.md). They decide, not the code |
| See what comes next | [Roadmap](docs/roadmap.md) |
| Know why something is the way it is | [Decision notes](docs/decisions/) |
| Change how something looks or sounds | [Brand](docs/brand.md), and the [parts](web/src/design/README.md) that every page is made of |
| Build the desktop app | [The desktop app](docs/desktop.md) |

These are the folders:

| Folder | What's in it |
|---|---|
| `cmd/` | Programs you can run |
| `internal/` | Go code those programs share |
| `web/` | The page you see in the browser. `web/e2e/` holds the browser tests |
| `desktop/` | The desktop app |
| `deploy/` | What installing on a server needs |
| `api/` | The description of what the page can ask the server |
| `scripts/` | Helpers behind the `make` commands |
| `docs/` | Architecture, features, roadmap and decisions. The website shows the [guides](docs/guides/README.md) and the [notes of the versions](docs/releases/README.md). Its own code isn't public |

When several people or agents build at the same time, they follow the [team rules](docs/team-rules.md).

## 3. Make a change

1. From the latest `main`, run `git switch -c my-change`.
2. For code, write a test that fails, then the code that makes it pass. Tests stand next to the code they test. Those of the browser are in `web/e2e/`. For a guide, read [how guides are written](docs/guides/README.md).
3. Keep it small, and leave out what the change doesn't need. The page shows your edits at once. After a change in Go, press Ctrl+C and run `make dev` again.
4. If you add a request to the server, describe it in `api/openapi.yaml`. After that, or if a check says "Generated files are out of date", run `make generate`. Never edit the generated files.
5. If people see it, look at it in a browser: wide, narrow, and with only the keyboard.

A few rules save you a surprise:

- **Ask before you add a library.** Its license must fit ours.
- **Who may see what** is decided in one place. Read [Who can see a channel](docs/architecture.md#who-can-see-a-channel) before you touch messages, tickets, files or search.
- **A change to the database** that is already on `main` never changes again. Add a new one.
- **No real names, email addresses, passwords or keys** in code, tests or logs. Tests use `example.com`.
- **Plain, short English,** in the code too.

## 4. Check it

If `make dev` is running, open another terminal.

| You changed | While you work | Before you finish |
|---|---|---|
| The page, such as "Members" | `pnpm --dir web vitest run MembersPage`: seconds, and ends with "passed" | `make check-web`: a few minutes, for style, types, tests and the build |
| What people do in the browser | `scripts/e2e.sh members` runs `web/e2e/members.spec.ts`: a few minutes, and ends with "passed" | The files that your change touches. GitHub runs the others |
| Go, such as messages | `make test GO_PACKAGES=./internal/messages`: "ok" and the name of the package | `make check-go`: a few minutes. GitHub runs all Go tests |
| A guide or another text | The preview of your editor | `make check-links`: a second, and no error |

`make check-web` and the browser tests download their browsers the first time. If system libraries are missing on Linux, run `pnpm --dir web playwright install --with-deps --only-shell chromium webkit`.

At the end, `make fmt` puts the code in the standard style. `make check` runs almost everything and ends with "Every check passed." That takes a while, and you can leave it out: GitHub runs [the same parts](docs/how-we-work.md#what-github-checks) for every pull request, and skips those that your change can't affect. It tests only Chromium, and `make check` tests WebKit too.

| Other commands | What they do |
|---|---|
| `make build`, `make start` | Build `bin/server`, one program with the server and the page. The second also starts it, to try what people really get |
| `make test`, `make e2e` | Run every Go test, or every browser test |
| `make check-builds` | Builds the server and the runner for every system |
| `make check-image` | Tests the Docker image. Not in `make check` |
| `make check-descriptions` | Tests the rules for the texts of issues and pull requests. [AGENTS.md](AGENTS.md#hand-it-in) shows how to check one text |
| `make desktop-check` | Checks the [desktop app](docs/desktop.md#build-and-check-it), on a Mac with Rust. Not in `make check` |

To try a large workspace, run `make dev` and create a workspace where you're the only member. The script fills your newest workspace with invented data. In another terminal, replace `ana@example.com` with your account's email.

```bash
DATABASE_URL="postgres://workbench@127.0.0.1:$(scripts/ports.sh database)/workbench_dev?sslmode=disable"
psql -X -v ON_ERROR_STOP=1 -v email=ana@example.com -f scripts/much-data.sql "$DATABASE_URL"
```

See `web/e2e/measurePages.mjs` for how to time each page.

## 5. Describe it

The first line of a commit says what people can do now, such as "Give each visitor their own limit behind a proxy". Below it, say why, if that isn't clear.

Every change reaches `main` through a pull request:

1. Push your branch, and open a pull request with one topic. Its title becomes the first line of the commit. If people can notice the change, the title and the text say what they notice. The key changes of a release are picked from there.
2. Look at the jobs "Description" and "All checks". The first one says what your text still misses. If the second is red, the names of the other jobs say what failed.
3. When it's green, the pull request is merged as one commit. Nobody pushes to `main` directly. [How we work](docs/how-we-work.md) says who merges what.

Never name a tool or an AI as author, neither in a commit nor in a pull request. The [team rules](docs/team-rules.md) say the rest.

So far, only maintainers and the project's own agents do this. How others send us a change follows here when the agreement is ready. It will start with a small change, and with a talk about anything larger.
