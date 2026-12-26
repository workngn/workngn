---

title: Back up, restore and upgrade
summary: Keep a backup, bring it back on a new server, and move to a new version.
group: server
order: 4
---

If you chose ["Use it on this computer"](/docs/own-computer/) in the Mac app, choose "Backups…" in the Workngn menu to save or open a backup. The commands below are for a team server.

**Tried on 2026-12-25,** on Linux (Debian 13 and Ubuntu 24.04, on ARM) and on a Mac with Docker Desktop. On Linux, put `sudo` in front of every `docker` command here.

A backup is the database and the uploaded files together, in one file. Run the commands in the folder with `compose.yaml`.

## Back up

```bash
(umask 077; set -o noclobber; docker compose run --rm -T server backup > workngn-$(date +%F-%H%M).tar)
```

This also works while the server is stopped. The database then keeps running afterwards, and `docker compose down` stops it. If the file already exists, it stops and never writes over an older backup.

People can go on working meanwhile. The backup takes the database and list of uploads from one moment. It copies the files it can still find. At the end it says "The backup is complete". If it says instead how many uploaded files are missing, keep it too: everything else is in it, but the server couldn't find those files any more. Perhaps an older backup has them. If it says neither, the backup is unfinished. Don't use it to restore.

- **Keep it somewhere else,** not only on this computer.
- **Protect it.** It isn't encrypted, and private conversations are in it too.
- **The server's encryption key isn't in it.** It stays in the volume `workngn_secrets`, so don't delete that. A new computer makes a key of its own. After a restore there, owners must enter the keys for AI services and connected tools again.
- **Deleted workspaces and accounts stay in older backups.** Restoring one brings them back. Delete those backups too if something has to be gone for good.
- **Your settings in `.env` aren't in it.** Keep a copy of that file too.
- **Try it once.** Restore a backup on another computer before you need one.

## Restore

Restore into an empty database. If the backup lists uploads, the files folder must be empty too. The server must be of the same version as the backup or a newer one.

On a new computer, do steps 1 and 2 of [Install](/docs/install/). After the restore, set up `https` there too, and let your address lead to the new computer. Use your backup's name. Start the server only if the restore succeeds:

```bash
BACKUP=workngn-2026-12-25-0930.tar
docker compose build &&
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

**The next commands delete every message and uploaded file on this server.** Only what is in the backup comes back, also the passwords that people had then. The first line makes sure that this terminal still knows the backup's name. If nothing happens, do the check again:

```bash
[ -s "$BACKUP" ] &&
docker compose down &&
docker volume rm -f workngn_database workngn_files &&
docker compose run --rm -T server restore < "$BACKUP" &&
docker compose up -d --wait
```

If you use `TRUSTED_PROXIES`, look at Docker's address again, because it may have changed: [Https and settings](/docs/settings/).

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

   If the command ends with `is unhealthy`, read "If the upgrade fails" below.

3. Once the server is healthy, update the runner on each computer to the same version and check that it reconnects.

**Do step 2 once a month, also without a new version.** Make a backup first. The system inside the containers gets repairs of security holes more often than Workngn gets a new version. With the small file, you get those of the database this way. Those of the server come with its next version.

**Free disk space only after the new version works.** Each version can leave an old image of about 70 MB. Your data stays in the volumes. With the small file, remove the image of the version that you noted, such as `docker image rm ghcr.io/workngn/workngn:0.1.0`. With the code, run `docker image ls workngn` again. If the ID for `latest` has changed, replace `IMAGE_ID` below with the old ID from step 2. Docker removes only that image. If it says "No such image", Docker has already removed it by itself.

```bash
docker image rm IMAGE_ID
```

What Docker keeps from building needs far more space, a gigabyte and more. `docker builder prune` removes it, also that of other projects on this computer. Your data stays, and only the next build takes longer.

To go back, get the old files again. For the small file, put the old version into the address: `curl -fLO https://github.com/workngn/workngn/releases/download/v0.1.0/compose.yaml`. Then do everything under "On the same computer" in "Restore" above, with the backup from step 1. A backup made after the upgrade may not work with the old version. What people wrote since then is lost.

If the new version needs another main version of Postgres, it doesn't start, and your data stays as it is. Then follow "To a new Postgres" below.

## If the upgrade fails

People can't open Workngn then. A page that is still open says "The server can't be reached. Trying again…", and keeps messages that weren't sent.

`docker compose logs server` says why. Your data is still there: a change of the database that failed is undone, and the ones before it stay. So repair what the log names, and run `docker compose up -d --wait` again. It goes on where it stopped, also after a power cut.

If you can't repair it, go back to the old version with your backup, as described above. Without that backup, the old version may refuse to start and say "a newer version of this program has used this database".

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

   If it stopped halfway, or says that there is something already, a part of an older try may be left. As long as you haven't done step 6, your data is still in its old place. Then delete the copies with `docker volume rm -f workngn_database_18 workngn_files_18`, and do this step again.

4. Now get the new version of the project's files. If they come in a new folder, copy your `.env` into it.
5. Check the backup from step 2 with the new version. Write its name in the first line and stay in this terminal.

   ```bash
   BACKUP=workngn-2026-12-25-0930.tar
   docker compose build &&
   docker compose run --rm -T --no-deps server check-backup < "$BACKUP"
   ```

   Read the result as in "Restore" above, and look for the same warning.

6. **This deletes the old database and all uploads.** Continue only after checking the backup and confirming both copies are complete.

   ```bash
   [ -s "$BACKUP" ] &&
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
