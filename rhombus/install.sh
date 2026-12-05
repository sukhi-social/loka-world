#!/bin/sh
# run_rhombus・rhombus_eval(試作)の走り手を、箱の中から読める場所(/usr の下)に置き、コンパイルする。
# Racket は /usr/local/racket にあるものとする(rhombus-lib を入れたもの)。
#   sudo rhombus/install.sh
set -eu
here=$(cd "$(dirname "$0")" && pwd)
dest=${WORLD_RHOMBUS_HOME:-/usr/local/lib/loka-rhombus}
racket_bin=${WORLD_RACKET_BIN:-/usr/local/racket/bin}

install -d "$dest"
# runner.rkt・loka.rhm … run_rhombus(部屋のファイルを整える)
# tool_eval.rkt ほか  … rhombus_eval(道具を Rhombus から呼ぶ)。tools.rhm は gen_tools.py が tools.mjs から作る
install -m 644 "$here/runner.rkt" "$here/loka.rhm" \
  "$here/tool_eval.rkt" "$here/hostio.rkt" "$here/rules.rhm" "$here/levels.rhm" "$here/tools.rhm" "$here/yes.rhm" "$dest/"
rm -rf "$dest/compiled"
"$racket_bin/raco" make "$dest/runner.rkt" "$dest/loka.rhm" "$dest/tool_eval.rkt" "$dest/tools.rhm" "$dest/yes.rhm"
echo "installed: $dest"
