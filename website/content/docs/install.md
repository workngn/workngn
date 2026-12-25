---

title: Install the server
summary: Start Workngn with Docker Compose and create the first account.
group: server
order: 1
---

How to run Workngn for your team on a computer of your own. Everything is in one file for Docker Compose: the server with the page, and its Postgres database. The server sends no usage data to anyone.

**There is no release yet, so don't use it for important data.** You can build it from the public code and try it.

**Tried on 2026-12-25,** on Linux (Debian 13 and Ubuntu 24.04, on ARM) and on a Mac with Docker Desktop: installing, `https` with Caddy, email, a backup, restoring it, an upgrade and the way back. The Linux servers ran inside Docker. **Not tried yet:** a real address with a public certificate, and Linux on x86-64.

## What you need

A computer with [Docker](https://docs.docker.com/engine/install/) and its Compose plugin, in a current version, and [Git](https://git-scm.com/downloads). On Linux, only root may use Docker: put `sudo` in front of every `docker` command here.

## Install

1. Get the code, and go into its folder:

   ```
   git clone https://github.com/workngn/workngn.git
   cd workngn
   ```

2. In this folder, create a file named `.env` with the address that people will open:

   ```
   PUBLIC_URL=https://chat.example.com
   ```

   To try it only on this computer, leave the file out. The address is then `http://localhost:8080`.

3. Build and start it. The first time takes a few minutes:

   ```
   docker compose up -d --build
   ```

4. If people outside this computer will use the server, it needs `https`. Follow [Https and settings](/docs/settings/) before you open the address. Set `TRUSTED_PROXIES` in `.env` to your proxy's address as the server sees it. Run `docker compose up -d`. Otherwise visitors behind it share one limit of 20 failed sign-ins.

5. Read the latest setup code. Skip this step with `OPEN_SIGN_UP=true`. Anyone can then create an account without a code or an invite link.

   ```
   docker compose logs server
   ```

6. Open the address. Fill in the form, including "Setup code" if asked, and choose "Create account". If you restart the server before anyone has an account, read the new code first.

7. Name your workspace and choose "Create workspace". Open "Members" and choose "Create invite link". By default, a new person needs an invite link.

## Who is the administrator

Whoever can run the server commands can administer it. The first account has no special rights on the page. Whoever creates a workspace owns it.

## Next

- [Https and settings](/docs/settings/): the server needs a program in front of it that offers `https`.
- [Commands and data](/docs/commands/): look at the log, help someone with a forgotten password, and where everything is kept.
