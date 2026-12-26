# 0006: One OpenAPI file describes the API

- **Status:** accepted on 2026-12-24
- **Date:** 2026-12-24

## Context

The server is written in Go and the interface in TypeScript, so they can't share types directly. If one side renames a field and the other doesn't, the product breaks, often only when someone uses that page.

## Decision

One file, `api/openapi.yaml`, describes every request and reply. We change that file first, then generate from it:

- **Go** types and routes for the server, with `oapi-codegen`
- **TypeScript** types for the interface, with `openapi-typescript`

Generated files are committed but never edited by hand. An automatic check fails if they don't match the description. From phase 1, the same file also describes the data in live updates.

We use OpenAPI 3.0, and every address starts with `/api/v1`.

## Alternatives

| Option | For | Why not |
|---|---|---|
| Write the types by hand on both sides | No tools needed | Nothing notices when the two sides differ |
| Generate the description from the Go code | Only Go code to write | The API becomes a side effect of the code, and is harder to review before it is built |
| GraphQL | The interface asks for exactly what it needs | More to learn, and permissions are harder to check |
| gRPC or similar | Strict types and fast | Browsers need an extra layer, and requests are harder to read |

## Consequences

**What we gain**
- A mismatch shows up as an error while building, not in front of a user.
- An API change can be read and discussed before any code is written.
- The file can become the documentation for the public API planned for phase 12.

**What we give up**
- Every API change has an extra step: edit the file, then generate.
- YAML descriptions are long and not much fun to write.
- We depend on two generators. `openapi-typescript` 7 needs TypeScript 5, so it has a folder with a TypeScript of its own, `api/types`. Everything else uses the newest one.

Generated types don't check that incoming data makes sense. The server must still validate every request.

## What would change our mind

- A generator is no longer maintained, or can't describe something we need.
- Editing the file slows down small changes more than it prevents mistakes.

## Since then

2026-12-26

The promise about build errors was too broad. [The check](../../scripts/check-generated.sh) compares both generated files with fresh copies. [Building the server](../../Makefile) alone doesn't run it. The [API description](../../api/openapi.yaml) now includes live updates.
