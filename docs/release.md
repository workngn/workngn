# Publishing a version

For the owner. A tag makes a **draft** on GitHub with the server, the runner, the Docker image and the desktop apps for the Mac and Linux, which only people who can change the repository see. The version isn't public until you press "Publish release". The tag and the run can be seen before.

Later, [a draft can also come by itself](#a-draft-that-came-by-itself), from a beta that ran for a week. The way with a tag stays, and the first version takes it if there is no beta yet.

## Before

1. Everything for the version is on `main`, and a whole "Nightly" is green on exactly the commit that you choose. "All checks" alone isn't enough, because after a merge it leaves out much of the desktop app. This prints the newest commit that has passed a night:

   ```bash
   gh run list --repo workngn/workngn --workflow nightly.yml --branch main --status success --limit 1 --json headSha --jq '.[0].headSha'
   ```

   - **Is something newer missing in it?** Merge nothing for a while. An admin then starts [Nightly](https://github.com/workngn/workngn/actions/workflows/nightly.yml) by hand on `main`. If somebody else starts it, it doesn't count.
   - **Is it red only because GitHub had no free Mac?** Then nobody has tried the Mac app, so it doesn't count. An admin presses "Re-run failed jobs" on that run, and the rest stays green.
   - **"All checks" has to be green on this commit too.** After several merges in a row, most commits have none of their own, because a newer one overtook them. Start [Check](https://github.com/workngn/workngn/actions/workflows/check.yml) by hand on `main`.
   - **Start [Desktop app](https://github.com/workngn/workngn/actions/workflows/desktop.yml) by hand on it as well,** and wait until it's green. Only this run attacks the running app on a Mac, and tries Workngn on one computer, without a server of a team. The release doesn't ask for it. After a change of the app's window, also run `desktop/check.sh front` on a Mac. It takes the screen for some seconds.

   The release refuses a commit without a green night or a green check, and says what to do.
2. `version` in `desktop/tauri.conf.json` and `desktop/Cargo.toml` is the new number, such as `0.1.0`.
3. [deploy/notes.md](../deploy/notes.md) says what this version can't do. A line with `<!-- only in a trial -->` names something that is still missing. The change that adds it also takes out the line, and corrects the file of the next version in [docs/releases](releases/README.md) if that says the same. Until none is left, only trials and betas can be made, and `scripts/release.sh` stops for the version itself.
4. The file `0.1.0.md` in [docs/releases](releases/README.md) has the key changes of this version. Somebody picks them from the pull requests since the version before: what people notice, at most seven. Each of them has worked with the real thing, and not only with a pretend one. Its `date` is the day of the release. Without this file, the next step stops. The website doesn't show it before the release is public.
5. `make check` and `scripts/release.sh 0.1.0` passed on that commit, and you like `bin/release/0.1.0/NOTES.md`. It has the key changes, the longer text and `deploy/notes.md`.

**If `scripts/release.sh` stops,** its last line says why. These need a little more:

- **"must be version …":** install exactly that version. Another one can make other files.
- **"isn't in this copy" or "there is no commit":** your copy lacks a part of the history. Run `git fetch --tags https://github.com/workngn/workngn.git main`, with `--unshallow` if you cloned only the newest state.
- **"a database is left":** an earlier run was stopped halfway. If nobody else is running this script, delete the databases that it names.
- **"already exists" or "is already version":** the number or the commit is taken. A public number is never used again: take the next one.
- **"the database changes don't fit", or an upgrade that fails:** people would lose something. The team repairs it on `main`, and you begin again with the new commit.

## Release

1. Make the tag on that commit, and push it. Put the commit's whole number in place of `COMMIT`. The address is written out, because `origin` can be another repository, such as a fork:

   ```bash
   git fetch https://github.com/workngn/workngn.git main && git tag v0.1.0 COMMIT && git push https://github.com/workngn/workngn.git v0.1.0
   ```

2. Wait for "Release" under [Actions](https://github.com/workngn/workngn/actions). If it stops, the last line says why. The version isn't public then. If it says that GitHub "didn't say" something, press "Re-run failed jobs" later. If a file is missing, unknown or doesn't fit its checksum, don't go on, and let the team look at it.

   Once the environment for [signing](#sign-the-mac-app) exists, the run waits for you at "Sign the Mac app", also while signing is still off. Open the run, press "Review deployments", choose "signing", and press "Approve and deploy". Only do this for a tag that you wanted. If you never do, there is no draft.
3. Open the draft under [Releases](https://github.com/workngn/workngn/releases) and check it, as below.
4. Compare the files once more, right before the next step: [Nobody changed them](#nobody-changed-them). If this version has [updates for the installed apps](#let-the-apps-update-themselves), add their files now. Then press "Publish release". A second job sends the Docker image to the registry, in a few minutes. Compare the digest that its summary shows, too.
5. **Only for the first version:** the image starts private. Open the package `workngn` in the organization's packages, choose "Package settings", and make it public. This can't be undone.
6. Publish the website, as the README of its own repository says. It asks GitHub which version is public, and then shows it, with a button for each of its files.
7. **Only for the first version:** change the [sentences](#sentences-to-change-by-hand) that can't follow by themselves, in one pull request.
8. Keep [a backup of this version](#keep-a-backup-of-the-version) for the tests, in a pull request.

### Keep a backup of the version

From then on, each check opens it with the newest program, and fails if a change of the database loses something that this version wrote. Betas and candidates need none. `scripts/release.sh` refuses the next version as long as this file is missing. The version itself makes the file, with made-up people. This works on every computer that can run the Go tests:

```bash
export TEST_DATABASE_URL="$(scripts/db.sh start | sed 's/^.*running: //')"
```

```bash
git fetch https://github.com/workngn/workngn.git tag v0.1.0 && git worktree add --detach bin/version v0.1.0
```

```bash
(released="$PWD/internal/backup/testdata/released" && cd bin/version && KEEP_BACKUP="$released/0.1.0.tar" go test -count=1 -run TestRestoreEveryTable ./internal/backup)
```

```bash
git worktree remove bin/version && go test ./internal/backup
```

The first backup is about 240 KB. Keep each version's file as it is. For a new version, use its tag and file name in the commands above. Never replace an earlier backup.

If the test fails after a change of the database, the change usually has to be repaired. Only if it removes something on purpose, it goes into `changedOnPurpose` in `internal/backup/released_test.go`, with the reason.

### Sentences to change by hand

They say that there is no release or no download. The website and its guides aren't here, because they change by themselves.

| File | What to change |
| --- | --- |
| [README.md](../README.md) | The note at the top, "The first release, 0.1" under what comes next, and how to start a server: "There is no release yet", and the two commands with the small file instead of the build |
| [docs/own-server.md](own-server.md) | The first paragraph, and "This works once version 0.1 is public" in step 1 |
| [docs/roadmap.md](roadmap.md) | "Where we are" |
| [SECURITY.md](../SECURITY.md) | Which versions get repairs |
| [docs/desktop.md](desktop.md) | "There's no public download yet", in the part about macOS |
| [docs/team-rules.md](team-rules.md) | "There is no release yet" |

## Check a draft

- **The notes** say only what is true, above all under "What this version can't do yet".
- **The files are really ours.** Check out the tag on your Mac, because the script has to be from the same commit, and run `scripts/release.sh 0.1.0 v0.1.0`. Download `SHA256SUMS` from the draft into Downloads, and compare. No answer means that they are the same:

  ```bash
  same() { grep -v -e workngn-image- -e '  Workngn' -e -macos- "$1" | sort; }
  diff <(same ~/Downloads/SHA256SUMS) <(same bin/release/0.1.0/SHA256SUMS)
  ```

- **The apps, the image and the runners for the Mac** are the exception. The apps and the image are never the same twice, and Apple's signature changes the runners. Their proof says which commit and which run made them, as for all files. Always name the job and the tag too, because every other job of the project could make a proof as well:

  ```bash
  gh attestation verify FILE --repo workngn/workngn --signer-workflow workngn/workngn/.github/workflows/release.yml --source-ref refs/tags/v0.1.0
  ```

- **The apps:** install each one and sign in. Under "What isn't signed", the notes name everything that people get a warning about.
- **The image:** The job has started it for both kinds of processor. To try it yourself, download it together with `compose.yaml`. The file has no name inside, so give it the one that `compose.yaml` looks for:

  ```bash
  docker tag "$(docker load -i workngn-image-0.1.0.oci.tar | sed -n 's/^Loaded image ID: //p')" ghcr.io/workngn/workngn:0.1.0
  ```

  Then follow [your own server](own-server.md) with this `compose.yaml`, on a computer without a server of yours.

### Nobody changed them

Whoever may write to the repository can change the files of a draft, also together with their checksums. The last job wouldn't notice. But the run that made the draft shows all checksums in its summary, and nobody can change that later.

1. Under [Actions](https://github.com/workngn/workngn/actions), open the run "Release" that you started with your tag. It names you and the tag. Copy the lines under "The files of 0.1.0".
2. Delete an older `SHA256SUMS` from Downloads, and download it from the draft again.
3. Put the lines between the quotes. No answer means that they are the same. **Otherwise don't publish.**

   ```bash
   diff <(echo "PASTE THE LINES HERE") ~/Downloads/SHA256SUMS
   ```

4. After you publish, the summary of the new run names the image with its digest, `sha256:` and a long code. It must be the one from the first summary. If it's another one, somebody changed the image in between: [take the version back](#take-a-bad-version-back) as a dangerous one.

## Test builds

To try the newest code in the real app, without tools and without a version. "Test build" under [Actions](https://github.com/workngn/workngn/actions) puts the server and the Mac app into one file. It waits under [Releases](https://github.com/workngn/workngn/releases) in a hidden draft, also named "Test build".

- **It starts by itself every four hours,** if the programs changed. To start it by hand, press "Run workflow".
- **What came out stands in the run's summary:** which commit was built and where the file is, or why there is none.
- **If GitHub has no Mac with an Apple chip free,** a Mac with Intel builds the same app after five minutes. It looks at every program inside, but it can't start them. The job that got no Mac is then marked as cancelled, and so is the run, although the build is complete.
- **For one pull request,** type its number there. It gets a draft of its own, and its app is another one, such as "Workngn Pull Request 549", with data of its own. So nobody loses theirs by trying it, also not by opening the app straight from the folder. A branch from before that has to be brought up to date with `main` first. **Read all of its changes first,** also if a tool made them, such as Dependabot or Codex. Their branches are in this repository, so nothing else keeps them out. Its code runs on GitHub's computer and later on yours, and it could change the cache that later builds use.
- **Nothing secret belongs in a build.** The draft is hidden, but the same file also lies beside the run for one day. Everybody who is signed in to GitHub can fetch it there.
- **Never publish such a draft.** It's no version, and Apple hasn't signed it.

## Workngn Canary

**This is off, and has never run.** A canary is the newest code as an app of its own, for us and for people who are curious. It comes out by itself, without your yes. [The guide for them](canary.md) says what it is and how to try it.

**What it makes:** a pre-release such as `Workngn Canary 0.1.0-canary.812` with the tag `canary-812` and the app for both kinds of Mac. GitHub never calls it "latest". There is no Docker image and no file for a server.

**When:** four times a day, a job looks for the newest commit of `main` with a green "All checks". If people would notice a change since the canary before, it builds one. After each night, it takes exactly the commit that "Nightly" has passed. If the canary before failed, it takes the newest green commit instead, so a repair doesn't wait for the next night. A red night holds up no canary, only the next beta. The number is GitHub's own count of the runs, so some numbers are missing.

**The switch** is `SIGN_CHANNELS` in the environment `signing-channels`, and only an admin can change it:

| The word | What happens |
|---|---|
| `off`, or anything else | Nothing. No canary is built |
| `on` | It's built, signed and started once. Then it waits in a hidden draft |
| `public` | The same, and everybody sees it at once |

**For Windows,** the same run builds an installer that nobody has signed. It lies beside the run for 14 days, and isn't part of the release. The same counts for a beta.

**To stop it,** set the word to `off`. A run that has already begun goes on, so also cancel it under [Actions](https://github.com/workngn/workngn/actions/workflows/canary.yml), and then delete it there. It still knows the old word, and somebody could run its last jobs again.

**To take a bad one back:** `gh release delete canary-812 --cleanup-tag --repo workngn/workngn` deletes it with its tag. Whoever has it keeps it. Repair the fault on `main`, and the next canary has a higher number.

- **To start one without waiting for the clock,** an admin presses "Run workflow" at [Canary](https://github.com/workngn/workngn/actions/workflows/canary.yml). GitHub shows the button to everybody who can write, but the job "The number" stops unless an admin pressed it. The same counts for running it again. Nobody can choose a commit or a number, and a number that is already there is refused.
- **The newest ten stay.** The job deletes older ones with their tags, and nothing else.
- **Before the word `public`:** look at one hidden draft, download its app with a browser, and open it.
- **After the change from `on` to `public`,** the next run may say that there is nothing new. That's no fault: a hidden draft counts as the one before. The first public canary needs a newer commit with a change that people notice, and the first public beta a newer canary with one.

## Workngn Beta

**This is off, and has never run.** A beta is for teams who help to test. It comes out by itself once a week, without your yes, and has everything that a finished version has: the server, the runner, the Docker image, the apps and `SHA256SUMS`.

**What it makes:** a pre-release such as `Workngn Beta 0.1.0-beta.3` with the tag `beta-0.1.0-3`. GitHub never calls it "latest". The image gets only its own number, and never `latest` or `beta`, because both would change somebody's server without a backup.

**When:** each Monday, a job takes the newest canary that "Nightly" has passed, and builds the same commit again as a beta. It's built again because the number is inside the programs. If there is no such canary, or nothing has changed that people would notice, there is no beta, and the run says why. The number is GitHub's own count of the runs, so some are missing.

**The switch** is the same as for Canary: `off`, `on` for hidden drafts, or `public`. So is [how to stop it](#workngn-canary), but its runs are under [Beta](https://github.com/workngn/workngn/actions/workflows/beta.yml). `gh release delete beta-0.1.0-3 --repo workngn/workngn` takes a bad one back. Its tag stays. If it was public, delete its image under the package's versions too.

- **For a repair:** merge it into `main`, wait until a canary with it has passed the night, and an admin presses "Run workflow" at [Beta](https://github.com/workngn/workngn/actions/workflows/beta.yml). You can't choose a commit or a number there.
- **GitHub's clock can be hours late, or leave out a run.** No job needs a certain hour. If "Nightly", a canary or a beta was red, or no "Nightly" ended for two days, each pull request says so on its job "What changed".
- **If the clock didn't start "Nightly",** an admin can start it at [Nightly](https://github.com/workngn/workngn/actions/workflows/nightly.yml) on `main`. It then counts like every other night. One that somebody else has started doesn't count.
- **No job ever deletes a beta,** and a number is never used twice.
- **The first public one:** its image starts private. Make the package public once, as for the first version. This can't be undone.
- **Its proof** names another job than the one of a finished version:

  ```bash
  gh attestation verify FILE --repo workngn/workngn --signer-workflow workngn/workngn/.github/workflows/beta.yml --source-ref refs/heads/main
  ```

- **Never change the name of `beta.yml`** without a higher version. The count would begin at 1 again, and installed betas would take no update any more.

## A draft that came by itself

**This is off, and has never run.** Its switch is the word `SIGN_STABLE` in the environment `signing-channels`: `on` turns it on, and anything else does nothing. No word publishes. Each day, a job looks whether the newest [beta](#workngn-beta) is ready to become the finished version. If it is, the job builds the same commit again with the plain number, such as `0.1.0`, signs it, and makes a hidden draft. An issue then says that it waits, and what was checked. **It never publishes, and never makes a tag. Only you do, with "Publish release".**

**A beta is ready if all of this is true.** Otherwise the run says what is missing, under [Stable](https://github.com/workngn/workngn/actions/workflows/stable.yml):

- It has been public for seven days. A new beta begins the seven days again, also if it's hidden or was taken back.
- "Nightly" and "All checks" have passed on its commit.
- No open issue has the label `blocks-release`. That label is for a fault through which somebody loses work, sees what they shouldn't, pays for something, or can't go on. Only people of the team can set it. It has to exist, so make it once under "Labels".
- The text of the version was on `main` before the beta was made, as [Before](#before) says, and `deploy/notes.md` in it names nothing that is only in a trial.
- The number isn't used yet, and no draft of it waits.

**What you do with it:**

1. Look whether an issue has the label `blocks-release` by now. If so, don't publish.
2. Check it like [every draft](#check-a-draft), with three differences. The run is called "Stable" and not "Release". There's no tag yet, so take the commit that the issue names:

   ```bash
   scripts/release.sh 0.1.0 COMMIT
   ```

   ```bash
   diff <(grep -v -e workngn-image- -e '  Workngn' -e -macos- ~/Downloads/SHA256SUMS) <(grep -v -e -macos- bin/release/0.1.0/SHA256SUMS)
   ```

   The runners for the Mac are signed, so they are never the same twice either. For them, for the apps and for the image, the proof names another job:

   ```bash
   gh attestation verify FILE --repo workngn/workngn --signer-workflow workngn/workngn/.github/workflows/stable.yml --source-ref refs/heads/main
   ```

3. Look whether the draft still has the tag `v0.1.0` and the commit that the issue names. Whoever may write to the repository can change both. Then go on with step 4 of [Release](#release). When you publish, GitHub makes the tag on that commit. "Release" then starts twice: once for the tag, where it builds nothing, and once for the image.
4. Close the issue.

**There is a draft, but no issue?** Then the last job failed. Run only that one again. **"Make the hidden draft" failed?** Look under Releases first, and delete a draft that it left.

- **You don't want this one?** Delete the draft and close the issue. As long as the issue is open, no other draft of this number is made. If a fault is the reason, first give its issue the label `blocks-release`. Otherwise the same draft comes again the next day.
- **To stop it,** set `SIGN_STABLE` to `off`. Canary and Beta go on.
- **To look at once,** an admin presses "Run workflow" at [Stable](https://github.com/workngn/workngn/actions/workflows/stable.yml). It follows the same rules, and nobody can choose a commit or a number.

## Rehearse it

A tag such as `v0.1.0-rc.1` makes a trial of 0.1.0 in the same way, with "This is a trial version" at the top of its notes. It needs no file in `docs/releases`, and the app's number in the project stays `0.1.0`. The same commit can become 0.1.0 later. The first trial is `rc.1`. Our checks build `rc.0` each night, and a tag with it is refused.

- **As a draft,** only people who can change the repository see it. Delete it afterwards, and its tag. This can't be undone:

  ```bash
  gh release delete v0.1.0-rc.1 --repo workngn/workngn
  git push https://github.com/workngn/workngn.git :refs/tags/v0.1.0-rc.1
  ```

- **It can't try an update.** `desktop/update.mjs` refuses a trial, so the first real one needs two finished versions.
- **What everyone sees anyway:** the tag, the job with its messages, and the proof of origin, which stays forever.
- **Published,** GitHub calls it a "pre-release". Never use its number again, as for every version.
- **On Debian and Ubuntu,** 0.1.0 installs over the trial. Inside the package, the trial's number is `0.1.0~rc.1`, which the system takes for the older one.

To try only the apps, without a tag, start "Desktop app for the Mac" or "Desktop app for Linux" by hand under "Actions".

## Sign the Mac app

**This is off, and has never run with a real certificate.** The apps are called `-unsigned` until then, and the notes say so. Once it's on, people open the app like any other: it's signed with a "Developer ID Application" certificate, Apple has checked it, and Apple's answer is attached to the app and to the installer, so it also opens without the internet.

**The runners that people download without the app** are signed in the same job, and Apple checks both at once. A single program can't carry Apple's answer, so its first start needs the internet. The signed files take the place of the unsigned ones before the checksums and the proof of origin are made. As long as signing is off, the notes say that macOS refuses the runner.

**The certificate lies in two environments,** because Beta and Canary come out by themselves, and a finished version never does. A draft made from a beta takes the one of Beta, which has signed the same commit before:

| | `signing` | `signing-channels` |
|---|---|---|
| For | Finished versions that begin with a tag | Beta and Canary, and [the hidden draft](#a-draft-that-came-by-itself) of a finished version |
| Allows only | Tags that begin with `v` | The branch `main` |
| Waits for the owner's yes | Yes, each time | No |
| Administrators can go around these rules | No | No |
| Has to be there first | Only an admin can make such a tag | Only an admin can merge into `main` |
| Turned on by its own variable, inside the environment | `SIGN_MAC` is `on` | `SIGN_CHANNELS` is `on` or `public`, and `SIGN_STABLE` is `on` for the draft |

Both hold the same five secrets: `MAC_CERTIFICATE` (the certificate with its key, as a `.p12` file in base64), `MAC_CERTIFICATE_PASSWORD`, and for Apple's check `APPLE_KEY`, `APPLE_KEY_ID` and `APPLE_ISSUER`. Until an environment exists, nothing is signed. If it exists without its locks, the job stops.

**Each word always stands in the environment, also when it's `off`.** Only an admin can change it there. If it's missing, GitHub takes a variable of the repository with the same name, and everybody who can write can change that one. The same counts for the five secrets.

**Each environment gets a certificate and a key of its own.** Apple allows five certificates. An app whose certificate is taken back doesn't open any more, also where it's installed already. So if the one of Beta and Canary ever had to go, the finished versions that began with a tag would go on working. Those made from a beta wouldn't.

**Try it before the first real use:** set `SIGN_CHANNELS` to `on`. Then the job "Canary" signs, and everything waits in a hidden draft: [Workngn Canary](#workngn-canary).

- **What is checked each time:** every program in the app has the signature, a time from Apple, and the hardened runtime. The Mac says that Apple has checked it, and Apple's answer is attached. Then another computer, which never sees the certificate, starts the app and the runner with the mark for downloaded files. If something is missing, there is no draft.
- **What no computer can check for us:** Apple's question whether to open an app from the internet. Download the first one with a browser and open it yourself.
- **Each certificate is good for one year.** Apps that are signed already go on working after that. Make a new one in time, and replace the secrets.
- **If the name or the team changes,** make a new certificate and replace the secrets. No code names either. Installed apps go on working and get their updates, because those have a key of their own. But with another team, the Mac takes the app for another one, and may ask people again for what they had allowed.
- **If somebody else may have a certificate:** delete the five secrets, take back the key under "Users and Access" at App Store Connect, and write to product-security@apple.com, as Apple asks. Apple can also take back single versions.

## Let the apps update themselves

**This is off until our update key exists,** and has never run. [How to make the key](desktop.md#updates). It also needs the signing above, because no unsigned app may become an update.

Do this with the draft, after "Nobody changed them" and before "Publish release":

1. Check out the tag, or the commit that the issue names if [the draft came by itself](#a-draft-that-came-by-itself). Run `pnpm install --frozen-lockfile --ignore-workspace` in `desktop/tool`, and download both `.dmg` files of the draft.
2. Sign them. For the checksums, take the lines from the summary of the run again, not from the draft:

   ```bash
   node desktop/update.mjs KEY-FILE "PASTE THE LINES HERE" ~/Downloads/Workngn-0.1.0-apple.dmg ~/Downloads/Workngn-0.1.0-intel.dmg
   ```

   It asks for the key's password three times: for the two apps, and for a short text that says that this version exists. It refuses a file that the run didn't make, an unsigned app, a trial version and an app without our key.
3. Unpack each `.app.tar.gz` from `desktop/target/update` on a Mac of its kind, and open the app. One that doesn't open could never repair itself.
4. Add all three files from that folder to the draft: the two `.app.tar.gz` and `updates.json`. `SHA256SUMS` doesn't name them, because the apps check our signature.
5. Go on with "Publish release". When the website is published after that, it takes `updates.json` from the newest release and puts it at `https://workngn.ai/desktop/updates.json`, after it has checked the files that it names. From then on, every app offers this version.

To take an update back, let the website show the `updates.json` of the version before, or none. An app that finds none takes that as no news, and no app ever goes back to an older version. Whoever has installed the bad version needs a newer one.

## When Postgres has a repair

People with Workngn on one computer get repairs of the database only with a new version of ours. [Our own small Postgres](postgres.md#when-postgres-has-a-repair) says step by step how one becomes a release.

## Take a bad version back

**A canary or a beta** goes back like this. No number is ever used twice, and the repair is always the next one.

| | How to take it back | What people do who have it |
|---|---|---|
| A canary | `gh release delete canary-812 --cleanup-tag --repo workngn/workngn`. If the next one would be bad too, set `SIGN_CHANNELS` to `off` first | Wait for the next canary and install it. Until then, close the app. If their server doesn't work any more: [restore the backup](own-server.md#restore) with the app from before |
| A beta | Write at the top of its page what is wrong. If it's dangerous, `gh release delete beta-0.1.0-3 --repo workngn/workngn`, and delete its image under the package's versions. Its tag stays | Install the next beta. If they can't wait: put back the version before, with the [backup](own-server.md#restore) from before the update |
| Both | Give the fault an issue with the label `blocks-release`. Then this beta doesn't become a finished version | |

Whoever has a canary or a beta keeps it, and nobody can take it from their computer. So always say on the page, or in the issue if the page is gone, what they should do.

**A finished version that is still a draft:** delete the draft, and close its issue if it came by itself. If it came from a tag, delete that too, with `git push https://github.com/workngn/workngn.git :v0.1.0` and `git tag -d v0.1.0`. Correct the problem on `main`, and use the same number again.

**A finished version that is public:** people may have it, so **never use its number again**. The files and the tag of a published version can be locked on GitHub, and then nobody can change them. These steps work with and without that lock. If the installed apps already offer it, [take the update back](#let-the-apps-update-themselves) first.

1. Open the release, choose "Edit", and write at the top what is wrong and what people should do.
2. If it's dangerous, delete the release: `gh release delete v0.1.0 --repo workngn/workngn`. Its page, its notes and its files are gone for good, and the tag stays. Delete the image under the package's versions too, and publish the website again, so that it doesn't offer the version any more.
3. Correct the problem, and release the next number, such as `0.1.1`. Say in its notes what was wrong.
4. **Who has it already** should install that next number. If they can't wait, they go back to the version before. That needs the backup from before the upgrade: [Upgrade](own-server.md#upgrade). The app and the runner go back by installing the older file.

## Why it works like this

- **The image waits as a file in the draft,** because the registry has no drafts. Once its page is public, each new image there is public at once. So the job sends it only after you publish. It sends what is in the release then, so compare the checksum right before.
- **There is no image called `latest`.** It would move people to a new version without a backup, and to a bad one too.
- **Rights:** the jobs that build can only read. The one that puts the files together can sign the proof of their origin, and changes nothing in the project. The one that makes the draft can write, and builds nothing. Only the last one reaches the registry. No pull request can start any of them. The same counts for the draft that comes by itself: GitHub has no right that is only for drafts, but its job asks for nothing else, and only an admin can make a tag that begins with `v`, without which no version is public.
- **Whoever may write to the repository can publish a version.** So give "write" only to those whom you trust with a release. Others work in a fork.
- **While a draft is made,** its files are in the run for a few minutes. Everyone signed in to GitHub could download them there. The job deletes them at the end. A draft that came by itself keeps them there for one day, because its job has no right to delete anything of a run.

## The keys of Beta and Canary

Workngn Beta and Workngn Canary publish themselves, so a job on GitHub will sign their updates. [It doesn't do that yet](desktop.md#updates). **Only the owner makes these two keys, once, alone at their own computer.** Nobody else sees them, and no helper asks for them. They have nothing to do with the key of Workngn, which never goes to GitHub. Until they exist, both apps look for no updates.

**First,** the environments `canary` and `beta` have to exist under "Settings", "Environments" on GitHub, and allow only the branch `main`. Otherwise, a change that nobody has checked could use the key.

Then do this for Canary:

1. In your password manager, make a new password with at least 16 characters. Call it "Workngn Canary update key".
2. Open a terminal in this project and run the line below. It asks twice for the password and doesn't show what you type.

   ```bash
   node desktop/sign-channel.mjs new canary ~/workngn-canary.key
   ```

3. It shows one long line. That is the open half, and everybody may see it. Put it at the end of `desktop/update-key-canary.pub`, in a pull request.
4. Copy the secret half without showing it:

   ```bash
   pbcopy < ~/workngn-canary.key
   ```

5. On GitHub, add it to the environment `canary` as the secret `WORKNGN_CHANNEL_KEY`, and the password as `WORKNGN_CHANNEL_PASSWORD`. Not under the secrets of the whole repository, because every job could read them there.
6. Keep the file `workngn-canary.key` in your password manager too. Then delete it from your computer and copy something else, so that the key isn't in the clipboard any more.

Do the same for Beta, with `beta` instead of `canary` and another password. The build stops if two apps have the same key.

- **If a key is lost,** make a new one. Apps that people have already installed can't update themselves any more, and they have to download the new one once.
- **If somebody else may have it,** delete both secrets on GitHub at once, so that no job signs any more. Then make a new key and tell people to download the app again. The old apps would still take an update that is signed with the old key.
