# Our own small Postgres

For the Mac, we build a Postgres of our own, about 6 MB packed. It's for Workngn on one computer, in the desktop app: nobody should have to install a database or Docker first. Servers don't use it. They keep the image in `compose.yaml` or their own Postgres.

`scripts/postgres.sh build` makes it from the official source, and `scripts/postgres.sh try` starts it from another folder, and saves and loads a backup with our server. The job "Postgres for the Mac" does both on a Mac with Apple's processor and on one with Intel's.

- **When it's built:** only when the script, the job or the licenses change, or when somebody starts the job by hand. Otherwise GitHub takes the files that `main` has kept. It deletes them after a week without use, and then the next run builds them again. Every version that people get, also Workngn Beta and Workngn Canary, builds its own.
- **What is in it:** `postgres`, `initdb`, `pg_ctl`, `pg_dump`, `pg_restore`, and the extensions `citext`, `plpgsql` and `dict_snowball`. No `psql`. It works in any folder.
- **What isn't:** ICU, because we use the sorting that Postgres has built in. OpenSSL, because it answers only through a socket file and never over the network.
- **Signing:** the programs have no signature that says who made them. Whoever puts them into an app signs all of them first, with the same certificate as the app, or Apple refuses it. `desktop/sign-parts.sh` does that. With Apple's hardened runtime, the programs load only libraries of macOS and of the same team. So a build without a certificate leaves the hardened runtime off for Postgres, and only the first start after a real signing shows that both fit together.
- **Licenses:** `LICENSES-OF-OTHERS.txt` in the package is [cmd/licenses/postgres.txt](../cmd/licenses/postgres.txt). It has Postgres's license, and the notices of others whose code is inside. The desktop app's own list has them too.

## In the desktop app

The app for the Mac has this Postgres inside: [On this computer](desktop.md#on-this-computer). The jobs that build the app for people call the job "Postgres for the Mac", a check takes the one that `main` has kept, and `desktop/build.sh` stops if the file has another checksum than the one that this job said.

To pack the app on your own Mac, take the file from a run of that job, or build it with `scripts/postgres.sh build`, which prints the checksum. The path has to be a full one:

```bash
WORKNGN_POSTGRES="$PWD/bin/postgres/workngn-postgres-19.0-mac-arm64.tar.gz" WORKNGN_POSTGRES_SUM=… desktop/build.sh installer
```

`desktop/check.sh` with the same two settings also tries the app with the real server and this Postgres.

## When Postgres has a repair

Postgres brings repairs about every three months, with a new small number such as 19.1. The [security page](https://www.postgresql.org/support/security/) says which holes each one closes. People on one computer get it only with a new version of ours, so nobody may forget it. "[Nightly](https://github.com/workngn/workngn/actions/workflows/nightly.yml)" looks for a newer one each night. It stays green and shows a warning at the top of its run, also if it couldn't look. Data stays as it is, because only another main version needs a move.

1. Read the [notes of the new version](https://www.postgresql.org/docs/release/). See whether they ask for something after the update, such as building an index again. If they do, the update of Workngn has to do that, so say it in the issue.
2. Get the checksum. It's in the file beside the source:

   ```bash
   curl -fsS https://ftp.postgresql.org/pub/source/v19.1/postgresql-19.1.tar.bz2.sha256
   ```

3. In `scripts/postgres.sh`, change `version` and `checksum` together, in a pull request of their own, and the version in the example above. The build stops if the source has another checksum.
4. If it stops because of the license text, compare `COPYRIGHT` in the source with the start of `cmd/licenses/postgres.txt`, and change that. Usually only the year is new. Once a year, also look whether code of others has come in.
5. Wait for both jobs, "Postgres for a Mac with apple" and "with intel". They have started the new version, and saved and loaded a backup with it.
6. After the merge, [publish a version](release.md) of ours. If the repair closes a hole that somebody can use against Workngn on one computer, do it at once, as a small version such as `0.1.1`, with only this change. Otherwise it goes along with the next one.
7. Say in the notes which Postgres is inside, and tell people with their own server that the monthly step in [Upgrade](own-server.md#upgrade) gets them the same repair.

**Another main version,** such as 20, is another matter: it can't read the data of 19. Don't change it here before there is a way for the data of people on one computer. `scripts/check-versions.sh` also stops if this one and `compose.yaml` aren't the same main version.
