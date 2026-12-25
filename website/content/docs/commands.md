---

title: Commands and data
summary: See whether the server runs, read its log, help with a forgotten password, and know where the data is.
group: server
order: 3
---

**Tried on 2026-12-25,** on Linux (Debian 13 and Ubuntu 24.04, on ARM) and on a Mac with Docker Desktop.

## Commands

Run them in the project's folder. On Linux, put `sudo` in front.

| What                                   | Command                                                         |
| -------------------------------------- | --------------------------------------------------------------- |
| Is it running?                         | `docker compose ps`                                             |
| What did the server say?               | `docker compose logs server`                                    |
| Help someone who forgot their password | `docker compose exec server workngn reset-link ana@example.com` |
| Stop it, and keep everything           | `docker compose down`                                           |

**Never add `-v` to `docker compose down`.** It deletes every message and file.

## Where things are

Docker keeps the data in four volumes:

| Volume             | What's in it                                                              |
| ------------------ | ------------------------------------------------------------------------- |
| `workngn_database` | Everything that people write                                              |
| `workngn_files`    | The files they upload                                                     |
| `workngn_password` | The database's password. The first start creates it                       |
| `workngn_secrets`  | The key that encrypts the keys of AI services. The first start creates it |

The first start creates the database password and keeps it out of the log. Neither program runs as root. The database uses only Docker's internal network, which it shares with the server.

## Backup and upgrade

A backup is the database and the uploaded files together. [Back up, restore and upgrade](/docs/backup/) has the commands.
