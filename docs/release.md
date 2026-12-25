# Publishing a version

For the owner. A tag makes a **draft** on GitHub, which only people who can change the repository see. Nothing is public until you press "Publish release".

## Before

1. Everything for the version is on `main`, and "All checks" is green on its newest commit.
2. `version` in `desktop/tauri.conf.json` is the new number, such as `0.1.0`.
3. [deploy/notes.md](../deploy/notes.md) still says what this version can't do.
4. The file `0.1.0.md` in `website/content/releases` has the key changes of this version. Somebody picks them from the pull requests since the version before: what people notice, at most seven. [The website's README](../website/README.md#add-a-release) shows the format. Without this file, the next step stops. Don't publish the website from then on until the release is public.
5. `make check` and `scripts/release.sh 0.1.0` passed on that commit, and you like `bin/release/0.1.0/NOTES.md`. It has the key changes, the longer text and `deploy/notes.md`.

## Release

1. Make the tag on that commit of `main`, and push it:

   ```bash
   git fetch origin && git tag v0.1.0 origin/main && git push origin v0.1.0
   ```

2. Wait for "Release" under [Actions](https://github.com/workngn/workngn/actions). If it stops, the last line says why. Nothing is public then.
3. Open the draft under [Releases](https://github.com/workngn/workngn/releases) and check it, as below.
4. Compare the image once more, right before the next step: [The image](#the-image). Then press "Publish release". A second job sends the Docker image to the registry, in a few minutes. Compare the digest that its summary shows, too.
5. **Only for the first version:** the image starts private. Open the package `workngn` in the organization's packages, choose "Package settings", and make it public. This can't be undone.
6. Add the links for downloading to `0.1.0.md` in `website/content/releases`, and publish the website, as [its README](../website/README.md#add-a-release) says. For the first version, its pages must stop saying that there is no release.

## Check a draft

- **The notes** say only what is true, above all under "What this version can't do yet".
- **The files are really ours.** Run `scripts/release.sh 0.1.0 v0.1.0` on your Mac, download `SHA256SUMS` from the draft into Downloads, and compare. No answer means that they are the same:

  ```bash
  diff <(grep -v workngn-image- ~/Downloads/SHA256SUMS) bin/release/0.1.0/SHA256SUMS
  ```

- **The image** is the exception, because it's never the same twice. The job has started it for both kinds of processor. To try it yourself, download it and run `docker load -i workngn-image-0.1.0.oci.tar`.

### The image

Whoever may write to the repository can change the files of a draft, also the image together with its checksum. The last job wouldn't notice. But the run that made the draft shows the checksum in its summary, and nobody can change that later.

1. Under [Actions](https://github.com/workngn/workngn/actions), open the run "Release" that you started with your tag. It names you and the tag. Copy the line under "The image of 0.1.0".
2. Delete an older `SHA256SUMS` from Downloads, and download it from the draft again.
3. Put the line between the quotes. No answer means that they are the same. **Otherwise don't publish.**

   ```bash
   diff <(echo "PASTE THE LINE HERE") <(grep workngn-image- ~/Downloads/SHA256SUMS)
   ```

4. After you publish, the summary of the new run names the image with its digest, `sha256:` and a long code. It must be the one from the first summary. If it's another one, somebody changed the image in between: [take the version back](#take-a-bad-version-back) as a dangerous one.

## Take a bad version back

**Still a draft:** delete the draft, then the tag with `git push origin :v0.1.0` and `git tag -d v0.1.0`. Correct the problem on `main`, and use the same number again.

**Already published:** people may have it, so **never use its number again**.

1. Open the release, choose "Edit", and write at the top what is wrong and what people should do.
2. If it's dangerous, remove it: `gh release edit v0.1.0 --draft` hides the files again. Delete the image under the package's versions. Keep the tag.
3. Correct the problem, and release the next number, such as `0.1.1`. Say in its notes what was wrong.
4. Going back to an older version needs the backup from before the upgrade: [Upgrade](own-server.md#upgrade).

## Why it works like this

- **The image waits as a file in the draft,** because the registry has no drafts. Once its page is public, each new image there is public at once. So the job sends it only after you publish. It sends what is in the release then, so compare the checksum right before.
- **There is no image called `latest`.** It would move people to a new version without a backup, and to a bad one too.
- **Rights:** the job that builds can only read. The one that makes the draft can write, and builds nothing. Only the last one reaches the registry. No pull request can start any of them.
- **Whoever may write to the repository can publish a version.** So give "write" only to those whom you trust with a release. Others work in a fork.
- **While a draft is made,** its files are in the run for a few minutes. Everyone signed in to GitHub could download them there. The job deletes them at the end.
