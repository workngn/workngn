---

title: Back up, restore and upgrade
summary: Keep a backup, bring it back on a new server, and move to a new version.
group: server
order: 4
---

**Tried on 2026-12-25,** on Linux (Debian 13 and Ubuntu 24.04, on ARM) and on a Mac with Docker Desktop. On Linux, put `sudo` in front of every `docker` command here.

A backup is the database and the uploaded files together, in one file.

## Back up

```bash
(umask 077; set -o noclobber; docker compose run --rm -T server backup > workngn-$(date +%F-%H%M).tar)
```

This also works while the server is stopped. The database then keeps running afterwards, and `docker compose down` stops it. If the file already exists, it stops and never writes over an older backup.

People can go on working meanwhile. The backup takes the database and list of uploads from one moment. It copies the files it can still find. If it doesn't say "The backup is complete", delete only the unfinished file. Even a complete backup can warn about missing files. Those files can't be restored from it.

- **Keep it somewhere else,** not only on this computer.
- **Protect it.** It isn't encrypted, and private conversations are in it too.
- **The keys of AI services are encrypted.** The key that opens them stays in `workngn_secrets`. If you restore without it, owners enter their AI keys again.
- **Your settings in `.env` aren't in it.** Keep a copy of that file too.
- **Try it once.** Restore a backup on another computer before you need one.

## Restore

Restore into an empty database. If the backup lists uploads, the files folder must be empty too. The server must support the backup format and the database changes in the backup.

On a new computer, do steps 1 and 2 of [Install](/docs/install/). Use your backup's name. Start the server only if the restore succeeds:

```bash
docker compose build
docker compose run --rm -T server restore < workngn-2026-12-25-0930.tar &&
docker compose up -d
```

A damaged or cut-off backup is refused. If the server can't tell whether the database was restored, it leaves the files in place.

**On the same computer,** the old data has to go first. Make another backup of it too, even if something is wrong with it, and **keep the older ones.** Check for missing files before you delete anything. If it doesn't say "The backup is complete", go on only if you have an older one that did. This deletes every message and file on this server, and nothing brings them back except a backup:

```bash
docker compose down
docker volume rm workngn_database workngn_files
```

Then restore as above. If you use `TRUSTED_PROXIES`, look at Docker's address again, because it may have changed: [Https and settings](/docs/settings/).

## Upgrade

Upgrade the server first, then the runners. An older server may not understand requests from a newer runner.

1. Make a backup, as above, and note its name. **Without one, you may have no way back:** a new version can change the database, and older versions then refuse to start with it.
2. Get the new version of the project's files, for example with `git pull`. If they come in a new folder, copy your `.env` into it.
3. Run `docker image ls workngn` and note the image ID for the tag `latest`.
4. Build and start the server. The start updates the database by itself. People can't use the server for a moment, and their pages connect again:

   ```bash
   docker compose up -d --build
   ```

5. Check that `docker compose ps` shows the server as "healthy".
6. Update the runner on each computer to the same version and check that it reconnects.

**Free disk space only after the new version works.** Each build can leave an old image of about 70 MB. Run `docker image ls workngn` again. If the ID for `latest` has changed, replace `IMAGE_ID` below with the old ID from step 3. Docker removes only that image. Your data stays in the volumes. If it says "No such image", Docker has already removed it by itself.

```bash
docker image rm IMAGE_ID
```

To go back, get the old files again, delete the two volumes and restore the backup from step 1. One that was made after the upgrade may not work with the old version. What people wrote since then is lost.

The database stays on Postgres 18.
