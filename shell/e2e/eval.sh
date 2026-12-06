#!/bin/bash
# 殻(Rust)・画面(Racket)・Node を、一時の WORLD_DATA で立てて、rhombus_eval を確かめる。
#   bash shell/e2e/eval.sh [WORLD_DATA]   (渡さなければ、空の部屋を作る)
set -u
HERE=$(cd "$(dirname "$0")" && pwd)
ROOT=$(cd "$HERE/../.." && pwd)
NODE=${NODE:-$(command -v node || command -v node-24)}
RACKET=${RACKET:-/usr/local/racket/bin/racket}  # Fedora の racket(8.18)ではなく、loka の Racket 9.3
S=${1:-$(mktemp -d)}
mkdir -p "$S/state" "$S/room/users/kuro43_/desk" "$S/room/users/kuro43_/shared_drive"
printf "x\n" > "$S/room/users/kuro43_/desk/x.md"; printf "y\n" > "$S/room/users/kuro43_/desk/y.md"
cd "$ROOT"
"$(dirname "$RACKET")/raco" make rhombus/tool_host.rhm || exit 1
export NODE RACKET WORLD_RHOMBUS=1 WORLD_DATA=$S WORLD_PASSPHRASE=test-key WORLD_CLOCK=off SUKHI_EAR=off WORLD_NODE_BIN=$NODE
WORLD_TRANSPORT=http WORLD_PORT=8791 WORLD_BEHIND_SHELL=1 "$NODE" node/server.mjs >"$S/node.log" 2>&1 & N=$!
"$RACKET" screens/main.rkt >"$S/screens.log" 2>&1 & K=$!
WORLD_PORT=8790 shell/target/debug/loka-shell >"$S/shell.log" 2>&1 & R=$!
trap 'kill $N $K $R 2>/dev/null' EXIT
curl -s --retry-connrefused --retry 60 --retry-delay 1 -o /dev/null http://127.0.0.1:8790/healthz
curl -s --retry-connrefused --retry 60 --retry-delay 1 -o /dev/null http://127.0.0.1:8792/
python3 -I "$HERE/eval_e2e.py" "$S"; rc=$?
[ $rc -ne 0 ] && { echo "== screens.log"; tail -20 "$S/screens.log"; echo "== shell.log"; tail -5 "$S/shell.log"; }
exit $rc
