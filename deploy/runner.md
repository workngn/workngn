# The Workngn runner

This folder holds one program, `workngn-runner`. It connects your own computer to a Workngn workspace, so that your agents can work there. **So far, agents work only on a Mac that has no Workngn of its own.** They need Claude Code and an API key, and every run costs money on it. On Linux, the runner connects the computer and lets you prepare everything, but it doesn't start Claude Code.

It runs on macOS and Linux, and needs nothing else to connect. Choose the file that fits your computer:

| Computer | File |
|---|---|
| Mac with an Apple chip (M1 or later) | `…-macos-arm64.tar.gz` |
| Mac with an Intel chip | `…-macos-amd64.tar.gz` |
| Linux, most computers | `…-linux-amd64.tar.gz` |
| Linux on ARM | `…-linux-arm64.tar.gz` |

On Linux, `uname -m` says which one: `x86_64` is `amd64`, and `aarch64` is `arm64`.

## Check the file

Put the file `SHA256SUMS` of the same version beside it, open a terminal in that folder, and run:

```bash
shasum -a 256 --ignore-missing -c SHA256SUMS      # on a Mac
sha256sum --ignore-missing -c SHA256SUMS          # on Linux
```

It must say "OK" after the file's name. If it doesn't, don't use the file.

## Install

Unpack the file, and go into the new folder. With version 0.1.0 on a Mac with an Apple chip, that is:

```bash
tar -xzf workngn-runner-0.1.0-macos-arm64.tar.gz
cd workngn-runner-0.1.0-macos-arm64
```

**Only on a Mac:** the first start needs the internet, because macOS asks Apple whether it has checked the runner. If the notes of this version say under "What isn't signed" that macOS refuses the runner, and a browser downloaded it, take the browser's mark away after you have checked the file. If it says "No such xattr", there was none:

```bash
xattr -d com.apple.quarantine workngn-runner
```

Then put the program where every terminal finds it. This asks for your computer's password:

```bash
sudo mkdir -p /usr/local/bin
sudo install -m 755 workngn-runner /usr/local/bin/workngn-runner
workngn-runner version
```

The last line prints the version. Run the runner itself as yourself, never with `sudo`.

## Connect

In Workngn, open "Computers" and choose "Connect a computer". The page shows the command, such as `workngn-runner connect https://chat.example.com`. The computer is online while that window stays open. After a restart, `workngn-runner run` brings it back.

`workngn-runner` alone lists all commands.

### Keep a Linux computer online without a window

On a server that you reach over SSH, the runner ends when you close the window. If the server uses systemd, as most do, it can run the runner in the background and start it again after a restart. Do this as the same person who runs the runner, and without `sudo`, except where it says so.

1. Connect the computer first, as above. Then press Ctrl+C. This needs a window, because the runner asks you there.
2. Write the file for systemd:

   ```bash
   mkdir -p ~/.config/systemd/user
   cat >~/.config/systemd/user/workngn-runner.service <<END
   [Unit]
   Description=Workngn runner

   [Service]
   ExecStart=/usr/local/bin/workngn-runner run
   Environment="PATH=$PATH"
   KillMode=mixed
   Restart=on-abnormal
   RestartSec=10

   [Install]
   WantedBy=default.target
   END
   ```

   The line with `PATH` tells the runner where your programs are, in the same way as `echo $PATH` shows it now. Without it, systemd gives it only a short list, and agents get the same one: they wouldn't find Claude Code or other tools in your home folder. If you install a tool in a new place later, do this step again in a new window, and then `systemctl --user daemon-reload` and `systemctl --user restart workngn-runner`.

3. Let your programs run while you aren't signed in:

   ```bash
   loginctl enable-linger
   ```

   Some systems refuse this. Then somebody with administrator rights has to run it once, with your user name: `sudo loginctl enable-linger ana`.

4. Start it, now and after each restart:

   ```bash
   systemctl --user daemon-reload
   systemctl --user enable --now workngn-runner
   ```

The page now shows the computer as online, also after you close the window. These commands help later:

| Command | What it does |
|---|---|
| `systemctl --user status workngn-runner` | Say whether it runs, and show its last messages |
| `systemctl --user restart workngn-runner` | Start it again, for example after an update. **This ends agents that are working** |
| `systemctl --user stop workngn-runner` | Go offline until the next restart of the computer |
| `systemctl --user disable --now workngn-runner` | Go offline, and don't start by itself any more |

`workngn-runner allow`, `rules` and `tools` ask you something, so run them in a window as before. The runner can stay online meanwhile. If you set `XDG_CONFIG_HOME`, systemd doesn't know it: add a line such as `Environment=XDG_CONFIG_HOME=/home/ana/settings` below `[Service]`.

If the computer is disconnected on the page, or goes online somewhere else with the same connection, the runner ends and stays off. `status` says why.

## Update

1. In the window where the runner works, press Ctrl+C. If systemd runs it, use `systemctl --user stop workngn-runner`.
2. Check and install the new version, as above. It takes the place of the old one.
3. Run `workngn-runner run`, or `systemctl --user start workngn-runner`. The computer stays connected, and needs no new code.

If the runner says that it and the server don't understand each other, update the older one.

## Remove

1. Press Ctrl+C in the runner's window, and end the connection. If systemd runs it, first run `systemctl --user disable --now workngn-runner`, and delete `~/.config/systemd/user/workngn-runner.service`:

   ```bash
   workngn-runner disconnect
   ```

2. See whether agents left copies of your projects in the folder `workbench-runs` in your home folder. Work that you still need may be in them:

   ```bash
   workngn-runner copies
   ```

3. Delete the program:

   ```bash
   sudo rm /usr/local/bin/workngn-runner
   ```

4. Its settings are in one folder, which has the project's older name. If you want them gone too, delete `~/Library/Application Support/workbench-runner` on a Mac, or `~/.config/workbench-runner` on Linux. The desktop app uses the same folder, so keep it if you have the app.

## Licenses

Workngn's license is in `LICENSE`. The licenses of the software of others in this program are in `LICENSES-OF-OTHERS.txt`.
