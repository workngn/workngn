---

title: Back up, restore and upgrade
summary: Keep a backup, bring it back on a new server, and move to a new version.
group: server
order: 4
---

If you chose ["Use it on this computer"](/docs/own-computer/) in the Mac app, choose "Backups…" in the Workngn menu to save or open a backup. The commands below are for a team server.

**Tried on 2026-12-25,** on Linux (Debian 13 and Ubuntu 24.04, on ARM) and on a Mac with Docker Desktop. On Linux, put `sudo` in front of every `docker` command here.

A backup is the database and the uploaded files together, in one file. Run these commands in Bash beside `compose.yaml`. A restore brings back only what was saved. You lose later changes, including new passwords.

## Back up

```bash
(umask 077; set -o noclobber; docker compose run --rm -T server backup > workngn-$(date +%F-%H%M).tar)
```

This also works while the server is stopped. The database then keeps running afterwards, and `docker compose down` stops it. If the file exists, Bash stops before the backup. Wait until the next minute or choose another name.

People can go on working meanwhile. The backup shows one moment: when it began. What people write or upload later comes into the next one. Only an upgrade has to wait until the backup is done.

At the end it says "The backup is complete". If it says instead how many uploaded files are missing, keep it too: everything else is in it, but the server couldn't find those files any more. Perhaps an older backup has them. Files that people deleted while the backup was made are counted on a line of their own, and that's no fault. If it says neither, the backup is unfinished. Don't use it to restore.

- **Keep it somewhere else,** not only on this computer.
- **Protect it.** It isn't encrypted, and private conversations are in it too.
- **The server's encryption key isn't in it.** It stays in the volume `workngn_secrets`, so don't delete that. A new computer makes a key of its own. After a restore there, owners must reconnect AI services and tools.
- **Deleted workspaces and accounts stay in older backups.** Restoring one brings them back. Delete those backups too if something has to be gone for good.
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

Restore into an empty database. If the backup lists uploads, the files folder must be empty too. Use the same or a newer version. The server checks the backup format and database version.

On a new computer, do steps 1 and 2 of [Install](/docs/install/). Copy the backup there and put its name below. Don't start the server first.

```bash
BACKUP=workngn-2026-12-25-0930.tar
docker compose build &&
docker compose run --rm -T --no-deps server check-backup < "$BACKUP" &&
docker compose run --rm -T server restore < "$BACKUP" &&
docker compose up -d --wait
```

With the small file, "No services to build" is fine. Look for "The backup is whole", then a line that starts with "Restored the database" and a healthy server. Read any warning about missing files. Point your address here and set up [https](/docs/settings/).

If a command fails, the rest won't run. If the server can't tell whether the database was restored, it keeps the files. Check the database before trying again. If only startup failed, check the logs as under "If the upgrade fails".

**On the same computer,** make another backup of the current data, even if something is wrong with it. Keep the older backups too. If the backup fails, stop and keep the volumes. Look for missing uploads in older backups before deleting anything.

First check the backup you want to restore. This checks its contents without trying to load the database. Put its name in the first line and keep using the same terminal.

```bash
BACKUP=workngn-2026-12-25-0930.tar
docker compose build &&
docker compose run --rm -T --no-deps server check-backup < "$BACKUP"
```

Read the whole result, and go on only if it says "The backup is whole". **Look for a line that starts with "Warning: files that were already missing".** It counts the uploads that this backup doesn't have. Look for them in an older backup before you decide to go on without them.

**The next commands delete every message and uploaded file on this server.** Only what is in the backup comes back, also the passwords that people had then. Keep the same file and terminal. The commands check it again before stopping the server. If nothing happens, repeat the check above.

```bash
[ -s "$BACKUP" ] &&
docker compose run --rm -T --no-deps server check-backup < "$BACKUP" &&
docker compose down &&
docker volume rm -f workngn_database workngn_files &&
docker compose run --rm -T server restore < "$BACKUP" &&
docker compose up -d --wait
```

Expect the same restore message and healthy services as on a new computer. After any `docker compose down`, check `TRUSTED_PROXIES` again. Docker's address may have changed. See [Https and settings](/docs/settings/).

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

   **With the code,** get the new version of the project's files, for example with `git pull`. Check that the update finished without conflicts. In a new folder, bring `.env` too. Run `docker image ls workngn` and note the image ID for the tag `latest`. Then build and start it:

   ```bash
   docker compose build --pull --no-cache &&
   docker compose pull database &&
   docker compose up -d --wait
   ```

   The first two commands also fetch the newest repairs of the system inside the containers. Without `--no-cache`, Docker reuses what it built before.

   Expect both services to be healthy. If you see `is unhealthy`, read "If the upgrade fails" below.

3. Once the server is healthy, update the runner on each computer to the same version and check that it reconnects.

**Do step 2 once a month, also without a new version.** Make a backup first. The base images can get security fixes between releases. With the small file, you get those of the database this way. Those of the server come with its next version.

