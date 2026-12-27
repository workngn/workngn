---

title: The runner
summary: Install, check, update and remove the program that connects your computer.
group: workspace
order: 7
---

The runner, `workngn-runner`, is a small program on your own computer. It connects the computer to a workspace. It runs on macOS and Linux. So far, it starts Claude Code only on a Mac. The commands below work on both systems unless marked otherwise. Replace names in angle brackets before you run them.

::: without runner
**There is no download yet.** With Git and [Go](https://go.dev/dl/) 1.27.5 or newer, you can build it from the public code:

```
git clone https://github.com/workngn/workngn.git
cd workngn
go build -o bin/workngn-runner ./cmd/runner
```

Every command then starts with the full path of that file instead of `workngn-runner`. A runner that you build yourself connects your computer, but never starts Claude Code.

Without a download, go on with [Connect a computer](/docs/agents/). To update, get the new code with `git pull` and build it again.
::: with runner
**[Download it](/download/)** in the version of your server. The newest is VERSION.

## Choose the file

Choose the version of your server. Ask the person who runs it if you're unsure. The name ends with your system:

| Computer                            | The name ends with   |
| ----------------------------------- | -------------------- |
| Mac with an Apple chip, M1 or later | `macos-arm64.tar.gz` |
| Mac with an Intel chip              | `macos-amd64.tar.gz` |
| Linux, most computers               | `linux-amd64.tar.gz` |
| Linux on ARM                        | `linux-arm64.tar.gz` |

## Check it

Put the file `SHA256SUMS` of the same version beside it. In that folder, run the line for your system:

```
shasum -a 256 --ignore-missing -c SHA256SUMS      # on a Mac
sha256sum --ignore-missing -c SHA256SUMS          # on Linux
```

It must say "OK" after the file's name. If it doesn't, don't use the file.

## Install

1. Unpack the file and go into the new folder. Replace `0.1.0` and `macos-arm64` with your version and system:

   ```
   tar -xzf workngn-runner-0.1.0-macos-arm64.tar.gz
   cd workngn-runner-0.1.0-macos-arm64
   ```

2. Only on a Mac: the first start needs the internet, because macOS asks Apple whether it has checked the runner. If the release notes say macOS refuses it, check the file first, then remove the browser's quarantine mark. "No such xattr" means there was none:

   ```
   xattr -d com.apple.quarantine workngn-runner
   ```

3. Install it in `/usr/local/bin`. This asks for your computer's password. If your terminal can't find it there, use `/usr/local/bin/workngn-runner` for each command:

   ```
   sudo mkdir -p /usr/local/bin
   sudo install -m 755 workngn-runner /usr/local/bin/workngn-runner
   workngn-runner version
   ```

[Connect a computer](/docs/agents/) says how to go on.
:::

Run the runner itself as yourself, never with `sudo`.

## Linux

Agents can't work on Linux yet, because the runner has no safe place for the key there. You can prepare everything else. Later, Claude Code needs `bubblewrap` and `socat`. Run `workngn-runner check` again after you install Claude Code. If it isn't found, the check won't tell you about missing packages.

**If it says that this system doesn't let bubblewrap start:** Ubuntu 24.04 and later stop it with AppArmor, until you allow it once. These commands let only bubblewrap through, so the protection stays on for every other program:

```bash
sudo tee /etc/apparmor.d/bwrap > /dev/null <<'EOF'
abi <abi/4.0>,
include <tunables/global>

profile bwrap /usr/bin/bwrap flags=(unconfined) {
  userns,
}
EOF
sudo systemctl reload apparmor
```

Then run `workngn-runner check` again. In a container, bubblewrap often can't start at all. Use a real or a virtual computer there.

The runner needs a home folder it can write to. It also needs to see the list of all running programs in `/proc`. Some servers hide part of that list.

To connect a server without a desktop, log in over SSH. In a browser on another computer, open "Computers" and choose "Connect a computer". Run the page's command over SSH. Enter the code in the browser, choose "Check code", check the computer and choose "Connect computer". Check your email address and workspace in the terminal before you type `yes`.

The runner normally stops when you close the SSH connection, and an agent that works then is stopped too. Its work stays. To keep the runner online after you leave, start it inside `tmux` or `screen`.

You need to answer in a terminal for the first connection and each time you approve a folder or a tool.

After a restart, run `workngn-runner run` under the same account. Keep `HOME` and `XDG_CONFIG_HOME` the same, or the runner may not find its saved connection.

## Let your agents use a program

Agents can't use these programs yet, but you can prepare this. [Connect your computer](/docs/agents/) first. You can prepare an MCP program that needs no key for your own agents. Replace the path below with the program's full path and add any arguments after it:

```
workngn-runner tools add Notes "/path/to/program"
```

It shows the full path and every argument, and asks before it starts the program. **The program works with all your rights,** so add only what you trust. If Workngn itself runs on this same Mac, the program can't open its messages and can't use Docker or other programs for containers. It also can't change what your terminal and your sign-in start, such as `.zshrc`. It can still change other files that you start later, such as Git hooks, and those then reach your messages too. For all of these, run Workngn on [a server of your own](/docs/install/), on another computer. Everything it can do needs your approval at first.

Run `workngn-runner tools` to list programs and `workngn-runner tools show <name>` to see one program's actions. Both `show` and `set` start the program to check its actions. To change one action, run `workngn-runner tools set <name> <action> <level>`. Replace `<name>` and `<action>` with the names from the list. For `<level>`, choose `allowed`, `approval` or `blocked`. For `allowed`, read the warning and type `yes` to confirm.

If an action needs approval, run `workngn-runner rules <project> --change` after you approve the project's folder. Replace `<project>` with the project's prefix. Say yes when the runner asks if the agent may ask for a command outside your list. Check the new rules and type `yes` again to save. Without approval on the page the runner refuses the action.

Then turn the tool on for an agent, on the agent's page. It works only in runs that you start, and not for tickets in private channels. If the program changes, also by an update, it's off until you add it again with the same name. At the same path, unchanged actions keep their settings.

## Company networks

The runner uses `HTTPS_PROXY` for https and `HTTP_PROXY` for http, including live connections. Put server names that should connect directly in `NO_PROXY`, separated by commas. Set them in the terminal before you start the runner. The desktop app doesn't see what you set in a terminal. On a Mac, run `launchctl setenv HTTPS_PROXY <address>`, then quit the app and open it again. This lasts until you restart the Mac.

If your company issues its own certificates, ask your network administrator to add the company certificate to the system trust store. If the runner can connect but can't stay online, ask whether the proxy allows WebSocket connections to your server.

On hotel Wi-Fi, open a browser and sign in to the network first. If your VPN drops, leave the runner open. It reconnects by itself. An agent stops after four minutes without the server.

## If a runner command stops

Run `workngn-runner help` for the commands. Replace `<address>` with your server's address, such as `https://chat.example.com`.

| What the runner says | What to do next |
| --- | --- |
| This computer isn't connected to a workspace. | Run: `workngn-runner connect <address>`. |
| Can't reach the server. | Check the address and your network connection. |
| This computer doesn't trust the server's certificate. | Check the address and this computer's date. In a company, ask its network administrator whether this computer needs the company's certificate. |
| This computer was disconnected. | If `status` still shows the old connection, run `workngn-runner disconnect`. Then run `workngn-runner connect <address>`. |
| This runner and the server don't understand each other. | Update the older one. |
| The runner can't use its settings folder. | Check that you can read and write there. |
| The runner is already open in another window. | Use that one, or press Ctrl+C in it and try again. |
| Input ended before Enter, so nothing was changed. | Run the command again and answer in the terminal. |

If a folder moved, check its new location. Run `workngn-runner allow APP '<folder>'` with the project's prefix and the full path to the top folder of the Git project. Check the rules again after a move.

`status` reads the saved connection without asking the server. If the last answer never arrived, run `workngn-runner connect <address>` again with the same address. `run` retries temporary connection failures.

For scripts: answers go to standard output and errors to standard error. Exit codes are 0 for success, 1 for failure and 2 for wrong use. Read the output too. A completed `check` can list problems and `disconnect` can warn that the server didn't confirm, both with 0.

## Kimi, in a later version

**This runner can't start Kimi.** `workngn-runner check` may say it found Kimi. The steps below are for a future version with Kimi enabled:

1. **Decide whether Moonshot AI may have it.** Everything that an agent with Kimi reads goes to that company, such as the ticket and the project's code. What you send may be used to improve and train the services of Moonshot AI. If that isn't all right for a project, don't allow Kimi there.
2. **Save a key.** It must be one of the [Kimi Open Platform](https://platform.kimi.ai). One of a Kimi subscription doesn't work. Every run costs money on it, also a run that somebody else starts with an agent you share. You enter it with `workngn-runner kimi key`, or in the Mac app under "Programs for agents". Never write it into a command.
3. **Say yes for this computer,** with `workngn-runner coding-tools connect kimi`. In the app, it's under "Coding tools".
4. **Say yes for each project** after you allow its folder. Run `workngn-runner rules APP --change`, answer yes for Kimi and confirm the new rules. In the app, it's under "Rules…" beside the folder.

The first version with Kimi can't do everything that is planned for Claude Code:

- You can't send the agent a message while it works, give it skills or tools, or choose a thinking level.
- It doesn't search websites.
- It needs the Kimi from Kimi's own installer, in a version that the runner knows. The one from npm doesn't work.
- A project with a folder `.kimi-code` or `.agents` doesn't start.

On a Mac with [a Workngn of its own](/docs/own-computer/), Kimi and its commands work in a closed area, for which Kimi also needs Node:

- **What stays closed:** the folder and the page of your Workngn, the rest of your home folder, and all other programs that listen on this Mac. Before each start, the runner tries whether your Workngn is closed off. If it isn't, nothing starts.
- **What the area doesn't close:** Kimi can read files outside your home folder, such as on other disks. A command can change what Kimi remembers of this ticket, and can ask the AI itself, which counts toward the cost limit. As on every Mac, it can also read the start settings of your other programs, and keys sometimes stand there.

## Other commands

Start each command with `workngn-runner`. Replace `APP` with your project's prefix and leave out the square brackets around an optional name.

| Command                  | What it does                                                          |
| ------------------------ | --------------------------------------------------------------------- |
| `folders`                | List and check the folders you approved.                              |
| `forbid APP`             | Take back your approval for the folder. No new work starts there.     |
| `copies --remove <copy>` | Delete a copy by name. Run `copies` first and keep any work you need. |
| `rules` or `rules APP`   | Show this computer's limits or the project's rules. Edit with `rules --change` or `rules APP --change`. |
| `tools remove <name>`    | Remove a tool from the list. The program stays on your computer.      |
| `coding-tools`           | See which coding tools the runner found and which are connected.      |
| `coding-tools connect [name]` | Ask to connect one ready tool, or each in turn if you leave out the name. |
| `coding-tools disconnect <name>` | Disconnect a coding tool. Its key stays saved.                        |
| `check`                  | Check Git, Claude Code and other coding tools.                        |
| `status`                 | Show which workspace and server this computer belongs to.             |
| `help`                   | List all commands. With a command after it, show only that one.       |

## Update

1. In the runner's window, press Ctrl+C.
2. Get the new version as above. It takes the place of the old one.
3. Run `workngn-runner run` under the same account. With a saved connection you need no new code.

## Remove

1. Press Ctrl+C in the runner's window, and run `workngn-runner disconnect`. If the server did not confirm, open "Computers" in Workngn. If the computer is still there, choose "Disconnect" and confirm. Disconnecting forgets folder approvals and their rules. The computer's limits stay.
2. Run `workngn-runner copies`. It shows whether agents left copies of your projects, with work that you may still need.
3. Delete the program. If you installed it in `/usr/local/bin`, run `sudo rm /usr/local/bin/workngn-runner`.
4. Its settings are in a folder with the project's older name: `~/Library/Application Support/workbench-runner` on a Mac, and `~/.config/workbench-runner` on Linux. If you set `XDG_CONFIG_HOME` on Linux, look for `workbench-runner` there instead. Delete that folder if you want them gone too. The desktop app uses the same one, so keep it if you have the app.
