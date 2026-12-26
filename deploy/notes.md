## Get it

- **A server with Docker:** the file `compose.yaml`. Put it into an empty folder and run `docker compose up -d --wait` there. [The guide](https://workngn.ai/docs/install/) has every step. To build it from the code instead, take `workngn-VERSION.tar.gz`.
- **A server without Docker, on Linux:** the files `workngn-server-VERSION-linux-…`, with a guide inside. Take `amd64` for Intel and AMD, and `arm64` for ARM.
- **Connecting your own computer:** the files `workngn-runner-VERSION-…` for macOS and Linux, with a guide inside. For a Mac with an Apple chip, take `macos-arm64`.
- **The desktop app for the Mac,** macOS 14 or newer: the file `Workngn-VERSION-apple…` for a Mac with an Apple chip, `Workngn-VERSION-intel…` for one with an Intel processor. It can also run a Workngn just for you, without a server.
- **The desktop app for Debian and Ubuntu,** Ubuntu 22.04, Debian 12 or newer: `Workngn_VERSION_amd64.deb` for most computers, `Workngn_VERSION_arm64.deb` for ARM. Install it with `sudo apt install ./` and the file's name. We tried it only in containers, not on a real desktop yet. [The guide](https://workngn.ai/docs/linux-app/) has every step.
- **Check what you downloaded** with `SHA256SUMS`: `shasum -a 256 --ignore-missing -c SHA256SUMS`. With GitHub's program `gh`, you can also check that a file was made from this project's public code: `gh attestation verify FILE --repo workngn/workngn`

## What this version can't do yet

- **Agents can't work on tickets.** You can connect a computer and prepare agents, but the runner doesn't start Claude Code or another coding tool. <!-- only in a trial -->
- **There is no desktop app for Windows.** There, Workngn runs in your browser.
- **The desktop app for the Mac doesn't update itself.** You download each new version yourself. <!-- only in a trial -->
- **The desktop app for Debian and Ubuntu doesn't update itself.** It links to each new version.
