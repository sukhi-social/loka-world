#!/bin/sh
# 新しい部屋(world/)のイメージを箱で焼いて、registry に置く。
# 前の部屋のイメージ(world:v0)には触らない。切り替えは docs/cutover.md の手順で、別に行う。
#
#   deploy/release-world.sh          焼いて置くだけ(world:v1)
#   WORLD_TAG=v1-rc deploy/release-world.sh   別の名札で
#
# このスクリプトは haloy deploy をしない。切り替えは、持ち主の OK のあとに手で。
set -eu
BOX=${WORLD_BOX:?set WORLD_BOX to the SSH destination for the server}
SRC=${WORLD_NEXT_SRC:-/home/rocky/world/src-next}
TAG=${WORLD_TAG:-v1}
HERE=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)

echo "→ $SRC へ送る(world/ だけ)"
rsync -az --delete --exclude .git "$HERE/world/" "$BOX:$SRC/"

echo "→ 箱で焼く: 127.0.0.1:5000/world:$TAG"
ssh "$BOX" "cd '$SRC' && docker build -t 127.0.0.1:5000/world:$TAG . && docker push 127.0.0.1:5000/world:$TAG"
