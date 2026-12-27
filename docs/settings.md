# Settings

Everything the server can be told, and the few things that whoever runs it should know. To install it, start with [Your own server](own-server.md).

- **With Docker,** the settings go into the file `.env`. Docker sets `DATABASE_URL`, `LISTEN_ADDR`, `SECRETS_KEY` and `FILES_FOLDER` itself. The commands on this page then start differently, and [Your own server](own-server.md#commands) has them.
- **Without Docker,** they are in the environment of the program `bin/server`. [Below](#without-docker) is how to start it.

## All settings

The server reads the environment before `serve`, `migrate`, `backup`, `restore` and `reset-link`. An empty value counts as missing except for `FILES_LIMIT_GB`. A missing required value or invalid format stops the command with an error. Only `serve` checks whether it can listen on `LISTEN_ADDR`. `version`, `new-secrets-key` and `check-backup` need no settings.

`ADDRESS` sets the host IP and port that Compose forwards to port 8080 in the container. It defaults to `127.0.0.1:8080`. Another IP can expose unencrypted traffic. An invalid mapping or a port already in use prevents startup. Set `PUBLIC_URL` yourself for email and reset links. Changing `ADDRESS` doesn't change links.

Inside the container, the server listens on `0.0.0.0:8080` and stores uploads in `/data/files`. The `prepare` step creates the database password in `PASSWORD_FOLDER` (`/data/password`) and the secrets key in `SECRETS_FOLDER` (`/data/secrets`). Compose manages these volumes. Except for `check-backup`, server commands need both files.

`make dev` sets `DATABASE_URL`, `LISTEN_ADDR` and `PUBLIC_URL`. It supplies `SECRETS_KEY` and `FILES_FOLDER` if you leave them empty.

| Setting | What it is |
|---|---|
| `DATABASE_URL` | Required Postgres connection string, like `postgres://localhost/workngn`. Backup and restore need a URL starting with `postgres://` or `postgresql://`. If the server can't read it or connect, startup fails |
| `LISTEN_ADDR` | TCP host and port. An empty host, as in `:8080`, listens on all interfaces. Defaults to `127.0.0.1:8080`, reachable only on this computer. Numeric ports range from 0 to 65535. Port 0 lets the system choose a free port. If the server can't listen there, startup fails |
| `PREVIOUS_PUBLIC_URL` | Optional. The old address, including scheme and port, without a path. The page receives this address so old message links still work. Only the new HTTPS address in `PUBLIC_URL` serves the workspace |
| `PUBLIC_URL` | Where people open the page. Use `http://` or `https://` and a host, optionally followed by a port from 1 to 65535. The server removes one trailing slash. Leave out credentials, paths, queries and fragments. There is no default. Email and `reset-link` require it. Tools with a sign-in in the browser send people back there, so it must start with `https://` unless it is this computer |
| `ONLY_PUBLIC_URL` | Only without Docker, where nothing passes it on. Only `true` and `false` work. With `true`, the server answers only at the address in `PUBLIC_URL` and refuses every other name and port with status 421. A proxy in front of it then has to pass on the name that people typed. The default is `false` |
| `SECRETS_KEY` | Encrypts keys for AI services and connected tools. Without it, the server starts but can't connect AI services. A malformed key stops the command |
| `SECRETS_KEY_FILE` | Instead of `SECRETS_KEY`: a file that holds only the key. Then the key isn't in the environment, which other programs can inherit. Let only the server's user read the file. If it can't be read, or if both settings are set, the command stops |
| `FILES_FOLDER` | The server creates this folder if missing. Without it, uploads and downloads are off. If the server can't create or open it, `serve`, `backup` and `restore` fail. Before listening, `serve` checks that it can write and remove a test file |
| `OPEN_SIGN_UP` | Only `true` and `false` work. With `true`, anyone can create an account. With the default `false`, the first person needs the link or the setup code from the server's log, and later people need an invite link |
| `MAIL_SERVER` | A host name or IP address and a port, like `smtp.example.com:587` or `[::1]:587`. The port must be 1 to 65535 |
| `MAIL_FROM` | One valid sender address, such as `Workngn <workngn@example.com>` |
| `MAIL_USER`, `MAIL_PASSWORD` | Set both to sign in to the mail server, or leave both empty |
| `AI_LOCAL_SERVICES` | By default, only public addresses over HTTPS work. List exceptions as numeric IP addresses with ports from 1 to 65535, such as `192.168.1.20:11434` or `[::1]:11434`. Names, `0.0.0.0` and `::` are refused |
| `TOOLS_LOCAL_ADDRESSES` | By default, only public addresses over HTTPS work. List exceptions for tools as numeric IP addresses with ports from 1 to 65535, such as `192.168.1.30:8443` |
| `TRUSTED_PROXIES` | By default, the server ignores `X-Forwarded-For`. List trusted proxy IP addresses or networks, such as `172.18.0.1` or `172.18.0.0/16`. Use the network's first address. No names, ports, `/0` or IPv4-mapped IPv6 networks |
| `FILES_LIMIT_GB` | Total space for uploads across all workspaces. Use a whole number from 1 to 1,000,000. Omit the setting for the default of 10 GiB. An empty value stops the command, including with Docker. Each GiB is 1,073,741,824 bytes. The server refuses uploads that would exceed the limit |
| `SOURCE_URL` | Only if you changed the program and others use it: where they find your source, which the [license](../LICENSE) asks for. The page links to it. Use `http://` or `https://` and a host, without credentials. A port from 1 to 65535 and a path are fine. Without it, the link leads to ours |

If a name looks like a misspelled setting, such as `OPEN_SIGN_UPP`, `serve` says so in its log and starts without it. With Docker, a misspelled name never reaches the server, so nothing warns you. Check the spelling in `.env` yourself.

Separate entries in `AI_LOCAL_SERVICES`, `TOOLS_LOCAL_ADDRESSES` and `TRUSTED_PROXIES` with commas. Spaces around entries are fine. Empty entries and IPv6 zone names are refused. The server treats individual IPv4-mapped IPv6 addresses as IPv4.

## Email

Leave all four `MAIL_` settings empty to turn email off. If you set any of them, you need `MAIL_SERVER`, `MAIL_FROM` and `PUBLIC_URL`. The server checks the connection and sign-in when it sends mail.

Port `465` (also written `0465`) uses TLS from the start. Other ports require STARTTLS, except for `localhost`, `127.0.0.1` and `::1`, where mail and credentials travel without encryption. With TLS, the server checks the certificate. If the mail server is away or busy, the server tries again for a few minutes. If an email can't be sent in the end, the reason is in the server's log. With Docker, `localhost` doesn't lead to this computer: it is the server's own container.

## The key for secrets

After `make build` says "Built bin/server", `bin/server new-secrets-key` prints one line for `SECRETS_KEY`. It encodes 32 bytes as URL-safe Base64 without padding. The server trims surrounding whitespace.

```bash
make build
bin/server new-secrets-key
```

- **Keep a copy, but apart from the backups of the database.** Whoever has both can read the saved service and tool keys.
- **If you lose it,** make a new one and restart the server. Owners then reconnect AI services and tools.
- **If someone stole it,** make a new one too, and replace the affected credentials with each provider.

Any workspace owner can use the exact addresses and ports in `AI_LOCAL_SERVICES`, even over unencrypted HTTP. List only AI services.

`TOOLS_LOCAL_ADDRESSES` does the same for connected tools. List only tools there.

## The folder for files

If you leave out `FILES_FOLDER`, leave out `FILES_LIMIT_GB` too. Even setting it to `10` without a folder stops the command. Each file also has a 25 MiB limit.

The database knows each file's name and message, and the folder holds the contents. **A backup needs both.** Set `FILES_FOLDER` to back up or restore uploaded files. `bin/server backup` takes the database and file list at one moment and copies available files while people work. Use `pg_dump` and `pg_restore` at least as new as the database. Run this in Bash.

```bash
(umask 077; set -o noclobber; bin/server backup > workngn-$(date +%F-%H%M).tar)   # with the same settings as "serve"
```

Wait for "The backup is complete" or a count of missing files. Otherwise stop. Restoring never overwrites anything, and a damaged backup leaves nothing behind. To restore, stop the server, point `DATABASE_URL` at a new empty database and `FILES_FOLDER` at an empty folder. Use your file's name.

```bash
BACKUP=workngn-2026-12-25-0930.tar
bin/server check-backup < "$BACKUP" &&
bin/server restore < "$BACKUP"
```

Look for "The backup is whole" then "Restored the database". Only saved data returns. If the result is uncertain, files may remain. Check the database before retrying. Run `migrate` only after success, then `serve`. [Your own server](own-server.md#back-up) says more.

Only the server should read the folder. Never let a web server show it, because the server checks for every download who may have the file.

## When someone forgot their password

With email set up, they choose "Forgot your password?" on the sign-in page and request a link. If it never arrives, check the mail errors in the server log.

Without it, the administrator substitutes the database address, site and account below.

```bash
make build
DATABASE_URL="postgres://..." PUBLIC_URL="https://chat.example.com" bin/server reset-link ana@example.com
```

The link is shown once, and works once, for 1 hour. Send it only to that person: whoever opens it can take over the account. For the project's own database, `scripts/db.sh start` prints the `DATABASE_URL`.

## Behind a proxy

If another program passes visitors on to the server, such as nginx or Caddy, the server sees that program's address for everyone. Three limits then count all visitors as one: 20 wrong sign-ins, 20 requests for a reset link, or 20 new codes for connecting a computer, make everybody wait before the next one, for up to 15 minutes. One person can cause that.

`TRUSTED_PROXIES` solves it. List the address of that program, such as `127.0.0.1` if it runs on the same computer. The server then reads `X-Forwarded-For` from right to left while each proxy is trusted. It stops at the first untrusted address. If an entry is invalid, it keeps the last address it could read. Caddy adds the visitor's address automatically. nginx needs `proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;`.

**List only programs that you run yourself,** and never a network that visitors come from. Whoever connects from a listed address can invent visitors, and so get around these three limits. The limits for each account work in any case.

## Without Docker

`make build` makes `bin/server`, which holds the page too. The computer that runs it needs only Postgres, with an empty database, for example from `createdb workngn`, which says nothing if it worked. `make dev` replaces the file with one without the page, so build again after it. Substitute your own values below.

```bash
export DATABASE_URL="postgres://..." PUBLIC_URL="https://chat.example.com" SECRETS_KEY="..." FILES_FOLDER="/var/lib/workngn/files"
bin/server migrate && bin/server serve
```

Expect "Database is up to date." and then "Listening on". `migrate` prepares the database. Run it again after every update, always before `serve`. If you forget it, the server says so and doesn't start. An older version doesn't start either on a database that a newer one has changed. The server has no encryption of its own, so put a program such as nginx or Caddy in front of it that offers `https`, and let it pass on live connections (WebSocket) and set `X-Forwarded-Proto`.
