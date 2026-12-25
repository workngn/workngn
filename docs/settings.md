# Settings

Everything the server can be told, and the few things that whoever runs it should know. To install it, start with [Your own server](own-server.md).

- **With Docker,** the settings go into the file `.env`. Docker sets `DATABASE_URL`, `LISTEN_ADDR`, `SECRETS_KEY` and `FILES_FOLDER` itself. The commands on this page then start differently, and [Your own server](own-server.md#commands) has them.
- **Without Docker,** they are in the environment of the program `bin/server`. [Below](#without-docker) is how to start it.

## All settings

The server reads its settings from the environment. `make dev` sets the first three, `SECRETS_KEY` and `FILES_FOLDER` for you.

| Setting | What it is |
|---|---|
| `DATABASE_URL` | The address of the Postgres database. Always needed |
| `LISTEN_ADDR` | Where the server listens. Without it `127.0.0.1:8080`, which only this computer can reach |
| `PUBLIC_URL` | Where people open the page, such as `https://chat.example.com`. Reset links start with it |
| `OPEN_SIGN_UP` | `true` lets anyone create an account. Otherwise, the first person needs the setup code that the server prints, and later people an invite link |
| `MAIL_SERVER` | The name and port of a mail server, such as `smtp.example.com:587`. Without it, the server sends no email |
| `MAIL_FROM` | The address that emails come from, such as `Workngn <workngn@example.com>` |
| `MAIL_USER`, `MAIL_PASSWORD` | How to sign in to the mail server. Leave both out if it doesn't ask |
| `SECRETS_KEY` | Encrypts the keys of AI services in the database. Without it, nobody can connect an AI service. Everything else works |
| `AI_LOCAL_SERVICES` | AI services in your own network that owners may connect, such as `192.168.1.20:11434`, with commas between them. Without it, only public addresses work |
| `TOOLS_LOCAL_ADDRESSES` | The same for tools that owners connect |
| `FILES_FOLDER` | Where the server keeps the files that people upload. It creates the folder if it's missing. Without it, nobody can upload files. Everything else works. A backup needs this folder and the database together |
| `TRUSTED_PROXIES` | Programs in front of the server that say who the visitor is, such as `127.0.0.1` or `172.16.0.0/12`, with commas between them. Without it, the server believes nobody. See [Behind a proxy](#behind-a-proxy) |
| `FILES_LIMIT_GB` | How much all files together may take, in whole gigabytes. Without it, 10 |

## Email

The connection to the mail server is always encrypted, and its certificate is checked. Port 465 is encrypted from the start, and every other port must offer STARTTLS. Only a mail server on this computer (`localhost`) is used without encryption. With Docker, that doesn't work: `localhost` is then the server's own container. If the mail server is away or busy, the server tries again for a few minutes. If an email can't be sent in the end, the reason is in the server's log.

## The key for secrets

`server new-secrets-key` prints a new `SECRETS_KEY`:

```bash
make build
bin/server new-secrets-key
```

- **Keep a copy, but apart from the backups of the database.** Whoever has both can read the AI keys.
- **If you lose it,** make a new one and restart the server. Owners then enter their AI keys again. Nothing else is lost.
- **If someone stole it,** make a new one too, and replace the AI keys at the AI companies.

`AI_LOCAL_SERVICES` lets the server connect to exactly those addresses and ports. Any owner of a workspace can then use them, so list only AI services.

`TOOLS_LOCAL_ADDRESSES` does the same for connected tools. List only tools there.

## The folder for files

The database knows each file's name and message, and the folder holds the contents. **A backup needs both.** `server backup` copies them together, as they were at one moment, while the server goes on running. It uses Postgres's own `pg_dump`, which must be at least as new as the database:

```bash
(umask 077; set -o noclobber; bin/server backup > workngn-$(date +%F-%H%M).tar)   # with the same settings as "serve"
bin/server restore < workngn-2026-12-25-0930.tar   # into a new, empty database and an empty FILES_FOLDER
```

Restoring never overwrites anything, and a damaged backup leaves nothing behind. Don't run `migrate` before it, only afterwards. [Your own server](own-server.md#back-up) says more.

Only the server should read the folder. Never let a web server show it, because the server checks for every download who may have the file.

## When someone forgot their password

With email set up, they choose "Forgot your password?" on the sign-in page and get a link.

Without it, the server's administrator creates the link and gives it to them:

```bash
make build
DATABASE_URL="postgres://..." PUBLIC_URL="https://chat.example.com" bin/server reset-link ana@example.com
```

The link is shown once, and works once, for 1 hour. Send it only to that person: whoever opens it can take over the account. For the project's own database, `scripts/db.sh start` prints the `DATABASE_URL`.

## Behind a proxy

If another program passes visitors on to the server, such as nginx or Caddy, the server sees that program's address for everyone. Three limits then count all visitors as one: 20 wrong sign-ins, 20 requests for a reset link, or 20 new codes for connecting a computer, make everybody wait before the next one, for up to 15 minutes. One person can cause that.

`TRUSTED_PROXIES` solves it. List the address of that program, such as `127.0.0.1` if it runs on the same computer. The server then takes the visitor's address from the end of `X-Forwarded-For`, where that program writes it. Caddy does so by itself. nginx needs `proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;`.

**List only programs that you run yourself,** and never a network that visitors come from. Whoever connects from a listed address can invent visitors, and so get around these three limits. The limits for each account work in any case.

## Without Docker

`make build` makes `bin/server`, which holds the page too. The computer that runs it needs only Postgres, with an empty database, for example from `createdb workngn`. `make dev` replaces the file with one without the page, so build again after it.

```bash
export DATABASE_URL="postgres://..." PUBLIC_URL="https://chat.example.com" SECRETS_KEY="..." FILES_FOLDER="/var/lib/workngn/files"
bin/server migrate && bin/server serve
```

`migrate` prepares the database. Run it again after every update, always before `serve`. If you forget it, the server says so and doesn't start. An older version doesn't start either on a database that a newer one has changed. The server has no encryption of its own, so put a program such as nginx or Caddy in front of it that offers `https`, and let it pass on live connections (WebSocket) and set `X-Forwarded-Proto`.
