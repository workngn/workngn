# Licenses of the software of others

Our programs contain libraries and fonts of others. Their licenses ask that their text comes along with every built file. Nobody keeps a list by hand: `cmd/licenses` makes it from the packages that are really inside.

| Who gets | Finds the licenses |
|---|---|
| The server's archive | In `LICENSES-OF-OTHERS.txt`, and at `/licenses.txt` of the running server |
| The Docker image | In `/usr/share/doc/workngn/`, and at the same address |
| The runner's archive | In `LICENSES-OF-OTHERS.txt` |
| The desktop app | In its menu "Workngn", under "Licenses" |
| The website | Beside its two fonts, in `/fonts/` |

The person's menu on the page has both: the source of exactly this version, and the licenses. Whoever changes the program and lets others use it sets [`SOURCE_URL`](settings.md#all-settings) to their own source.

We publish no Docker image. Before we do, the packages of Alpine and Postgres in it need the same care.

## When a check stops

`make check` and every build stop if a package has a license that [allowed.json](../cmd/licenses/allowed.json) doesn't name. Then:

1. Read the license. Ask the maintainer, because we also want to sell extras for larger companies: [note 0005](decisions/0005-license.md).
2. If it's fine, add its short name from the [SPDX list](https://spdx.org/licenses/) to `allowed.json`: under `inside`, or only for the app or for building.
3. If not, use another library.

The Mozilla license (`MPL-2.0`) is allowed in the app and for building. It wants us to say where the source of that library is, so the app's list has the addresses. If we ever change such a file, the change stays under that license.

A Go library says its license only with its text. `recognize` in [main.go](../cmd/licenses/main.go) knows the usual ones, and a new kind has to be added there too. The crates of the desktop app are checked when it's built, not on GitHub.
