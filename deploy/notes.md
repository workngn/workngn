## Get it

- **A server with Docker:** unpack `workngn-VERSION.tar.gz` and follow `docs/own-server.md` in it. For a finished image instead of a build, use `ghcr.io/workngn/workngn:VERSION`.
- **A server without Docker, on Linux:** the files `workngn-server-VERSION-…`, with a guide inside.
- **Connecting your own computer:** the files `workngn-runner-VERSION-…` for macOS and Linux, with a guide inside.
- **Check what you downloaded** with `SHA256SUMS`: `shasum -a 256 --ignore-missing -c SHA256SUMS`

## What this version can't do yet

- **Agents can't work on tickets.** You can connect a computer and prepare agents, but the runner doesn't start Claude Code or another coding tool.
- **There is no desktop app to download.** Workngn runs in your browser.
- **The runner isn't signed,** so macOS warns about it. Its guide says how to open it.
