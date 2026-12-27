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

**Tried on 2026-12-25,** on Linux (Debian 13 and Ubuntu 24.04, on ARM) and on a Mac with Docker Desktop: installing, `https` with Caddy, email, a backup, restoring it, an upgrade and the way back. The Linux servers ran inside Docker. All of it but `https` and email also worked on 2026-12-26 with only the small file `compose.yaml` of a trial build, on a Mac. On 2026-12-26, all of it also worked on Ubuntu 24.04 on x86-64, at GitHub. **Not tried yet:** a real address with a public certificate.

## What you need

A computer with [Docker](https://docs.docker.com/engine/install/) and its Compose plugin, in a current version. On Linux, put `sudo` in front of each `docker` command if your account needs it.

**On a server that you rent,** 2 GB of memory are enough, also to build Workngn from the code. Before step 4, let your address lead to the server, with an A record at the company where you have the domain. In the server's firewall, open the ports 22 (for you), 80 and 443. Leave 8080 closed: Workngn answers there only on the server itself.

## Install

::: without release

Once version 0.1 is public, one small file is enough, and you won't need the code. Until then, build it:

1. Get the code with [Git](https://git-scm.com/downloads). Enter the folder containing `compose.yaml`.

   ```
   git clone https://github.com/workngn/workngn.git
   cd workngn
   ```
::: with release

1. Make an empty folder, go into it, and get one small file:

   ```
   curl -fLO https://github.com/workngn/workngn/releases/latest/download/compose.yaml
   ```
:::

2. In this folder, create a file named `.env` with the address that people will open:

   ```
   PUBLIC_URL=https://chat.example.com
   ```

   To try it only on this computer, leave the file out. The address is then `http://localhost:8080`.

::: without release

3. Build and start it. The first time takes a few minutes:

   ```
   docker compose up -d --build --wait
   ```
::: with release

3. Start it. The first time, Docker fetches the finished server and the database:

   ```
   docker compose up -d --wait
   ```
:::

   On success, `docker compose ps` shows a healthy database and server. If startup fails, read "If it doesn't start" below.

4. If people outside this computer will use the server, it needs `https`. Follow "Offer https" in [Https and settings](/docs/settings/) to its end before you open the address.

5. Find the link for the first account. With `OPEN_SIGN_UP=true`, open the address instead. Anyone can create an account without a code or invitation.

   ```
   docker compose logs server
   ```

6. By default, open the last link after "Open this link to create the first one". It works once. After a restart use the new link, or open the address and type the "Setup code" below the link. On "Create an account", enter your name, email and password and choose "Create account".

7. On the welcome page, name your workspace and choose "Create workspace". If there's no reply, reload Home and check before trying again. At `localhost` the example opens at once. Elsewhere, if "Invite people" opens, choose "Copy link" then "Go on", or "Not now", to reach the example. You can make an invite link later under "Members". By default, a new person needs an invite link.

::: with release

## Build it from the code

You also need [Git](https://git-scm.com/downloads). For step 1, get the code and enter the folder containing `compose.yaml`.

```
git clone https://github.com/workngn/workngn.git
cd workngn
```

Do step 2 there. Then build and start it, instead of step 3. The first time takes a few minutes:

```
docker compose up -d --build --wait
```

With the default project name, both use the same Docker volumes, so you can change from one to the other later. [Make a backup](/docs/backup/) first.
:::

## If it doesn't start

`docker compose ps -a` shows which part has a problem, and `docker compose logs` says why. After a repair, run `docker compose up -d --wait` again. Your data stays.

| What you see                                   | What to do                                                                                                                                               |
| ---------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `address already in use` or `port is already allocated` | Another program or container uses port 8080. Write another one into `.env`, such as `ADDRESS=127.0.0.1:8090`. With `https`, write the same port into the `Caddyfile`. Without it, add `PUBLIC_URL=http://localhost:8090` |
| `workngn-server-1 is unhealthy`                | Often a wrong setting in `.env`. `docker compose logs server` names it. After an update, read "If the upgrade fails" in [Back up, restore and upgrade](/docs/backup/)                                                                                |
| `No space left on device`                      | Make space on the disk. If the server was already running, it goes on by itself. Check both services                                                                          |
| `database unavailable` in the log              | Check `docker compose logs database` for startup or connection problems                                                                           |
| `That isn't the setup code`                    | Each start makes a new link and a new code until someone has an account. The last ones in `docker compose logs server` count                             |
| The address doesn't open from another computer | The server answers only on its own computer until you offer `https`: [Https and settings](/docs/settings/)                                               |

**If somebody says that something failed,** look for it in the server's log. Each line has the time, the `kind`, the cause and what to do next. For example, this shows all failed uploads:

```bash
docker compose logs server | grep kind=upload
```

Other kinds are `mail`, `ai`, `tool`, `computer`, `export`, `invitation`, `slow`, `health` and `request`. The same problem is written once a minute at most, and then how often it came back. The lines don't hold messages, names, addresses or keys.

**If the very first start was cut off,** by a power cut for example, and the log says `pg_control` or `no pg_hba.conf entry`, the database may be incomplete. Start again with an empty one. **Do this only if nobody ever had an account on this server,** because it deletes every message. Docker should remove `workngn_database` and both services should become healthy.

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
- [Back up, restore and upgrade](/docs/backup/): make the first backup before your team starts, and try once to restore it.
