#!/bin/sh
# pagehost.c(sara の頁を動かす本体)を作る。生成物なので git には置かない。
#
#   SARALIB=path/to/saralib-std SARA2C=path/to/sara2c sh world/pagehost/gen.sh
#
# ふだんは Dockerfile が呼ぶ。使う saralib-std には std/ui が要る。
set -eu
HERE=$(cd "$(dirname "$0")" && pwd)
SARALIB=${SARALIB:?saralib-std の場所を SARALIB に}
SARA2C=${SARA2C:?sara2c の場所を SARA2C に}
TMP=$(mktemp -d)
trap 'rm -rf "$TMP"' EXIT

# std の全部を、ひとつの sara の文字列にする
{ printf 'stdText := "'
  cat "$SARALIB"/std/*.sara "$SARALIB"/std/ui/ui.sara |
    awk '{ gsub(/\\/, "\\\\"); gsub(/"/, "\\\""); gsub(/\t/, "\\t"); gsub(/\r/, ""); printf "%s\\n", $0 }'
  printf '";\n'
} > "$TMP/std.txt"
sed -e '/^@@STD@@$/{' -e "r $TMP/std.txt" -e 'd' -e '}' "$HERE/front.sara" > "$TMP/pagehost.sara"
SARALIB="$SARALIB" "$SARA2C" "$TMP/pagehost.sara" -o "$TMP/out.c"

awk -v port="$HERE/port.c" '
  { print }
  /^PN_API inline const char \*pn_str_data\(/ { while ((getline l < port) > 0) print l; a++; next }
  END { if (a != 1) exit 1 }
' "$TMP/out.c" > "$TMP/a.c"
awk '
  /^  userText = str_[0-9]+;$/ { print "  userText = port_read_user();"; u++; next }
  $0 == "  fputs(\"main = \", stdout);" { print "  fwrite(pn_str_data(main_value), 1, main_value->n, stdout);"; getline; getline; m++; next }
  { print }
  END { if (u != 1 || m != 1) exit 1 }
' "$TMP/a.c" > "$HERE/pagehost.c"
echo "書いた: $HERE/pagehost.c"
