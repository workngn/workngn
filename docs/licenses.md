# Licenses of the software of others

Our programs contain libraries and fonts of others. Their licenses ask that their text comes along with every built file. Nobody keeps a list by hand: `cmd/licenses` makes it from the packages that are really inside.

| Who gets | Finds the licenses |
|---|---|
| The server's archive | In `LICENSES-OF-OTHERS.txt`, and at `/licenses.txt` of the running server |
| The Docker image | In `/usr/share/doc/workngn/`, and at the same address. They include the system around the server: Alpine, and the programs of Postgres that make backups |
| The runner's archive | In `LICENSES-OF-OTHERS.txt` |
| The desktop app | In the menu with its name, under "Licenses" |

The person's menu on the page has both: the source of exactly this version, and the licenses. Whoever changes the program and lets others use it sets [`SOURCE_URL`](settings.md#all-settings) to their own source.

The [small Postgres](postgres.md) that we build for the Mac has its own `LICENSES-OF-OTHERS.txt`. It's a copy of `cmd/licenses/postgres.txt`. The desktop app for the Mac has that Postgres and the server inside, so its list names their parts too.

The image that `compose.yaml` takes for the database is not ours. It's Docker's official image of Postgres.

## The system in the image

Alpine's packages name their license, but don't bring its text. So `cmd/licenses/system` has the notices of each one, copied from its source. The file has the name that Alpine calls the origin. For each package, the list also says where its source and Alpine's changes to it are.

These are programs of their own beside our server, so they may have licenses that a library inside it may not, such as the GPL. `besideTheServerToo` in `allowed.json` names them.

If Alpine brings a package or a license that we don't know, an own server is still built, and the list says that something is missing. `scripts/image.sh` stops then, so we never publish such an image. Look at the source that the list names. Add the notices of the package, and the license to `allowed.json` if it's fine.

## When a check stops

`make check` and every build stop if a package has a license that [allowed.json](../cmd/licenses/allowed.json) doesn't name. If only the text is missing, find it at the source of the package. For a crate, the usual text goes into `cmd/licenses/texts`. If the license is new:

1. Read the license. Ask the maintainer, because we also want to sell extras for larger companies: [note 0005](decisions/0005-license.md).
2. If it's fine, add its short name from the [SPDX list](https://spdx.org/licenses/) to `allowed.json`: under `inside`, or under `insideTheAppToo` or `onlyForBuildingToo`.
3. If not, use another library.

The Mozilla license (`MPL-2.0`) is allowed in the app and for building. It wants us to say where the source of that library is, so the app's list has the addresses. If we ever change such a file, the change stays under that license.

A Go library says its license only with its text. `recognize` in [main.go](../cmd/licenses/main.go) knows the usual ones, and a new kind has to be added there too. The crates of the desktop app are checked when it's built, also on GitHub, but not by `make check`.
