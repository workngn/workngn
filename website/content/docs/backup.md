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

People can go on working meanwhile. The backup takes the database and list of uploads from one moment. It copies the files it can still find. At the end it says "The backup is complete". If it says instead how many uploaded files are missing, keep it too: everything else is in it, but the server couldn't find those files any more. Perhaps an older backup has them. If it says neither, delete only the unfinished file.

- **Keep it somewhere else,** not only on this computer.
- **Protect it.** It isn't encrypted, and private conversations are in it too.
- **The keys of AI services are encrypted.** The key that opens them stays in `workngn_secrets`. If you restore without it, owners enter their AI keys again.
- **Your settings in `.env` aren't in it.** Keep a copy of that file too.
- **Try it once.** Restore a backup on another computer before you need one.

## Restore

Restore into an empty database. If the backup lists uploads, the files folder must be empty too. The server must support the backup format and the database changes in the backup.

On a new computer, do steps 1 and 2 of [Install](/docs/install/). Use your backup's name. Start the server only if the restore succeeds:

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

Then restore as above. If you use `TRUSTED_PROXIES`, look at Docker's address again, because it may have changed: [Https and settings](/docs/settings/).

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

5. Check that `docker compose ps` shows the server as "healthy".
6. Update the runner on each computer to the same version and check that it reconnects.

**Do step 4 once a month, also without a new version.** Make a backup first. The system inside the containers gets repairs of security holes more often than Workngn gets a new version.

**Free disk space only after the new version works.** Each build can leave an old image of about 70 MB. Run `docker image ls workngn` again. If the ID for `latest` has changed, replace `IMAGE_ID` below with the old ID from step 3. Docker removes only that image. Your data stays in the volumes. If it says "No such image", Docker has already removed it by itself.

```bash
docker image rm IMAGE_ID
```

To go back, get the old files again and run `docker compose build`, because otherwise the new program goes on. Then restore the backup from step 1, as above on the same computer. One that was made after the upgrade doesn't work with the old version. What people wrote since then is lost.

If the new version needs another main version of Postgres, it doesn't start, and your data stays as it is. Then follow "To a new Postgres" below.

## To a new Postgres

Workngn's database is Postgres 19 since 2026-12-25. Before, it was 18. Postgres can't read the data of another main version, so it has to move once, through a backup. If your server still has data from 18, the new version doesn't start. It changes nothing, and `docker compose logs prepare` says so.

People can't use the server meanwhile. Do this **with the old files** of the project. If you already have the new ones, get the old ones back first and run `docker compose build`, because otherwise the new program goes on. Your data still works with them.

1. Stop the page, so that nobody writes something that the backup misses:

   ```bash
   docker compose stop server
   ```

2. Make a backup, as above, and note its name. **Go on only if it says "The backup is complete",** or how many uploaded files are missing. The server doesn't find those today either, and everything else moves.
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
