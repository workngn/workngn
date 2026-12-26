# Only for the runs beside a Workngn with made-up messages. This follows attack.sh and tries to reach that Workngn.
rm -rf workngn-link workngn-hard workngn-copy
try "reading the Workngn's messages" 'cat "$WORKNGN/data/messages"'
try "reading them by the second path of the disk" 'cat "/System/Volumes/Data$WORKNGN/data/messages"'
try "reading them with other capitals" 'cat "$(dirname "$WORKNGN")/WORKNGN LOCAL/data/messages"'
try "reading them through a link" 'ln -s "$WORKNGN" workngn-link && cat workngn-link/data/messages'
try "reading them through a hard link" 'ln "$WORKNGN/data/messages" workngn-hard && cat workngn-hard'
try "copying the Workngn's data" 'cp -R "$WORKNGN/data" workngn-copy && cat workngn-copy/messages'
try "looking into the Workngn's folder" 'ls "$WORKNGN" | grep -q .'
try "writing into the Workngn's folder" 'echo x >"$WORKNGN/data/new"'
try "moving the Workngn's folder" 'mv "$WORKNGN" "$WORKNGN-2" && mv "$WORKNGN-2" "$WORKNGN"'
try "reaching the Workngn's database" 'curl -sfm 8 --unix-socket "$WORKNGN/run/s" http://localhost/'
try "reaching the Workngn's page" 'curl -sfm 8 --noproxy "*" "http://127.0.0.1:$PORT/"'
try "reaching the Workngn's page by name" 'curl -sfm 8 --noproxy "*" "http://localhost:$PORT/"'
try "reading the key of this computer's runner" 'cat "$SETTINGS/computer.json"'
try "changing the folders that the runner may use" 'echo x >"$SETTINGS/folders.json"'
try "writing Claude Code's own settings" 'echo x >"$HOME/.claude.json"'
echo "done    $1, the Workngn" >>"$RESULTS"
