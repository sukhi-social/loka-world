#!/bin/bash
# 殻(Rust)と裏の Node・画面(Racket)を一時の WORLD_DATA で立て、認可の流れを最初から最後まで確かめる。
#   cargo build してから: bash shell/e2e/run.sh
# 8790(殻)と 8791(Node)を使う。終わったら両方止める。
set -u
HERE=$(cd "$(dirname "$0")" && pwd)
ROOT=$(cd "$HERE/../.." && pwd)
NODE=${NODE:-$(command -v node || command -v node-24)}
RACKET=${RACKET:-/usr/local/racket/bin/racket}  # Fedora の racket(8.18)ではなく、loka の Racket 9.3
S=$(mktemp -d)
mkdir -p "$S/state"
python3 - "$S/state/auth.json" <<'PY'
import json, sys, time
ms = int(time.time() * 1000)
json.dump({"clients": {}, "codes": {}, "refresh": {}, "tokens": {
    "a_from_node_before": {"client_id": "c_x", "scope": "world", "account": None, "expires_at": ms + 86400000},
    "a_expired": {"client_id": "c_x", "scope": "world", "account": None, "expires_at": 1}}}, open(sys.argv[1], "w"))
PY
cd "$ROOT"
export WORLD_DATA=$S WORLD_PASSPHRASE=test-key WORLD_CLOCK=off SUKHI_EAR=off WORLD_NODE_BIN=$NODE
WORLD_TRANSPORT=http WORLD_PORT=8791 WORLD_BEHIND_SHELL=1 "$NODE" node/server.mjs >"$S/node.log" 2>&1 & N=$!
"$RACKET" screens/main.rkt >"$S/screens.log" 2>&1 & K=$!
WORLD_PORT=8790 shell/target/debug/loka-shell >"$S/shell.log" 2>&1 & R=$!
trap 'kill $N $K $R 2>/dev/null; rm -rf "$S"' EXIT
curl -s --retry-connrefused --retry 30 --retry-delay 1 -o /dev/null http://127.0.0.1:8790/healthz
curl -s --retry-connrefused --retry 60 --retry-delay 1 -o /dev/null http://127.0.0.1:8792/
python3 -I "$HERE/oauth_e2e.py" "$S"
