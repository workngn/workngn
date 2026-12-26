# 0003: Postgres as the only database

- **Status:** accepted on 2026-12-24
- **Date:** 2026-12-24

## Context

We need to store accounts, messages, tickets and run logs. We also need:
- **a queue of agent runs**, where each run is claimed exactly once, even if two runners ask at the same moment
- **search** across messages and tickets that never shows private results to the wrong person
- **simple self-hosting**, because people will run the open source core themselves

## Decision

Postgres is the only permanent store, and it holds the queue of agent runs too. The first version has no second data system. We develop with version 18.

Everything is saved to Postgres before it is announced as a live update. If a live update is lost, a reconnecting client asks for what it missed.

## Alternatives

| Option | For | Why not |
|---|---|---|
| SQLite | No separate database to run. The simplest self-hosting | Only one change can be written at a time, and it's a poor fit for more than one server |
| Postgres plus Redis for the queue | Redis is fast and often used for queues | A second system to run, secure and back up. A ticket and its run could also disagree if one system saved and the other failed |
| Postgres plus a search engine | Better ranking and spelling tolerance | Another copy of private messages to keep up to date and protect |

## Consequences

**What we gain**
- One system to run, learn and back up.
- A ticket and its run are saved together, or not at all.
- Search can check permissions in the same query that finds the messages.
- Built-in locking lets one runner claim a run while others skip past it.

**What we give up**
- Self-hosters have to run a database. Docker Compose will start it for them.
- Changes to the database structure need care. Each one is numbered and tested on an empty database.
- Built-in search is more basic than a dedicated search engine.
- Run logs could grow large. We'll watch their size once agents run in phase 4.

## Not decided here

- Where uploaded files are stored. We decide that when we build file sharing (F2.9).
- How long run logs are kept. Custom rules for this are a planned paid extra (F13.4), but the core may need a simple limit.

## What would change our mind

- Measurements show that the queue or search is too slow for real use, after we've tried to improve it. We'd then add a second system for that part only.
- Many self-hosters say that running Postgres stops them from using the product.

## Since then

2026-12-26

We moved to [Postgres 19](../own-server.md#to-a-new-postgres) on 2026-12-25. Version 18 still works [for development](../../CONTRIBUTING.md#1-start-it). Back up the [uploaded files](../architecture.md#how-files-work) as well as the database. [Run logs](../architecture.md#how-a-runs-log-is-kept) have a 10 MiB limit per run and expire after 90 days.

The [queue](../../internal/runs/take.go) locks a candidate and checks it again. It records a claim for each stretch of work, so a paused run can be taken again. On reconnect the page [reloads if the history is too short](../architecture.md#the-path-of-one-live-update).
