# 0005: AGPL-3.0 for the open source core

- **Status:** accepted on 2026-12-24
- **Date:** 2026-12-24

This note explains our reasoning. It isn't legal advice.

## Context

The core will be open source, and paid extras will be sold separately. We want people to use, study and host the core freely. We don't want a company to improve it privately and sell it as a service without sharing those improvements.

## Decision

- The core is licensed under **AGPL-3.0**.
- Paid extras, such as company sign-in and audit logs, live in a separate package under a commercial license (F13.1).
- The core must be fully useful without the extras, and must never depend on them.
- Outside contributors sign an agreement that lets the owner use their work in the commercial version too.

## What the license means in practice

| Someone who... | Must they share source code? |
|---|---|
| Uses the core unchanged inside their company | No |
| Changes it, and only they use it | No |
| Changes it, and lets others use it over a network | Yes, they must offer their version's source to those users |
| Gives or sells copies to others | Yes, to the people who receive them |

Anyone may charge money for the core or host it. The license requires sharing, not free service.

## Alternatives

| Option | For | Why not |
|---|---|---|
| MIT or Apache-2.0 | The simplest rules, and the easiest for companies to accept | Anyone could sell a closed, improved version |
| GPL-3.0 | Requires sharing when copies are given out | Running a changed version as an online service doesn't count as giving out copies |
| A "source available" license | Can forbid competing services | Not open source by the usual definition, which was the goal |

## Consequences

**What we gain**
- Improvements offered as a service have to be shared with their users.
- The owner can still sell a commercial version, because they hold the rights to the core.

**What we give up**
- Some companies don't allow AGPL software at all.
- The contributor agreement puts some people off contributing.
- Every library we use must have a license that fits both the AGPL and the commercial version. This is one reason a new library needs a maintainer's yes.

## Hard to undo

- A version that has been published under the AGPL stays available under it. A later change affects only new versions.
- Once others contribute without an agreement, we need their permission to use their work commercially. So we accept no outside contributions until the agreement exists.

## What would change our mind

- It turns out that the AGPL core and the paid extras can't be combined in this way.
- The people we most want as users can't accept the AGPL.
