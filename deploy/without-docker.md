# Workngn without Docker

This folder holds one program, `server`, with the web page inside. It runs on Linux and needs a Postgres database that you look after yourself: version 19, or 18. Your system may offer only an older one. [Postgres's own packages](https://www.postgresql.org/download/) have the newest.

To keep the server running on a computer with systemd, go straight to [Keep it running](#keep-it-running). It has every step. The next part starts it in a terminal, and it ends with that window.

## Start it in a terminal

Create an empty database first. If Postgres runs on the same computer, this makes one that belongs to you:

```bash
sudo -u postgres createuser "$USER"
sudo -u postgres createdb -O "$USER" -T template0 -E UTF8 workngn
```

Its address is then `postgres:///workngn?host=/var/run/postgresql`, without a password. For a Postgres on another computer, it looks like `postgres://name:password@db.example.com:5432/workngn`.

Generate a key once and keep it apart from your backups. Set the same values for every command, also for `migrate` and `backup`. Only `DATABASE_URL` is required for a basic server. Set `PUBLIC_URL` for email and reset links, `SECRETS_KEY` for AI services and `FILES_FOLDER` for uploads.

```bash
./server new-secrets-key
export SECRETS_KEY="..."
export DATABASE_URL="postgres://..."
export PUBLIC_URL="https://chat.example.com"
export FILES_FOLDER="/var/lib/workngn/files"
```

The server creates `FILES_FOLDER` if it may. In `/var/lib`, it may not, so make the folder first: `sudo install -d -m 700 -o "$USER" /var/lib/workngn/files`. Without this setting, nobody can upload or download files. If you leave out the folder, leave out `FILES_LIMIT_GB` too.

Now update the database and start. Do both again after every new version, always `migrate` before `serve`. If you forget `migrate`, the server says so and doesn't start:

```bash
./server migrate && ./server serve
```

- **The first person** opens the link that the server prints when it starts.
- **The server has no encryption of its own.** By default, `LISTEN_ADDR` is `127.0.0.1:8080`, reachable only on this computer. Put a program such as Caddy or nginx in front that offers `https`.
- **Before each new version, make a backup** with the old one, and keep it somewhere else: `(umask 077; set -o noclobber; ./server backup > workngn-$(date +%F-%H%M).tar)`. It needs `pg_dump` and `pg_restore`, at least as new as the database. `./server check-backup < FILE` says whether it's whole. `./server restore < FILE` brings it back into a new, empty database and folder.
- **From Postgres 18 to 19:** make a backup, create an empty database in the new Postgres, and restore the backup into it with a new, empty `FILES_FOLDER`. Keep the old database and folder until you have seen that everything is there.

[Settings](https://github.com/workngn/workngn/blob/main/docs/settings.md) explains every one of them.

## Keep it running

With systemd, the server starts by itself and has a user of its own, who can't sign in. This is for a Postgres on the same computer. Tried on 2026-12-26 on Ubuntu 24.04 (ARM, inside Docker).

**Did you start it in a terminal before?** Its database and folder belong to you, so the server's own user can't use them. Stop it there, and give both another name first. Nothing is deleted, and the server begins empty. If you made no folder, leave out the second line:

```bash
sudo -u postgres psql -c 'ALTER DATABASE workngn RENAME TO workngn_tried'
sudo mv /var/lib/workngn /var/lib/workngn-tried
```

1. Put the program in its place, and make the user, its folder and its database:

   ```bash
   sudo install -m 755 server /usr/local/bin/workngn-server
   sudo useradd --system --create-home --home-dir /var/lib/workngn --shell /usr/sbin/nologin workngn
   sudo -u postgres createuser workngn
   sudo -u postgres createdb -O workngn -T template0 -E UTF8 workngn
   ```

2. Write the settings with a new key into a file that only root can read. Change the address first:

   ```bash
   sudo sh -c 'umask 077; set -o noclobber; cat > /etc/workngn.env' <<END
   DATABASE_URL=postgres:///workngn?host=/var/run/postgresql
   SECRETS_KEY=$(./server new-secrets-key)
   PUBLIC_URL=https://chat.example.com
   FILES_FOLDER=/var/lib/workngn/files
   END
   ```

   Keep a copy of this file apart from your backups. Without the key in it, nobody can read the saved keys of AI services and tools.

3. Write the file for systemd. It updates the database before each start:

   ```bash
   sudo tee /etc/systemd/system/workngn.service > /dev/null <<END
   [Unit]
   Description=Workngn
   After=network.target postgresql.service

   [Service]
   User=workngn
   EnvironmentFile=/etc/workngn.env
   ExecStartPre=/usr/local/bin/workngn-server migrate
   ExecStart=/usr/local/bin/workngn-server serve
   TimeoutStartSec=infinity
   Restart=on-failure
   RestartSec=5

   [Install]
   WantedBy=multi-user.target
   END
   ```

4. Start it, now and after each restart of the computer. The last line shows what the server said, also the link for the first person:

   ```bash
   sudo systemctl daemon-reload
   sudo systemctl enable --now workngn
   sudo journalctl -u workngn
   ```

**Back up** with the settings and the user of the server:

```bash
(umask 077; set -o noclobber; sudo systemd-run --quiet --wait --pipe -p User=workngn -p EnvironmentFile=/etc/workngn.env /usr/local/bin/workngn-server backup > workngn-$(date +%F-%H%M).tar)
```

Trust the backup only if it says "The backup is complete", or how many uploaded files are missing.

**For a new version,** make a backup, install the new `server` over the old one as in step 1, and run `sudo systemctl restart workngn`.

**To restore,** stop the server with `sudo systemctl stop workngn`. Create another empty database, such as `workngn2`, as in step 1. Write its name and a new folder, such as `/var/lib/workngn/files2`, into `/etc/workngn.env`. Then run this with your backup's name, and start the server only if it says "Restored the database":

```bash
sudo systemd-run --quiet --wait --pipe -p User=workngn -p EnvironmentFile=/etc/workngn.env /usr/local/bin/workngn-server restore < workngn-2026-12-25-0930.tar
sudo systemctl start workngn
```

The old database and folder stay as they were until you delete them.

## Licenses

Workngn's license is in `LICENSE`. The licenses of the software of others in this program are in `LICENSES-OF-OTHERS.txt`.

If you change the program and let others use it, the license asks you to offer them your source. Set `SOURCE_URL` to its address, and the page links to it.
