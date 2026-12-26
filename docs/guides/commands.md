---

title: Commands and data
summary: See whether the server runs, read its log, help with a forgotten password, and know where the data is.
group: server
order: 3
---

**Tried on 2026-12-25,** on Linux (Debian 13 and Ubuntu 24.04, on ARM) and on a Mac with Docker Desktop.

## Commands

Run them in the folder with `compose.yaml`. On Linux, put `sudo` in front.

| What                         | Command                                      |
| ---------------------------- | -------------------------------------------- |
| Is it running?               | `docker compose ps`                          |
| Which version is running?    | `docker compose exec server workngn version` |
| What did the server say?     | `docker compose logs server`                 |
| Stop it, and keep everything | `docker compose down`                        |

If the server doesn't start, look for the reason with `docker compose logs`.

A server that you built from the code calls its version `dev`.

**Never add `-v` to `docker compose down`.** It deletes every message and file.

## Reset a password

The server needs `PUBLIC_URL`, the address where people open Workngn. Set it in the file `.env`, in the same folder. If you skipped this file for a local test, create it with the line `PUBLIC_URL=http://localhost:8080`. Run `docker compose up -d --wait` to apply the change.

Replace `ana@example.com` with the person's email address.

```
docker compose exec server workngn reset-link ana@example.com
```

Send the link only to that person. It works once and expires after an hour. A newer link replaces it. The new password signs that person out everywhere and disconnects their computers. Runs there stop, and the secrets of their agents are deleted.

## Where things are

Docker keeps the data in four volumes:

| Volume             | What's in it                                                              |
| ------------------ | ------------------------------------------------------------------------- |
| `workngn_database` | Messages, tickets and everything else that people write                   |
| `workngn_files`    | The files they upload                                                     |
| `workngn_password` | The database's password. The first start creates it                       |
| `workngn_secrets`  | The key that encrypts keys for AI services and connected tools            |

The first start creates the database password and keeps it out of the log. Neither program runs as root. The database uses only Docker's internal network, which it shares with the server.

## Backup and upgrade

A backup is the database and the uploaded files together. [Back up, restore and upgrade](/docs/backup/) shows how to run `backup`, `check-backup` and `restore`.
