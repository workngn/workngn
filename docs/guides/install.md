---

title: Install the server
summary: Start Workngn with Docker Compose and create the first account.
group: server
order: 1
---

How to run Workngn for your team on a computer of your own. Everything is in one file for Docker Compose: the server with the page, and its Postgres database. The server sends no usage data to anyone.

::: without release
**There is no release yet, so don't use it for important data.** You can build it from the public code and try it.
::: with release
**The newest version is [VERSION](/download/).** It's early, so [keep a backup](/docs/backup/) of important data.
:::

**Tried on 2026-12-25,** on Linux (Debian 13 and Ubuntu 24.04, on ARM) and on a Mac with Docker Desktop: installing, `https` with Caddy, email, a backup, restoring it, an upgrade and the way back. The Linux servers ran inside Docker. **Not tried yet:** a real address with a public certificate, and Linux on x86-64.

## What you need

A computer with [Docker](https://docs.docker.com/engine/install/) and its Compose plugin, in a current version. On Linux, only root may use Docker: put `sudo` in front of every `docker` command here.

## Install

::: without release

1. Get the code with [Git](https://git-scm.com/downloads), and go into its folder:

   ```
   git clone https://github.com/workngn/workngn.git
   cd workngn
   ```
::: with release

1. [Download](/download/) the server "With Docker". Unpack it, and go into the new folder:

   ```
   tar -xzf workngn-VERSION.tar.gz
   cd workngn-VERSION
   ```
:::

2. In this folder, create a file named `.env` with the address that people will open:

   ```
   PUBLIC_URL=https://chat.example.com
   ```

   To try it only on this computer, leave the file out. The address is then `http://localhost:8080`.

3. Build and start it. The first time takes a few minutes:

   ```
   docker compose up -d --build --wait
   ```

   The command ends when the server is ready. If it ends with an error, read "If it doesn't start" below.

4. If people outside this computer will use the server, it needs `https`. Follow [Https and settings](/docs/settings/) before you open the address. Set `TRUSTED_PROXIES` in `.env` to your proxy's address as the server sees it. Run `docker compose up -d --wait`. Otherwise visitors behind it share one limit of 20 failed sign-ins.

5. Find the link for the first account. Skip this step with `OPEN_SIGN_UP=true`. Anyone can then create an account without a code or an invite link.

   ```
   docker compose logs server
   ```

6. Open the last link after "Open this link to create the first one", fill in the form, and choose "Create account". The link works for one account. If you restart the server before that, use the new link. You can also open the address by hand and type the "Setup code" that stands below the link.

7. Name your workspace and choose "Create workspace". The next page offers an invite link: choose "Copy link", or "Not now". You can make one later under "Members". By default, a new person needs an invite link.

## If it doesn't start

`docker compose ps -a` shows which part has a problem, and `docker compose logs` says why. After a repair, run `docker compose up -d --wait` again. Your data stays.

| What you see                                   | What to do                                                                                                                                               |
| ---------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `address already in use`                       | Another program uses port 8080. Write another one into `.env`, such as `ADDRESS=127.0.0.1:8090`. Without `https`, add `PUBLIC_URL=http://localhost:8090` |
| `workngn-server-1 is unhealthy`                | Often a wrong setting in `.env`. `docker compose logs server` names it                                                                                   |
| `No space left on device`                      | Make space on the disk. If the server was already running, it goes on by itself                                                                          |
| `database unavailable` in the log              | The database is stopped or restarting. `docker compose logs database` says why                                                                           |
| `That isn't the setup code`                    | Each start makes a new link and a new code until someone has an account. The last ones in `docker compose logs server` count                             |
| The address doesn't open from another computer | The server answers only on its own computer until you offer `https`: [Https and settings](/docs/settings/)                                               |

**If the very first start was cut off,** by a power cut for example, and the log says `pg_control` or `no pg_hba.conf entry`, the database is only half made. Start again with an empty one. **Do this only if nobody ever had an account on this server,** because it deletes every message:

```
docker compose down &&
docker volume rm -f workngn_database &&
docker compose up -d --wait
```

## Who is the administrator

Whoever can run the server commands can administer it. The first account has no special rights on the page. Whoever creates a workspace owns it.

## Next

- [Https and settings](/docs/settings/): the server needs a program in front of it that offers `https`.
- [Commands and data](/docs/commands/): look at the log, help someone with a forgotten password, and where everything is kept.
