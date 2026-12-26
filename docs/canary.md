# Try Workngn Canary

**Workngn Canary is new code that has passed our checks, made by itself up to four times a day.** It's for people who want to see what is new, and tell us what doesn't work. For your team's real work, wait for a finished version.

If there is one, it's under [Releases](https://github.com/workngn/workngn/releases), marked "Pre-release". The app is for a Mac with macOS 14 or newer.

## Before you start

- **It's unfinished.** Something can be broken, and the next canary may work differently. Don't keep anything important in it.
- **It has its own data.** Workngn Canary is an app of its own. It stands beside Workngn, with its own settings, sign-in and connection to your computer. What you do in one doesn't change the other.
- **Its server can't go back.** A newer canary can change the database, and an older one then doesn't start with it any more. Make a backup before each update.

**Never use it with your team's server.** The app and the server have to fit together, so a canary needs a server from the same canary.

## Start the server

You need [Docker](https://docs.docker.com/engine/install/) with its Compose plugin, and [Git](https://git-scm.com/downloads). On Linux, put `sudo` in front of each `docker` command if your account needs it. Run the server on the Mac that has the app. Replace `canary-812` with the one that you want to try.

1. Get its code into a folder of its own:

   ```bash
   git clone --branch canary-812 https://github.com/workngn/workngn.git workngn-canary
   cd workngn-canary
   ```

2. In this folder, create a file named `.env` with these four lines. They keep the server and its data apart from another Workngn on the same computer:

   ```bash
   COMPOSE_PROJECT_NAME=workngn-canary
   WORKNGN_IMAGE=workngn-canary
   ADDRESS=127.0.0.1:8090
   PUBLIC_URL=http://localhost:8090
   ```

3. Build and start it. The first time takes a few minutes:

   ```bash
   docker compose up -d --build --wait
   ```

4. Find the link for the first account, open it in your browser, and create the account:

   ```bash
   docker compose logs server
   ```

If it doesn't start, [Your own server](own-server.md#if-it-doesnt-start) helps. **Where it says `workngn_database`, write `workngn-canary_database`.** The other name is the data of your other Workngn.

## Install the app

1. On the page of the same canary, download the file for your Mac: `apple` for an Apple chip, `intel` for an Intel processor.
2. Open it, and drag "Workngn Canary" into "Applications".
3. Start the app, and choose "Connect to another server". At "Where is your workspace?" enter `http://localhost:8090`, and sign in.

## Take a newer one

The app doesn't update itself yet, so you do both by hand, in the folder `workngn-canary`:

1. Make a backup, and look whether it says "The backup is complete":

   ```bash
   (umask 077; set -o noclobber; docker compose run --rm -T server backup > workngn-canary-$(date +%F-%H%M).tar)
   ```

2. Get the newer code, and start it:

   ```bash
   git fetch --tags
   git checkout canary-815
   docker compose up -d --build --wait
   ```

3. Quit the app, download the new one, and replace the old one in "Applications".

Only the newest ten canaries stay on GitHub. To go back to an older one, keep its app, check out its code again, and [restore the backup](own-server.md#restore) that you made with it. **In those commands, write `workngn-canary_database` and `workngn-canary_files`,** or you delete the data of your other Workngn. What you wrote since the backup is lost.

## Tell us what doesn't work

Open an [issue](https://github.com/workngn/workngn/issues/new/choose) and name the number, such as `0.1.0-canary.812`. Say what you did, what happened, and what you expected. Everybody can read it, so leave out private things. A security hole never belongs there: [SECURITY.md](../SECURITY.md) says where to report it.

## Remove it

**This deletes everything in the canary's server.** In its folder, run:

```bash
docker compose down --volumes
docker image rm workngn-canary
```

Then delete the folder, which also has your backups, and "Workngn Canary" from "Applications". The app's settings stay on the Mac. Your other Workngn stays as it is.
