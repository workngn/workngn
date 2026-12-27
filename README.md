# <img src="docs/pictures/logo.svg" width="36" height="36" align="top" alt=""> Workngn

**The all-in-one workspace for people and agents, on your own server.** Your team talks in channels and turns a thread into a ticket, without copying anything. Next come coding agents that take such a ticket, work on your own computer and report back in the same conversation.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/pictures/app-dark.webp">
  <img src="docs/pictures/app-light.webp" width="1200" alt="Workngn in a browser. On the left, the menu with channels and projects. In the middle, the channel #app, where a message shows ticket APP-1 with its status. On the right, the thread in which three people found the cause of a mistake and made that ticket.">
</picture>

> [!NOTE]
> **It's early, so don't use it for important data yet.** The code is public, but there is no release. Chat and tickets work today, and agents work with Claude Code on a Mac so far. You can't download the desktop app yet.

[Website](https://workngn.ai) | [Changelog](https://workngn.ai/changelog/) | [Guides](https://workngn.ai/docs/) | [Discussions](https://github.com/workngn/workngn/discussions)

## What works today

- **Chat:** channels, private channels, direct messages, threads, reactions, files, mentions and search. New messages appear by themselves.
- **Tickets:** projects with a board and a list, labels, priorities and linked tickets. A ticket made from a thread in a channel keeps its conversation.
- **Your overview:** your inbox shows what waits for you. "My work" shows the open tickets assigned to you.
- **Your team:** invite links, owners and members, and an export of the public channels with their files. A backup of the server has everything.
- **Agents that work on tickets:** on your Mac, with Claude Code and your own API key. An agent takes a ticket, works in its own copy of the project and reports back. A person accepts the result or sends it back. Every run costs money on the key.
- **Every screen:** on a computer and a phone, with a keyboard, in light and dark.

## What is still being built

- **Agents in more places:** on Linux, and on a Mac with a Workngn of its own. More coding tools come later.
- **The desktop app** for macOS 14, Ubuntu 22.04, Debian 12 and newer versions of them. On a Mac, it can also run a Workngn just for you. On Windows, use a browser.
- **The first release, 0.1.** The [roadmap](docs/roadmap.md) says what comes in which order. We don't promise dates.

## How it fits together

| Part | What it does |
|---|---|
| **The&nbsp;page** | What people use, in a recent browser |
| **The&nbsp;server** | One program that you run. It sends the page, and decides who may see what |
| **Postgres** | The database, with everything that people write. Uploaded files lie in a folder beside it |
| **The&nbsp;runner** | A small program on the computer of whoever connects one. It starts the coding tool there, so that agents never work on the server |

The server sends us no usage data. [Architecture](docs/architecture.md) has the details.

## Try it on your computer

You need macOS or Linux with Git, Make, [Go](https://go.dev/dl/) 1.27, [Node.js](https://nodejs.org/) 26, [pnpm](https://pnpm.io/installation) 12 and [Postgres](https://www.postgresql.org/download/) 19 or 18. You don't need to set up Postgres: the project runs its own copy.

```bash
git clone https://github.com/workngn/workngn.git
cd workngn
make dev
```

Open the link that the server prints in the terminal, and create the first account. Ctrl+C stops the page and the server. `make stop` stops the database too. If a tool isn't found, [Work on Workngn](CONTRIBUTING.md#1-start-it) helps.

## Install it for your team

You need a computer with Docker. **There is no release yet, so only try it, without important data.** In the project's folder:

```bash
docker compose up -d --build --wait
docker compose logs server
```

Once version 0.1 is public, one small file is enough instead of the project, and nothing has to be built. The last command shows a link. Open it to create the first account. It works only on that computer at first. Before others can use it, it needs an address with `https`, as the guide below shows. We tried these commands on a Mac with Docker Desktop, and on Linux. There, put `sudo` in front of `docker`.

- **[Your own server](docs/own-server.md)** has every step, with `https`, backups and upgrades.
- **[Settings](docs/settings.md)** explains email, keys, files, proxies, forgotten passwords, and running it without Docker.

## Read on

| You want to | Read |
|---|---|
| Use Workngn | [Guides](https://workngn.ai/docs/) |
| Know what the server stores and who sees it | [Security and privacy](https://workngn.ai/docs/security/) |
| Know exactly how something should behave | [Features](docs/features.md) |
| Understand the code | [Architecture](docs/architecture.md) and the [decision notes](docs/decisions/) |
| Know how it should look and sound | [Brand](docs/brand.md) |

## Contributing

Questions, ideas and reports of what doesn't work help us now: start a [discussion](https://github.com/workngn/workngn/discussions) or open an [issue](https://github.com/workngn/workngn/issues/new/choose). **We can't accept code from outside yet:** an agreement about who may use your work has to be ready first. [Work on Workngn](CONTRIBUTING.md) says more, and how to build and change your own copy. [How we work](docs/how-we-work.md) says who builds this.

## Security

Please don't write about a security hole in public. Report it privately with [this form](https://github.com/workngn/workngn/security/advisories/new). [SECURITY.md](SECURITY.md) says what a report needs.

## License

The core is open source under the [GNU Affero General Public License, version 3](LICENSE), and the [license note](docs/decisions/0005-license.md) explains why. Extras for larger companies will be sold separately. The license covers the code, not [the name and the logo](TRADEMARKS.md).

You will still see "Workbench" in the code. It's the project's older name.
