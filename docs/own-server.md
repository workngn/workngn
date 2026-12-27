# Your own server

**There is no release yet, so don't use it for important data.** Until version 0.1 is public, you can only [build it from the code](#build-it-from-the-code).

How to run Workngn for your team on a computer of your own. Everything is in one small file, `compose.yaml`: the server with the page, and its Postgres database. The server sends no usage data to anyone.

**Tried on 2026-12-25,** on Linux (Debian 13 and Ubuntu 24.04, on ARM) and on a Mac with Docker Desktop: installing, `https` with Caddy, email, a backup, restoring it, an upgrade and the way back. The Linux servers ran inside Docker. On 2026-12-26, all of it also worked on Ubuntu 24.04 on x86-64, at GitHub. **Not tried yet:** a real address with a public certificate.

## Install

You need a computer with [Docker](https://docs.docker.com/engine/install/) and its Compose plugin, in a current version. You don't need the code. On Linux, only root may use Docker: put `sudo` in front of every `docker` command here.

**On a server that you rent,** 2 GB of memory are enough, also to build Workngn from the code. Before step 4, let your address lead to the server, with an A record at the company where you have the domain. In the server's firewall, open the ports 22 (for you), 80 and 443. Leave 8080 closed: Workngn answers there only on the server itself.

1. Make an empty folder, go into it, and get the small file. **This works once version 0.1 is public:**

   ```bash
   curl -fLO https://github.com/workngn/workngn/releases/latest/download/compose.yaml
   ```

2. In this folder, create a file named `.env` with the address that people will open:

   ```bash
   PUBLIC_URL=https://chat.example.com
   ```

   To try it only on this computer, leave the file out. The address is then <http://localhost:8080>.

3. Start it. The first time, Docker fetches the finished server and the database:

   ```bash
   docker compose up -d --wait
   ```

   The command ends when the server is ready. If it ends with an error, see [If it doesn't start](#if-it-doesnt-start).

4. If people outside this computer will use the server, it needs `https`. Follow [Offer https](#offer-https) before you open the address.

5. Find the link for the first account. Skip this step with `OPEN_SIGN_UP=true`. Anyone can then create an account without a code or an invite link.

   ```bash
   docker compose logs server
   ```

6. Open the last link after "Open this link to create the first one", fill in the form, and choose "Create account". The link works for one account. If you restart the server before that, use the new link. You can also open the address by hand and type the "Setup code" that stands below the link.

7. Name your workspace and choose "Create workspace". An example opens, and you can go on from there. At an address only this computer can reach, such as `localhost`, Workngn skips the invite page. Otherwise choose "Copy link" and then "Go on", or "Not now". You can make a link later under "Members", with "Create invite link". By default, a new person needs one.

Whoever can run the server commands can administer it. The first account has no special rights on the page. Whoever creates a workspace owns it.

### Build it from the code

You also need [Git](https://git-scm.com/downloads). Instead of step 1, get the code and go into its folder:

```bash
git clone https://github.com/workngn/workngn.git
cd workngn
```

Do step 2 there. Then build and start it, instead of step 3. The first time takes a few minutes:

```bash
docker compose up -d --build --wait
```

Go on with step 4. Both ways keep the data in the same place, so you can change from one to the other later. Make a [backup](#back-up) first.

## If it doesn't start

`docker compose ps -a` shows which part has a problem, and `docker compose logs` says why. After a repair, run `docker compose up -d --wait` again. Your data stays.

| What you see | What to do |
|---|---|
| `address already in use` or `port is already allocated` | Another program or container uses port 8080. Write another one into `.env`, such as `ADDRESS=127.0.0.1:8090`. Without `https`, add `PUBLIC_URL=http://localhost:8090` |
| `workngn-server-1 is unhealthy` | Often a wrong setting in `.env`. `docker compose logs server` names it |
| `No space left on device` | Make space on the disk. If the server was already running, it goes on by itself |
| `database unavailable` in the log | The database is stopped or restarting. `docker compose logs database` says why |
| `That isn't the setup code` | Each start makes a new link and a new code until someone has an account. The last ones in `docker compose logs server` count |
| The address doesn't open from another computer | The server answers only on its own computer until you [offer https](#offer-https) |

**If somebody says that something failed,** look for it in the server's log. Each line has the time, the `kind`, the cause and what to do next. For example, this shows all failed uploads:

```bash
docker compose logs server | grep kind=upload
```

Other kinds are `mail`, `ai`, `tool`, `computer`, `export`, `invitation`, `slow`, `health` and `request`. The same problem is written once a minute at most, and then how often it came back. The lines don't hold messages, names, addresses or keys.

**If the very first start was cut off,** by a power cut for example, and the log says `pg_control` or `no pg_hba.conf entry`, the database is only half made. Start again with an empty one. **Do this only if nobody ever had an account on this server,** because it deletes every message:

```bash
docker compose down &&
docker volume rm -f workngn_database &&
docker compose up -d --wait
```

## Offer https

The server listens only on the computer it runs on, without encryption. Put a program in front of it that offers `https`. With [Caddy](https://caddyserver.com/docs/install), this is the whole `Caddyfile`. On Linux, it's `/etc/caddy/Caddyfile`. Replace everything in it, for example with `sudo nano /etc/caddy/Caddyfile`:

```
chat.example.com {
	reverse_proxy 127.0.0.1:8080
}
```

Then run `sudo systemctl reload caddy`. Caddy gets the certificate by itself, if your address leads to this computer and the ports 80 and 443 are open to the internet. If the page doesn't open after a minute, `sudo journalctl -u caddy --since -10min` says why.

Caddy does the rest by itself. Set up another program, also called a proxy, so that it:

- passes on live connections (WebSocket), and leaves a quiet one open for at least 60 seconds. The server gives a sign of life every 25 seconds
- passes on the host exactly as the browser sent it (`Host`), without adding or removing a port. Otherwise the page opens, but new messages come late
- allows uploads of at least 25 MB, the most that one file can have
- sets `X-Forwarded-Proto`, and adds the visitor's address at the end of `X-Forwarded-For`

For nginx, this does all of it. Replace the name, the two paths of your certificate, and the port if you changed it:

```
server {
	listen 443 ssl;
	server_name chat.example.com;
	ssl_certificate /path/to/certificate.pem;
	ssl_certificate_key /path/to/key.pem;

	client_max_body_size 25m;

	location / {
		proxy_pass http://127.0.0.1:8080;
		proxy_http_version 1.1;
		proxy_set_header Upgrade $http_upgrade;
		proxy_set_header Connection "upgrade";
		proxy_set_header Host $http_host;
		proxy_set_header X-Forwarded-Proto $scheme;
		proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
		proxy_read_timeout 60s;
	}
}
```

`sudo nginx -t` checks the file, and `sudo systemctl reload nginx` starts using it.

Then tell the server to believe that program. Otherwise visitors behind it share one limit of 20 failed sign-ins. In Docker, the program appears under an address of Docker's own. This shows it:

```bash
docker network inspect workngn_outside --format '{{(index .IPAM.Config 0).Gateway}}'
```

Write it into `.env`, such as `TRUSTED_PROXIES=172.18.0.1`, and run `docker compose up -d --wait`. Look again after `docker compose down`, because the address can change. Trust only your proxy. Anyone you trust can tell the server which address to count. Do this only while `ADDRESS` is `127.0.0.1`, as it is without a change. [Behind a proxy](settings.md#behind-a-proxy) says why.

## The runner, for agents

To connect a computer from the browser, you need `workngn-runner` on it. On "Connect a computer", open "How to get the runner". For a numbered release it links the release with the same version and lists its Mac and Linux files, such as `workngn-runner-0.1.0-macos-arm64.tar.gz`. `SHA256SUMS` is there too. [The runner's own guide](../deploy/runner.md) is in each file.

**Without such a file,** build it on the computer itself, from a folder with the [code](#build-it-from-the-code), with [Go](https://go.dev/dl/):

```bash
go build -o bin/workngn-runner ./cmd/runner
```

Use the full path to `bin/workngn-runner` in place of `workngn-runner`. This build can connect your computer but never starts a real coding tool.

## Settings

They go into `.env`, one on each line. Run `docker compose up -d --wait` after a change. If a setting is wrong, it fails, and `docker compose logs server` names the setting. [Settings](settings.md) explains each one: `PUBLIC_URL`, `OPEN_SIGN_UP`, `MAIL_SERVER`, `MAIL_FROM`, `MAIL_USER`, `MAIL_PASSWORD`, `AI_LOCAL_SERVICES`, `TOOLS_LOCAL_ADDRESSES`, `TRUSTED_PROXIES` and `FILES_LIMIT_GB`.

- **To try email,** ask for a link with "Forgot your password?" for your own account. If none comes, the reason is in the log, after a few minutes at the latest. `localhost` as `MAIL_SERVER` doesn't lead to this computer, because the server runs in a container. Some companies that rent out servers block the ports 25 and 465. Use port 587 there.
- **Put a password in single quotes,** such as `MAIL_PASSWORD='pa$word'`. Otherwise `$` has a meaning of its own.
- `ADDRESS` sets the host IP and port that Compose forwards to port 8080 in the container. It defaults to `127.0.0.1:8080`. Another IP can expose unencrypted traffic. An invalid mapping or a port already in use prevents startup. If another program already uses 8080, set `ADDRESS=127.0.0.1:8090` and point your proxy at that port. For a local trial without a proxy, set `PUBLIC_URL=http://localhost:8090` too.

## Back up

```bash
(umask 077; set -o noclobber; docker compose run --rm -T server backup > workngn-$(date +%F-%H%M).tar)
```

This also works while the server is stopped. The database then keeps running afterwards, and `docker compose down` stops it. If the file already exists, it stops and never writes over an older backup.

People can go on working meanwhile. The backup shows one moment: when it began. What people write or upload later comes into the next one. Only an upgrade has to wait until the backup is done.

At the end it says "The backup is complete". If it says instead how many uploaded files are missing, keep it too: everything else is in it, but the server couldn't find those files any more. Perhaps an older backup has them. Files that people deleted while the backup was made are counted on a line of their own, and that's no fault. If it says neither, the backup is unfinished. Don't use it to restore.

- **Keep it somewhere else,** not only on this computer.
- **Protect it.** It isn't encrypted, and private conversations are in it too.
- **The server's encryption key isn't in it.** It stays in the volume `workngn_secrets`, so don't delete that. A new computer makes a key of its own. After a restore there, owners must enter the keys for AI services and connected tools again.
- **A deleted workspace stays in older backups.** The server deletes it for good after 30 days, but every backup from before still holds all of it. Delete those backups too if it has to be gone. Restoring one brings the workspace back.
- **A deleted account stays in older backups too,** with its name, email address and password hash. Restoring one brings the account back.
- **Your settings in `.env` aren't in it.** Keep a copy of that file too.
- **Try it once.** Restore a backup on another computer before you need one.

### Every night

Save this as `backup.sh` beside `compose.yaml`, and put that folder into the second line:

```bash
#!/bin/bash
cd /srv/workngn || exit 1
set -eC
umask 077
name=workngn-$(date +%F-%H%M%S).tar
docker compose run --rm -T server backup > "$name.part"
docker compose run --rm -T --no-deps server check-backup < "$name.part"
mv "$name.part" "$name"
```

It stops at the first command that fails. So a file that ends in `.tar` was checked, and one that ends in `.part` is broken and can be deleted. On Linux, add this line with `sudo crontab -e`. It starts at 03:30 and keeps what the commands say:

```text
30 3 * * * bash /srv/workngn/backup.sh >> /srv/workngn/backup.log 2>&1
```

**Look for the file, not for an error.** If the computer was off, nothing ran and nothing complains. This lists the good backups of the last 25 hours, and says so if there is none. Run it in the same folder, best from another program that reminds you:

```bash
find . -maxdepth 1 -name 'workngn-*.tar' -mmin -1500 | grep . || echo "No good backup since yesterday."
```

A backup with missing files counts as good. `backup.log` says how many are missing.

## Restore

Restore into an empty database. If the backup lists uploads, the files folder must be empty too. The server must support the backup format and the database changes in the backup.

On a new computer, do steps 1 and 2 of [Install](#install). Copy the backup there and put its name below. Don't start the server first:

```bash
BACKUP=workngn-2026-12-25-0930.tar
docker compose build &&
docker compose run --rm -T --no-deps server check-backup < "$BACKUP" &&
docker compose run --rm -T server restore < "$BACKUP" &&
docker compose up -d --wait
```

Write the name of your backup in the first line. With the small file, `docker compose build` says "No services to build", here and below. That's fine. If something fails, the server doesn't start. A damaged or cut-off backup is refused. If the server can't tell whether the database was restored, it leaves the files in place.

**On the same computer,** make another backup of the current data, even if something is wrong with it. Keep the older backups too. If the new backup reports missing uploads, look for them in the older ones before deleting anything. If it fails, don't rely on it.

First check the backup you want to restore. Put its name in the first line and keep using the same terminal.

```bash
BACKUP=workngn-2026-12-25-0930.tar
docker compose build &&
docker compose run --rm -T --no-deps server check-backup < "$BACKUP"
```

Read the whole result, and go on only if it says "The backup is whole". **Look for a line that starts with "Warning: files that were already missing".** It counts the uploads that this backup doesn't have. Look for them in an older backup before you decide to go on without them.

**The next commands delete every message and uploaded file on this server.** Only what is in the backup comes back. The commands check the backup again before they stop the server. If nothing happens, repeat the check above:

```bash
[ -s "$BACKUP" ] &&
docker compose run --rm -T --no-deps server check-backup < "$BACKUP" &&
docker compose down &&
docker volume rm -f workngn_database workngn_files &&
docker compose run --rm -T server restore < "$BACKUP" &&
docker compose up -d --wait
```

If you use `TRUSTED_PROXIES`, look at Docker's address again, because it may have changed: [Offer https](#offer-https).

## Upgrade

Upgrade the server first, then the runners. An older server may not understand requests from a newer runner.

1. Make a backup, as above, and note its name. **Without one, you may have no way back:** a new version can change the database, and older versions then refuse to start with it.
2. Get the new version and start it. The start updates the database by itself. People can't use the server for a moment, and their pages connect again.

   **With the small file,** note your version first: `compose.yaml` has it in the line with `ghcr.io`. Then get the newest file:

   ```bash
   curl -fLO https://github.com/workngn/workngn/releases/latest/download/compose.yaml &&
   docker compose pull &&
   docker compose up -d --wait
   ```

   **With the code,** get the new version of the project's files, for example with `git pull`. If they come in a new folder, copy your `.env` into it. Run `docker image ls workngn` and note the image ID for the tag `latest`. Then build and start it:

   ```bash
   docker compose build --pull --no-cache &&
   docker compose pull database &&
   docker compose up -d --wait
   ```

   The first two commands also fetch the newest repairs of the system inside the containers. Without `--no-cache`, Docker reuses what it built before.

   If the command ends with `is unhealthy`, `docker compose logs server` says why. A change of the database that failed is undone, and the ones before it stay. Repair what the log names, and run `docker compose up -d --wait` again: it goes on where it stopped, also after a power cut. If you can't repair it, go back as below. An open page says "The server can't be reached. Trying again…" meanwhile, and keeps messages that weren't sent.

3. Once the server is healthy, update the runner on each computer to the same version and check that it reconnects.

**Do step 2 once a month, also without a new version.** Make a backup first. The system inside the containers gets repairs of security holes more often than Workngn gets a new version. With the small file, you get those of the database this way. Those of the server come with its next version.

**Free disk space only after the new version works.** Each version can leave an old image of about 70 MB. Your data stays in the volumes. With the small file, remove the image of the version that you noted, such as `docker image rm ghcr.io/workngn/workngn:0.1.0`. With the code, run `docker image ls workngn` again. If the ID for `latest` has changed, replace `IMAGE_ID` below with the old ID from step 2. Docker removes only that image. If it says "No such image", Docker has already removed it by itself.

```bash
docker image rm IMAGE_ID
```

What Docker keeps from building needs far more space, a gigabyte and more. `docker builder prune` removes it, also that of other projects on this computer. Your data stays, and only the next build takes longer.

To go back, get the old files again. For the small file, put the old version into the address: `curl -fLO https://github.com/workngn/workngn/releases/download/v0.1.0/compose.yaml`. Then do everything under "On the same computer" in [Restore](#restore), with the backup from step 1. A backup made after the upgrade may not work with the old version. What people wrote since then is lost.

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
   docker volume inspect workngn_database workngn_files > /dev/null &&
   docker run --rm -v workngn_database:/from:ro -v workngn_database_18:/to alpine sh -c '[ -z "$(ls -A /to)" ] || { echo "There is something in workngn_database_18 already."; exit 1; }; cp -a /from/. /to/' &&
   docker run --rm -v workngn_files:/from:ro -v workngn_files_18:/to alpine sh -c '[ -z "$(ls -A /to)" ] || { echo "There is something in workngn_files_18 already."; exit 1; }; cp -a /from/. /to/' &&
   echo "Both copies are complete."
   ```

   If it stopped halfway, or says that there is something already, a part of an older try may be left. As long as you haven't done step 6, your data is still in its old place. Then delete the copies with `docker volume rm -f workngn_database_18 workngn_files_18`, and do this step again.

4. Now get the new version of the project's files. If they come in a new folder, copy your `.env` into it.
5. Check the backup from step 2 with the new version. Write its name in the first line and stay in this terminal.

   ```bash
   BACKUP=workngn-2026-12-25-0930.tar
   docker compose build &&
   docker compose run --rm -T --no-deps server check-backup < "$BACKUP"
   ```

   Read the result as in [Restore](#restore), and look for the same warning.

6. **This deletes the old database and all uploads.** Continue only after checking the backup and confirming both copies are complete.

   ```bash
   [ -s "$BACKUP" ] &&
   docker compose run --rm -T --no-deps server check-backup < "$BACKUP" &&
   docker compose down &&
   docker volume rm -f workngn_database workngn_files &&
   docker compose run --rm -T server restore < "$BACKUP" &&
   docker compose up -d --wait
   ```

   If something fails, the server doesn't start, and nothing after it happens. Repair what it says, and do steps 5 and 6 again.

7. Look whether everything is there. If it is, make a new backup. Some days later, remove the copies with `docker volume rm workngn_database_18 workngn_files_18`.

**The way back.** Get the old project files again. The old version can't check a backup, so use the one from step 2 only if step 5 said "The backup is whole". Enter its name below and stay in this terminal.

```bash
BACKUP=workngn-2026-12-25-0930.tar
docker compose build
```

Go on only if that worked. **This deletes the current database and uploads.** What people wrote since the move is lost.

```bash
[ -s "$BACKUP" ] &&
docker compose down &&
docker volume rm -f workngn_database workngn_files &&
docker compose run --rm -T server restore < "$BACKUP" &&
docker compose up -d --wait
```

If that fails too, the copies from step 3 still have everything, if you saw "Both copies are complete" and haven't removed them. This way doesn't need the backup. Use the old files here too.

**This deletes the current database and uploads and replaces them with the copies from step 3.** Docker then warns that the volumes weren't created by it, and that's fine:

```bash
docker volume inspect workngn_database_18 workngn_files_18 > /dev/null &&
docker compose build &&
docker compose down &&
docker volume rm -f workngn_database workngn_files &&
docker run --rm -v workngn_database_18:/from:ro -v workngn_database:/to alpine sh -c '[ -z "$(ls -A /to)" ] || { echo "There is something in workngn_database already."; exit 1; }; cp -a /from/. /to/' &&
docker run --rm -v workngn_files_18:/from:ro -v workngn_files:/to alpine sh -c '[ -z "$(ls -A /to)" ] || { echo "There is something in workngn_files already."; exit 1; }; cp -a /from/. /to/' &&
docker compose up -d --wait
```

**Tried on 2026-12-25** with a small server, on a Mac with Docker Desktop: moving, both ways back, a wrong name of the backup, a damaged backup and a half copy. Moving and both ways back again on 2026-12-26, on Linux (ARM, inside Docker).

## Commands

| What | Command |
|---|---|
| Is it running? | `docker compose ps` |
| What did the server say? | `docker compose logs server` |
| Help someone who forgot their password | `docker compose exec server workngn reset-link ana@example.com` |
| Stop it, and keep everything | `docker compose down` |

The link for a new password needs `PUBLIC_URL` in `.env`. If you left the file out for a try on this computer, create it with the line `PUBLIC_URL=http://localhost:8080` and run `docker compose up -d --wait`. Send the link only to that person. It works once, for an hour.

**Never add `-v` to `docker compose down`.** It deletes every message and file.

## Where things are

| Volume | What's in it |
|---|---|
| `workngn_database` | Everything that people write |
| `workngn_files` | The files they upload |
| `workngn_password` | The database's password. The first start creates it |
| `workngn_secrets` | The key that encrypts the keys of AI services and connected tools. The first start creates it |

The first start creates the database password and keeps it out of the log. Neither program runs as root. The database uses only Docker's internal network, which it shares with the server.
