# Your own server

**There is no release yet, so don't use it for important data.** You can build it from this project and try it.

How to run Workngn for your team on a computer of your own. Everything is in one file, [compose.yaml](../compose.yaml): the server with the page, and its Postgres database. The server sends no usage data to anyone.

**Tried on 2026-12-25,** on Linux (Debian 13 and Ubuntu 24.04, on ARM) and on a Mac with Docker Desktop: installing, `https` with Caddy, email, a backup, restoring it, an upgrade and the way back. The Linux servers ran inside Docker. **Not tried yet:** a real address with a public certificate, and Linux on x86-64.

## Install

You need a computer with [Docker](https://docs.docker.com/engine/install/) and its Compose plugin, in a current version, and [Git](https://git-scm.com/downloads). On Linux, only root may use Docker: put `sudo` in front of every `docker` command here.

1. Get the code, and go into its folder:

   ```bash
   git clone https://github.com/workngn/workngn.git
   cd workngn
   ```

2. In this folder, create a file named `.env` with the address that people will open:

   ```bash
   PUBLIC_URL=https://chat.example.com
   ```

   To try it only on this computer, leave the file out. The address is then <http://localhost:8080>.

3. Build and start it. The first time takes a few minutes:

   ```bash
   docker compose up -d --build
   ```

   A published version also has a finished image, and its notes say the name. With that name in `.env`, such as `WORKNGN_IMAGE=ghcr.io/workngn/workngn:0.1.0`, nothing is built: run `docker compose pull && docker compose up -d` instead.

4. If people outside this computer will use the server, it needs `https`. Follow [Offer https](#offer-https) before you open the address.

5. Read the latest setup code. Skip this step with `OPEN_SIGN_UP=true`. Anyone can then create an account without a code or an invite link.

   ```bash
   docker compose logs server
   ```

6. Open the address. Fill in the form, including "Setup code" if asked, and choose "Create account". If you restart the server before anyone has an account, read the new code first.

7. Name your workspace and choose "Create workspace". Open "Members" and choose "Create invite link". By default, a new person needs an invite link.

Whoever can run the server commands can administer it. The first account has no special rights on the page. Whoever creates a workspace owns it.

## Offer https

The server listens only on the computer it runs on, without encryption. Put a program in front of it that offers `https`. With [Caddy](https://caddyserver.com/docs/install), this is the whole `Caddyfile`. On Linux, it's `/etc/caddy/Caddyfile`:

```
chat.example.com {
	reverse_proxy 127.0.0.1:8080
}
```

Then run `sudo systemctl reload caddy`. Caddy gets the certificate by itself, if your address leads to this computer and the ports 80 and 443 are open to the internet.

With another program, let it pass on live connections (WebSocket), set `X-Forwarded-Proto`, and add the visitor's address at the end of `X-Forwarded-For`.

Then tell the server to believe that program. Otherwise visitors behind it share one limit of 20 failed sign-ins. In Docker, the program appears under an address of Docker's own. This shows it:

```bash
docker network inspect workngn_outside --format '{{(index .IPAM.Config 0).Gateway}}'
```

Write it into `.env`, such as `TRUSTED_PROXIES=172.18.0.1`, and run `docker compose up -d`. Look again after `docker compose down`, because the address can change. Trust only your proxy. Anyone you trust can tell the server which address to count. Do this only while `ADDRESS` is `127.0.0.1`, as it is without a change. [Behind a proxy](settings.md#behind-a-proxy) says why.

## The runner, for agents

To connect a computer from the browser, you need `workbench-runner` on it. On "Connect a computer", open "How to get the runner". For a numbered release it lists the Mac and Linux files, such as `workngn-runner-0.1.0-macos-arm64.tar.gz`. Give your team the matching file and `SHA256SUMS`. [The runner's own guide](../deploy/runner.md) is in each file.

**Without such a file,** build it on the computer itself, from the same folder, with [Go](https://go.dev/dl/):

```bash
go build -o bin/workbench-runner ./cmd/runner
```

Use the full path to `bin/workbench-runner` in place of `workbench-runner`. This build can connect your computer but can't start a real coding tool.

## Settings

They go into `.env`, one on each line. Run `docker compose up -d` after a change. [Settings](settings.md) explains each one: `PUBLIC_URL`, `OPEN_SIGN_UP`, `MAIL_SERVER`, `MAIL_FROM`, `MAIL_USER`, `MAIL_PASSWORD`, `AI_LOCAL_SERVICES`, `TOOLS_LOCAL_ADDRESSES`, `TRUSTED_PROXIES` and `FILES_LIMIT_GB`.

- **To try email,** ask for a link with "Forgot your password?" for your own account. If none comes, the reason is in the log after about two minutes. `localhost` as `MAIL_SERVER` doesn't lead to this computer, because the server runs in a container.
- **Put a password in single quotes,** such as `MAIL_PASSWORD='pa$word'`. Otherwise `$` has a meaning of its own.
- `ADDRESS` sets the host IP and port that Compose forwards to port 8080 in the container. It defaults to `127.0.0.1:8080`. Another IP can expose unencrypted traffic. An invalid mapping or a port already in use prevents startup. If another program already uses 8080, set `ADDRESS=127.0.0.1:8090` and point your proxy at that port. For a local trial without a proxy, set `PUBLIC_URL=http://localhost:8090` too.

## Back up

```bash
(umask 077; set -o noclobber; docker compose run --rm -T server backup > workngn-$(date +%F-%H%M).tar)
```

This also works while the server is stopped. The database then keeps running afterwards, and `docker compose down` stops it. If the file already exists, it stops and never writes over an older backup.

People can go on working meanwhile. The backup takes the database and list of uploads from one moment. It copies the files it can still find. At the end it says "The backup is complete". If it says instead how many uploaded files are missing, keep it too: everything else is in it, but the server couldn't find those files any more. Perhaps an older backup has them. If it says neither, delete only the unfinished file.

- **Keep it somewhere else,** not only on this computer.
- **Protect it.** It isn't encrypted, and private conversations are in it too.
- **The keys of AI services are encrypted.** The key that opens them stays in `workngn_secrets`. If you restore without it, owners enter their AI keys again.
- **Your settings in `.env` aren't in it.** Keep a copy of that file too.
- **Try it once.** Restore a backup on another computer before you need one.

## Restore

Restore into an empty database. If the backup lists uploads, the files folder must be empty too. The server must support the backup format and the database changes in the backup.

On a new computer, do steps 1 and 2 of [Install](#install). Use your backup's name. Start the server only if the restore succeeds:

```bash
BACKUP=workngn-2026-12-25-0930.tar
docker compose build &&
docker compose run --rm -T server restore < "$BACKUP" &&
docker compose up -d
```

Write the name of your backup in the first line. If something fails, the server doesn't start. A damaged or cut-off backup is refused. If the server can't tell whether the database was restored, it leaves the files in place.

**On the same computer,** the old data has to go first. Make another backup of it too, even if something is wrong with it, and **keep the older ones.** If it says how many files are missing, look for them in an older backup before you delete anything. If it says neither that nor "The backup is complete", go on only if you have an older one that is complete. This looks first whether the backup that you want to restore is whole. Then it deletes every message and file on this server, and nothing brings them back except a backup:

```bash
BACKUP=workngn-2026-12-25-0930.tar
docker compose build &&
docker compose run --rm -T --no-deps server check-backup < "$BACKUP" &&
docker compose down &&
docker volume rm workngn_database workngn_files
```

Then restore as above. If you use `TRUSTED_PROXIES`, look at Docker's address again, because it may have changed: [Offer https](#offer-https).

## Upgrade

Upgrade the server first, then the runners. An older server may not understand requests from a newer runner.

1. Make a backup, as above, and note its name. **Without one, you may have no way back:** a new version can change the database, and older versions then refuse to start with it.
2. Get the new version of the project's files, for example with `git pull`. If they come in a new folder, copy your `.env` into it.
3. Run `docker image ls workngn` and note the image ID for the tag `latest`.
4. Build and start the server. The start updates the database by itself. People can't use the server for a moment, and their pages connect again:

   ```bash
   docker compose build --pull --no-cache &&
   docker compose pull database &&
   docker compose up -d
   ```

   The first two commands also fetch the newest repairs of the system inside the containers. Without `--no-cache`, Docker reuses what it built before.

   With a finished image, write the new version's name into `.env` first, such as `WORKNGN_IMAGE=ghcr.io/workngn/workngn:0.2.0`. Then run `docker compose pull && docker compose up -d` instead. With the old name, the old version keeps running.

5. Check that `docker compose ps` shows the server as "healthy".
6. Update the runner on each computer to the same version and check that it reconnects.

**Do step 4 once a month, also without a new version.** Make a backup first. The system inside the containers gets repairs of security holes more often than Workngn gets a new version.

**Free disk space only after the new version works.** Each build can leave an old image of about 70 MB. Run `docker image ls workngn` again. If the ID for `latest` has changed, replace `IMAGE_ID` below with the old ID from step 3. Docker removes only that image. Your data stays in the volumes. If it says "No such image", Docker has already removed it by itself.

```bash
docker image rm IMAGE_ID
```

To go back, get the old files again and run `docker compose build`, because otherwise the new program goes on. Then restore the backup from step 1 [as on the same computer](#restore). One that was made after the upgrade doesn't work with the old version. What people wrote since then is lost.

If the new version needs another main version of Postgres, it doesn't start, and your data stays as it is. Then follow [To a new Postgres](#to-a-new-postgres).

## To a new Postgres

Workngn's database is Postgres 19 since 2026-12-25. Before, it was 18. Postgres can't read the data of another main version, so it has to move once, through a backup. If your server still has data from 18, the new version doesn't start. It changes nothing, and `docker compose logs prepare` says so.

People can't use the server meanwhile. Do this **with the old files** of the project. If you already have the new ones, get the old ones back first and run `docker compose build`, because otherwise the new program goes on. Your data still works with them.

1. Stop the page, so that nobody writes something that the backup misses:

   ```bash
   docker compose stop server
   ```

2. [Make a backup](#back-up) and note its name. **Go on only if it says "The backup is complete",** or how many uploaded files are missing. The server doesn't find those today either, and everything else moves.
3. Stop everything, and keep a copy of the old data too. **Go on only if it says "Both copies are complete":**

   ```bash
   docker compose down &&
   docker run --rm -v workngn_database:/from:ro -v workngn_database_18:/to alpine sh -c '[ -z "$(ls -A /to)" ] || { echo "There is something in workngn_database_18 already."; exit 1; }; cp -a /from/. /to/' &&
   docker run --rm -v workngn_files:/from:ro -v workngn_files_18:/to alpine sh -c '[ -z "$(ls -A /to)" ] || { echo "There is something in workngn_files_18 already."; exit 1; }; cp -a /from/. /to/' &&
   echo "Both copies are complete."
   ```

   If it stopped halfway, or says that there is something already, a part of an older try may be left. As long as you haven't done step 5, your data is still in its old place. Then delete the copies with `docker volume rm -f workngn_database_18 workngn_files_18`, and do this step again.

4. Now get the new version of the project's files. If they come in a new folder, copy your `.env` into it.
5. Look whether the backup is whole, remove the old data, and restore the backup into the new Postgres. Write the name of your backup in the first line:

   ```bash
   BACKUP=workngn-2026-12-25-0930.tar
   docker compose build &&
   docker compose run --rm -T --no-deps server check-backup < "$BACKUP" &&
   docker compose down &&
   docker volume rm -f workngn_database workngn_files &&
   docker compose run --rm -T server restore < "$BACKUP" &&
   docker compose up -d
   ```

   If something fails, the server doesn't start, and nothing after it happens. Repair what it says, and run all of it again.

6. Look whether everything is there. If it is, make a new backup. Some days later, remove the copies with `docker volume rm workngn_database_18 workngn_files_18`.

**The way back,** if something is wrong: get the old files again, and restore the backup from step 2 with them. What people wrote since then is lost:

```bash
BACKUP=workngn-2026-12-25-0930.tar
docker compose build &&
docker compose down &&
docker volume rm -f workngn_database workngn_files &&
docker compose run --rm -T server restore < "$BACKUP" &&
docker compose up -d
```

If that fails too, the copies from step 3 still have everything. With the old files, run this. Docker then warns that the volumes weren't created by it, and that's fine:

```bash
docker compose build &&
docker compose down &&
docker volume rm -f workngn_database workngn_files &&
docker run --rm -v workngn_database_18:/from:ro -v workngn_database:/to alpine sh -c '[ -z "$(ls -A /to)" ] || { echo "There is something in workngn_database already."; exit 1; }; cp -a /from/. /to/' &&
docker run --rm -v workngn_files_18:/from:ro -v workngn_files:/to alpine sh -c '[ -z "$(ls -A /to)" ] || { echo "There is something in workngn_files already."; exit 1; }; cp -a /from/. /to/' &&
docker compose up -d
```

**Tried on 2026-12-25** with a small server, on a Mac with Docker Desktop: moving, both ways back, a wrong name of the backup, a damaged backup and a half copy.

## Commands

| What | Command |
|---|---|
| Is it running? | `docker compose ps` |
| What did the server say? | `docker compose logs server` |
| Help someone who forgot their password | `docker compose exec server workngn reset-link ana@example.com` |
| Stop it, and keep everything | `docker compose down` |

**Never add `-v` to `docker compose down`.** It deletes every message and file.

## Where things are

| Volume | What's in it |
|---|---|
| `workngn_database` | Everything that people write |
| `workngn_files` | The files they upload |
| `workngn_password` | The database's password. The first start creates it |
| `workngn_secrets` | The key that encrypts the keys of AI services. The first start creates it |

The first start creates the database password and keeps it out of the log. Neither program runs as root. The database uses only Docker's internal network, which it shares with the server.
