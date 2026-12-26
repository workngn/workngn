# 0002: Go for the whole backend

- **Status:** accepted on 2026-12-24
- **Date:** 2026-12-24

## Context

The backend has two parts. The **server** handles accounts, messages, tickets and the queue of agent runs. The **runner** is installed on people's own computers, where it starts and stops coding tools.

One person should be able to understand the whole codebase, so every extra language has a real cost.

## Decision

The server and the runner are written in Go, in one Go module. TypeScript is used only for the interface. The thin shell of the desktop app needs a little Rust ([note 0007](0007-tauri.md)).

## Alternatives

| Option | For | Why not |
|---|---|---|
| TypeScript everywhere | One language, directly shared types, and an official Agent SDK for controlling Claude Code | Node has to be included with the runner, and controlling processes needs extra care |
| Go runner, TypeScript server | Go only where processes are managed | The logic of a run is split between two backend languages |

TypeScript everywhere was a reasonable choice, and we did consider switching to it. Go won because the runner is the hardest part to get right, and one backend language is easier to follow than two.

## Consequences

**What we gain**
- The runner is one file to install. People don't need Node or anything else to run it.
- Strong control of long-running programs. [Note 0001](0001-controlling-coding-tools.md) tested this with Claude Code.
- A small language that is quick to read, with one standard code style.
- The server can include the web interface, so self-hosting stays simple.

**What we give up**
- There are two languages to learn: Go and TypeScript.
- Types aren't shared directly. One API description generates them for both sides, and automatic checks fail if they don't match.
- There is no official Agent SDK for Go. We maintain the connection to each coding tool ourselves, with tests that notice when a tool's output changes.

## What would change our mind

- Keeping up with changes in the coding tools takes more time than building features, and an official SDK would remove most of that work.
- Two languages turn out to be too much for one person to follow.

The runner and the server talk only through the API, so one could be rewritten without the other.

## Since then

2026-12-26

There are three languages now. Go and TypeScript cover the backend and the page, and since [note 0007](0007-tauri.md) the [desktop shell](../desktop.md#build-and-check-it) is written in Rust. The runner itself is one program. For [agent work](../architecture.md#whether-a-computer-is-ready-for-agents), the computer also needs Git and the chosen coding tool.