**Free disk space only after the new version works.** Each version can leave an old image of about 70 MB. Your data stays in the volumes. With the small file, remove the previous image only if the version changed, such as `docker image rm ghcr.io/workngn/workngn:0.1.0`. With the code, run `docker image ls workngn` again. If the ID for `latest` has changed, replace `IMAGE_ID` below with the old ID from step 2. Docker removes only that image. If it says "No such image" although the ID is right, Docker has already removed it by itself.

```bash
docker image rm IMAGE_ID
```

What Docker keeps from building needs far more space, a gigabyte and more. `docker builder prune` removes it, also that of other projects on this computer. Your data stays, and only the next build takes longer.

To go back, get the old files again. For the small file, put the old version into the address: `curl -fLO https://github.com/workngn/workngn/releases/download/v0.1.0/compose.yaml`. Then do everything under "On the same computer" in "Restore" above, with the backup from step 1. A backup made after the upgrade may not work with the old version. What people wrote since then is lost.

Before you delete anything there, save the current data with the version that runs now, and keep your `.env` and the backup from step 1 beside the old `compose.yaml`.

If the new version needs another main version of Postgres, it doesn't start, and your data stays as it is. Then follow "To a new Postgres" below.

## If the upgrade fails

People can't open Workngn then. A page that is still open says "The server can't be reached. Trying again…", and keeps messages that weren't sent.

`docker compose logs server` says why. Your data is still there: a change of the database that failed is undone, and the ones before it stay. So repair what the log names, and run `docker compose up -d --wait` again. It goes on where it stopped, also after a power cut.

If you can't repair it, go back to the old version with your backup, as described above. Without that backup, the old version may refuse to start and say "a newer version of this program has used this database".

## To a new Postgres

Workngn's database is Postgres 19 since 2026-12-25. Before, it was 18. Postgres can't read the data of another main version, so it has to move once, through a backup. If your server still has data from 18, the new version doesn't start. It changes nothing, and `docker compose logs prepare` says so.

People can't use the server meanwhile. Do this **with the old files** of the project. If you already have the new ones, get the old ones back and run `docker compose build`. Otherwise the new program goes on. Your data still works with the old one.

1. Stop the server. Wait for Docker to report it stopped so nobody writes after the backup.

   ```bash
   docker compose stop server
   ```

2. Make a backup, as above, and note its name. **Go on only if it says "The backup is complete",** or how many uploaded files are missing. The server doesn't find those today either, and everything else moves.
3. Stop everything, and keep a copy of the old data too. **Go on only if it says "Both copies are complete":**

   ```bash
   docker compose down &&
   docker volume inspect workngn_database workngn_files > /dev/null &&
   docker run --rm -v workngn_database:/from:ro -v workngn_database_18:/to alpine sh -c '[ -z "$(ls -A /to)" ] || { echo "There is something in workngn_database_18 already."; exit 1; }; cp -a /from/. /to/' &&
   docker run --rm -v workngn_files:/from:ro -v workngn_files_18:/to alpine sh -c '[ -z "$(ls -A /to)" ] || { echo "There is something in workngn_files_18 already."; exit 1; }; cp -a /from/. /to/' &&
   echo "Both copies are complete."
   ```

   If it stopped halfway, or says that there is something already, a part of an older try may be left. As long as you haven't done step 6, your data is still in its old place. Only if both copies belong to this attempt, remove them with `docker volume rm -f workngn_database_18 workngn_files_18`, and do this step again.

4. Now get the new version of the project's files. In a new folder, bring `.env` and the backup too.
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
   docker compose run --rm -T --no-deps server check-backup < "$BACKUP" &&
   docker compose down &&
   docker volume rm -f workngn_database workngn_files &&
   docker compose run --rm -T server restore < "$BACKUP" &&
   docker compose up -d --wait
   ```

   Fix any error. Repeat steps 5 and 6 only if the restore failed. If it succeeded but startup failed, see "If the upgrade fails".

7. Check messages and open an uploaded file. If both look right, make a new backup. Some days later, remove the copies (Docker lists both names) with `docker volume rm workngn_database_18 workngn_files_18`.

**The way back.** Get the old project files again. The old version can't check a backup, so use the one from step 2 only if step 5 said "The backup is whole". Enter its name below and stay in this terminal.

```bash
BACKUP=workngn-2026-12-25-0930.tar
docker compose build
```

Go on only if that worked. **This deletes the current database and uploads.** Everything since the move is lost.

```bash
[ -s "$BACKUP" ] &&
docker compose down &&
docker volume rm -f workngn_database workngn_files &&
docker compose run --rm -T server restore < "$BACKUP" &&
docker compose up -d --wait
```

If the restore itself fails, the copies from step 3 still have everything, if you saw "Both copies are complete" and haven't removed them. This way doesn't need the backup. Use the old files here too.

**This deletes the current database and uploads and replaces them with the copies from step 3.** Docker then warns that the volumes weren't created by it, and that's fine. Expect a healthy database and server.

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
