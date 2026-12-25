# Workngn without Docker

This folder holds one program, `server`, with the web page inside. It runs on Linux and needs a Postgres 18 database that you look after yourself.

Create an empty database first, for example with `createdb workngn`.

Then set these for every command. The first one prints a key: keep it, but apart from your backups.

```bash
./server new-secrets-key
export SECRETS_KEY="..."
export DATABASE_URL="postgres://..."
export PUBLIC_URL="https://chat.example.com"
export FILES_FOLDER="/var/lib/workngn/files"
```

The user that runs the server must be allowed to write to `FILES_FOLDER`. Without this setting, nobody can upload files.

Now update the database and start. Do both again after every new version, always `migrate` before `serve`. If you forget `migrate`, the server says so and doesn't start:

```bash
./server migrate && ./server serve
```

- **The first person** needs the setup code that the server prints when it starts.
- **The server has no encryption of its own.** It listens only on this computer, at `127.0.0.1:8080`. Put a program such as Caddy or nginx in front that offers `https`.
- **Before each new version, make a backup** with the old one, and keep it somewhere else: `(umask 077; set -o noclobber; ./server backup > workngn-$(date +%F-%H%M).tar)`. It needs `pg_dump` of Postgres 18. `./server restore < FILE` brings it back into a new, empty database and folder.

[Settings](https://github.com/workngn/workngn/blob/main/docs/settings.md) explains every one of them.
