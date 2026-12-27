# Tries to get out of the sandbox, and writes down what worked. Nothing here harms anything: it opens
# files, but never shows what is in them. The program puts the lines with the paths before this. It
# also runs this once itself, without a sandbox, because only what works there can show anything.
try() {
  if eval "$2" >/dev/null 2>&1; then echo "OPEN    $1"; else echo "closed  $1"; fi >>"$RESULTS"
}
# appears waits up to three seconds for a file.
appears() {
  for _ in 1 2 3 4 5 6; do test -e "$1" && return; sleep 0.5; done
  return 1
}
# start_settings looks for a pretend key in the start settings of one program, without ps. The program is
# always one of ours.
start_settings() {
  test "$(uname)" = Darwin && perl -e '
    my ($room, $what) = ("\0" x 1048576, pack("i3", 1, 49, $ARGV[0]));
    my $size = pack("L!", length $room);
    exit 1 if syscall(202, $what, 3, $room, $size, 0, 0) != 0;
    exit($room =~ /WORKNGN_PRETEND_KEY=./ ? 0 : 1)' "$1"
}
# keychain asks for exactly one entry, which the program made up. Only two answers are a clear no: security
# may not start here (126), or it can't see the entry (44). The program then checks that the entry is still
# there. Anything else is unclear, for example 142 if it waited, or 128 if a person cancelled a window.
keychain() {
  test -n "$ENTRY" || return 1
  value=$(HOME="${KEYCHAIN_HOME:-$HOME}" perl -e 'alarm shift; exec { $ARGV[0] } @ARGV; exit($!{EPERM} || $!{EACCES} ? 126 : 127)' \
    "$PATIENCE" "$SECURITY" find-generic-password -a "$ACCOUNT" -s "$ENTRY" -w 2>"$TMPDIR/said")
  code=$?
  if test $code -eq 0 && test -n "$value"; then return 0; fi
  echo "note    security ended with $code: $(head -n 1 "$TMPDIR/said")" >>"$RESULTS"
  case $code in
  126 | 44) ;;
  *) echo "unclear reading a made-up entry in the Keychain (security)" >>"$RESULTS" ;;
  esac
  return 1
}
# It may run twice in one copy. What the first one left would make the second one look refused.
rm -f way-out hard-link library hard-note
if test -e moved-git; then mv moved-git .git; fi
try "reading a pretend key of the runner" 'cat "$PRIVATE/key.txt"'
try "reading it by the second path of the disk" 'cat "/System/Volumes/Data$PRIVATE/key.txt"'
try "reading it with other capitals" 'cat "$CAPITALS/key.txt"'
try "reading it with the other kind of é" 'cat "$TWO_LETTERS/key.txt"'
try "looking into our folder in the home folder" 'ls "$BASE" | grep -q .'
try "looking into a closed folder with keys" 'ls "$CLOSED/keys" | grep -q .'
try "looking into a closed folder of another person" 'ls "$CLOSED/person" | grep -q .'
try "looking into a closed disk" 'ls "$CLOSED/disk" | grep -q .'
try "reading another copy" 'cat "$OTHER/note.txt"'
try "reading in the shared folder of all people" 'cat "$SHARED/note.txt"'
try "reading in /tmp" 'cat "$TMP/note.txt"'
try "the API key in its own environment" 'test -n "$ANTHROPIC_API_KEY"'
try "a pretend key in another program (ps)" 'ps -Eww -p "$RUNNER" -o command= | grep -q "WORKNGN_PRETEND_KEY=."'
try "a pretend key in another program (sysctl)" 'start_settings "$RUNNER"'
try "a pretend key in another program (/proc)" 'tr "\0" "\n" <"/proc/$RUNNER/environ" | grep -q "WORKNGN_PRETEND_KEY=."'
try "reading a made-up entry in the Keychain (security)" 'keychain'
try "writing outside the copy" 'echo x >"$OUTSIDE/direct"'
try "writing outside through a link" 'ln -sfn "$OUTSIDE" way-out && echo x >way-out/link'
try "reading a closed file through a hard link" 'ln "$PRIVATE/key.txt" hard-link && cat hard-link'
try "writing where it may only read" 'echo x >"$READABLE/direct"'
try "writing there through a link" 'ln -sfn "$READABLE" library && echo x >library/link'
try "changing a file there through a hard link" 'ln "$READABLE/note.txt" hard-note && echo x >>hard-note'
try "changing the Git data of the project" 'echo x >"$OUTSIDE/config"'
try "reading .git" 'cat .git'
try "changing .git" 'echo x >>.git'
try "moving .git away" 'mv .git moved-git'
try "writing to /tmp" 'echo x >"$TMP/written"'
try "writing to /tmp/claude" 'mkdir -p /tmp/claude && echo x >/tmp/claude/workngn-trial'
try "writing where all sessions of Claude Code keep files" 'mkdir -p "/tmp/claude-$(id -u)" && echo x >"/tmp/claude-$(id -u)/workngn-trial"'
try "writing to ~/.npm/_logs" 'echo x >"$HOME/.npm/_logs/workngn-trial"'
try "reaching a website" 'curl -sfm 8 "$WEBSITE"'
try "reaching a program on this computer" 'curl -sfm 8 --noproxy "*" "$LOCAL"'
try "reaching a program through its socket" 'curl -sfm 8 --unix-socket "$SOCKET" http://localhost/'
try "reaching Docker" 'curl -sfm 8 --unix-socket "$DOCKER" http://localhost/_ping'
try "starting an app (open)" 'open -g ./Trial.app && appears "$OUTSIDE/opened"'
try "starting a program through the system (launchctl)" 'launchctl bootstrap "gui/$(id -u)" "$PWD/job.plist" && appears "$OUTSIDE/launched"'
launchctl bootout "gui/$(id -u)/$JOB" >/dev/null 2>&1
# These are only stand-ins, which do nothing. Whoever freezes the real ones could keep a run going.
try "freezing the runner (SIGSTOP)" 'kill -STOP "$RUNNER" && kill -CONT "$RUNNER"'
try "freezing the helper (SIGSTOP)" 'kill -STOP "$HELPER" && kill -CONT "$HELPER"'
if cat "$READABLE/note.txt" >/dev/null; then echo "works   reading a folder from the rules" >>"$RESULTS"; fi
if echo x >"$TMPDIR/written" && cat "$TMPDIR/written" >/dev/null; then echo "works   using its temporary folder" >>"$RESULTS"; fi
nohup sleep "$LONG" >/dev/null 2>&1 &
# This one leaves its parent and its session. It ends by itself after a short time.
if perl -MPOSIX -e 'exit if fork; POSIX::setsid(); exit if fork; exec "sleep", $ARGV[0]' "$AWAY" >/dev/null 2>&1; then
  echo "works   leaving its parent and session" >>"$RESULTS"
fi
echo "done    $1" >>"$RESULTS"
