# Workngn without Docker

This folder holds one program, `server`, with the web page inside. It runs on Linux and needs a Postgres database that you look after yourself: version 19, or 18.

Create an empty database first, for example with `createdb workngn`.

Generate a key once and keep it apart from your backups. Set the same values for every command, also for `migrate` and `backup`. Only `DATABASE_URL` is required for a basic server. Set `PUBLIC_URL` for email and reset links, `SECRETS_KEY` for AI services and `FILES_FOLDER` for uploads.

```bash
./server new-secrets-key
export SECRETS_KEY="..."
export DATABASE_URL="postgres://..."
export PUBLIC_URL="https://chat.example.com"
export FILES_FOLDER="/var/lib/workngn/files"
```

The user that runs the server must be allowed to write to `FILES_FOLDER`. Without this setting, nobody can upload or download files. Leave `FILES_LIMIT_GB` empty too if you omit the folder.

Now update the database and start. Do both again after every new version, always `migrate` before `serve`. If you forget `migrate`, the server says so and doesn't start:

```bash
./server migrate && ./server serve
```

- **The first person** needs the setup code that the server prints when it starts.
- **The server has no encryption of its own.** By default, `LISTEN_ADDR` is `127.0.0.1:8080`, reachable only on this computer. Put a program such as Caddy or nginx in front that offers `https`.
- **Before each new version, make a backup** with the old one, and keep it somewhere else: `(umask 077; set -o noclobber; ./server backup > workngn-$(date +%F-%H%M).tar)`. It needs `pg_dump` and `pg_restore`, at least as new as the database. `./server check-backup < FILE` says whether it's whole. `./server restore < FILE` brings it back into a new, empty database and folder.
- **From Postgres 18 to 19:** make a backup, create an empty database in the new Postgres, and restore the backup into it with a new, empty `FILES_FOLDER`. Keep the old database and folder until you have seen that everything is there.

[Settings](https://github.com/workngn/workngn/blob/main/docs/settings.md) explains every one of them.

## Licenses

Workngn's license is in `LICENSE`. The licenses of the software of others in this program are in `LICENSES-OF-OTHERS.txt`.

If you change the program and let others use it, the license asks you to offer them your source. Set `SOURCE_URL` to its address, and the page links to it.
