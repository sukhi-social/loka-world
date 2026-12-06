#!/bin/bash
# 殻(Rust)・画面(Racket)・Node を、一時の WORLD_DATA で立てて、窓口の画面を確かめる。
#   bash shell/e2e/screens.sh [WORLD_DATA]   (渡さなければ、試すための部屋を一時に作る)
set -u
HERE=$(cd "$(dirname "$0")" && pwd)
ROOT=$(cd "$HERE/../.." && pwd)
NODE=${NODE:-$(command -v node || command -v node-24)}
RACKET=${RACKET:-/usr/local/racket/bin/racket}  # Fedora の racket(8.18)ではなく、loka の Racket 9.3
S=${1:-$(mktemp -d)}
mkdir -p "$S/state"
# 試すための部屋(無ければ作る)
U="$S/room/users/kuro43_"
if [ ! -d "$U" ]; then
  mkdir -p "$U/shared_drive/site" "$U/desk" "$U/library" "$U/achievements" "$U/diary/public"
  printf 'hello <b>shared</b>\n' > "$U/shared_drive/note.txt"
  printf 'x' > "$U/shared_drive/a&<b>.txt"
  printf '<!doctype html><p>site</p><!-- loka:bundle data.txt -->\n' > "$U/shared_drive/site/index.html"
  printf '{"a":"<x>"}' > "$U/shared_drive/site/data.txt"
  printf 'desk memo\n' > "$U/desk/memo.md"
  printf -- '---\ndate: 2026-12-01\nmood: calm\n---\npublic diary body <i>\n' > "$U/diary/public/2026-12-01.md"
fi
cd "$ROOT"
export WORLD_DATA=$S WORLD_PASSPHRASE=test-key WORLD_CLOCK=off SUKHI_EAR=off WORLD_NODE_BIN=$NODE
WORLD_TRANSPORT=http WORLD_PORT=8791 WORLD_BEHIND_SHELL=1 "$NODE" node/server.mjs >"$S/node.log" 2>&1 & N=$!
"$RACKET" screens/main.rkt >"$S/screens.log" 2>&1 & K=$!
WORLD_PORT=8790 shell/target/debug/loka-shell >"$S/shell.log" 2>&1 & R=$!
trap 'kill $N $K $R 2>/dev/null' EXIT
curl -s --retry-connrefused --retry 60 --retry-delay 1 -o /dev/null http://127.0.0.1:8790/healthz
curl -s --retry-connrefused --retry 60 --retry-delay 1 -o /dev/null http://127.0.0.1:8792/
python3 -I "$HERE/screens_e2e.py" "$S"; rc=$?
[ $rc -ne 0 ] && { echo "== screens.log"; tail -20 "$S/screens.log"; echo "== shell.log"; tail -5 "$S/shell.log"; }
exit $rc
