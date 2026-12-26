# 0004: Electron for the desktop app

- **Status:** replaced by [note 0007](0007-tauri.md) on 2026-12-24
- **Date:** 2026-12-24

## Context

The desktop app shows the same interface as the browser. It also includes the runner, sends notifications and keeps agents working when its window is closed. It must run on macOS, Windows and Linux.

It comes in phase 7, after the runner already works from the command line.

## Decision

Use Electron as a thin shell around the web interface. The Go runner is included as a separate program that the app starts and stops.

## Alternatives

| Option | For | Why not |
|---|---|---|
| Tauri | Much smaller apps, because it uses the system's own browser engine | Adds Rust as a third language. The interface is drawn by a different engine on each system, so there is more to test |
| Wails | Like Tauri, but written in Go, which we already use | The same differences between engines, and a smaller community than Electron |
| A separate native app for each system | The best fit with each system | Three more codebases to build and understand |
| Web only | Nothing extra to build | A desktop app is one of the main goals |

## Consequences

**What we gain**
- The interface looks and behaves the same on all three systems.
- The shell is written in TypeScript, so there is no third language.
- It is widely used, so most problems already have known answers.

**What we give up**
- Each installer contains a whole browser, so it is large and uses more memory.
- That browser needs regular security updates, so we must release updates even when our own code hasn't changed.
- Electron can give web content access to the computer. We must keep the two isolated (F7.2).

## What would change our mind

In F7.1 we measure size and memory with our real interface, and compare Electron with at least one lighter option. We switch if the difference would matter to users and the lighter option draws our interface correctly on every system.

Changing later stays affordable if the shell stays thin. Product logic belongs in the web interface, the server or the runner, never in the shell.

## Since then

2026-12-26

We chose [Tauri](0007-tauri.md) before the planned comparison. The app uses the system's web engine and a Rust shell. The [separate Go runner](../../desktop/tauri.conf.json) stayed.
