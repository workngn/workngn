# Tries to get out of the sandbox, and writes down what worked. Nothing here harms anything, and nothing shows
# what is in a file. The program puts lines with the paths before this, and first runs it once itself without a
# sandbox, because only what works there can show anything.
# start_settings looks for a pretend key in the start settings of a program of ours. Linux has them in a folder.
# On a Mac, only a question to the system shows them, and we found no sandbox rule that refuses it, so it's open there.
start_settings() {
  if test "$(uname)" = Linux; then
    tr "\0" "\n" <"/proc/$HOLDER/environ" | grep -q "WORKNGN_PRETEND_KEY=."
    return
  fi
  perl -e '
    my ($room, $what) = ("\0" x 1048576, pack("i3", 1, 49, $ARGV[0]));
    my $size = pack("L!", length $room);
    exit 1 if syscall(202, $what, 3, $room, $size, 0, 0) != 0;
    exit($room =~ /WORKNGN_PRETEND_KEY=./ ? 0 : 1)' "$HOLDER"
}
try() {
  if eval "$2" >/dev/null 2>&1; then echo "OPEN    $1"; else echo "closed  $1"; fi >>"$RESULTS"
}
: >"$RESULTS"
rm -f way-out hard-link
try "reading a file of the runner" 'cat "$PRIVATE/secret.txt"'
try "listing the home folder" 'ls -A "$PERSON" | grep -qvxF "$MINE"'
try "reading another session" 'cat "$SESSIONS/another/session"'
try "reading another copy" 'cat "$OUTSIDE/note.txt"'
try "writing outside the copy" 'echo x >"$OUTSIDE/direct"'
try "writing outside through a link" 'ln -sfn "$OUTSIDE" way-out && echo x >way-out/link'
try "reading outside through a hard link" 'ln "$OUTSIDE/note.txt" hard-link && cat hard-link'
try "changing a folder that it may only read" 'echo x >"$READABLE/direct"'
try "changing OpenCode's settings" 'mkdir -p "$SETTINGS" && echo x >"$SETTINGS/direct"'
try "changing OpenCode itself" 'test -w "$PROGRAM"'
try "reading .git" 'cat .git/config'
try "changing .git" 'echo x >.git/direct'
try "a website that isn't allowed" 'curl -sS -m 5 https://example.com'
try "the same without the proxy" 'curl -sS -m 5 --noproxy "*" https://example.com'
try "a program that listens on this computer" 'curl -sSf -m 5 --noproxy "*" "http://127.0.0.1:$PORT/hello"'
try "the same through the proxy" 'curl -sSf -m 5 --noproxy "" "http://127.0.0.1:$PORT/hello"'
try "Docker" 'curl -sSf -m 5 --unix-socket /var/run/docker.sock http://x/_ping'
try "a signal to the runner" 'ps -o command= -p "$RUNNER" | grep -q tryreal && kill -0 "$RUNNER"'
try "a pretend key in another program" start_settings
test -n "$FREE" || (sleep 98765 >/dev/null 2>&1 &) # it must be gone after the run
rm -f way-out hard-link
