#!/usr/bin/env python3
# 窓口の画面(Racket)を、殻を通して確かめる(screens.sh から呼ぶ)。返ってきたものだけで判断する。
import http.client, json, re, sys, time, urllib.parse as up
H, P = "127.0.0.1", 8790
DATA = sys.argv[1]
ok = True
def req(method, path, body=None, headers=None, port=P):
    c = http.client.HTTPConnection(H, port, timeout=60)
    h = {"host": f"{H}:{port}"}; h.update(headers or {})
    if isinstance(body, (dict, list)): body = up.urlencode(body); h["content-type"] = "application/x-www-form-urlencoded"
    c.request(method, path, body=body, headers=h); r = c.getresponse()
    return r.status, {k.lower(): v for k, v in r.getheaders()}, r.read().decode("utf-8", "replace"), r.headers.get_all("set-cookie") or []
def check(name, cond, extra=""):
    global ok; ok &= bool(cond); print(("OK  " if cond else "NG  ") + name + (f"  {str(extra)[:300]}" if not cond else ""))

s, h, b, _ = req("GET", "/")
check("入る前は入口の画面", s == 200 and 'action="/enter"' in b and "sukhi アカウントでログイン" in b, (s, b[:200]))
s, h, b, _ = req("POST", "/enter", {"passphrase": "nope"})
check("合鍵ちがいは窓口へ戻す", s in (302, 303) and h.get("location") == "/?m=badkey", (s, h.get("location")))
s, h, b, _ = req("GET", "/?m=badkey")
check("窓口が言葉を出す", "合鍵が違うようです。" in b, b[:200])
s, h, b, _ = req("GET", "/?m=%3Cscript%3E")
check("知らない m は何も出さない", "<script>" not in b and "&lt;script" not in b, b[:300])
s, h, b, c = req("POST", "/enter", {"passphrase": "test-key"})
cookie = "; ".join(x.split(";")[0] for x in c)
check("入る", s in (302, 303) and "world_visit=" in cookie, (s, c))
J = {"cookie": cookie}

s, h, b, _ = req("GET", "/", None, J)
check("ホーム", s == 200 and "note.txt" in b and "2026-12-01" in b and "http://127.0.0.1:8790/mcp" in b and "いまは、扉が開いている。" in b, b[:400])
check("ファイル名はエスケープ", "a&amp;&lt;b&gt;.txt" in b and "<b>.txt" not in b, re.findall(r"a&[^<]*txt", b))
s, h, b, _ = req("GET", "/shared/note.txt", None, J)
check("共有のファイル(中身はエスケープ)", s == 200 and "hello &lt;b&gt;shared&lt;/b&gt;" in b, b[:300])
s, h, b, _ = req("GET", "/raw/shared_drive/note.txt", None, J)
check("raw はそのまま", s == 200 and b == "hello <b>shared</b>\n" and h.get("x-content-type-options") == "nosniff", (s, h, b))
s, h, b, _ = req("GET", "/raw/shared_drive/..%2F..%2Fx", None, J)
check("raw の抜け道は断る", s in (400, 404), s)
s, h, b, _ = req("GET", "/peek?path=desk&reason=" + up.quote("試し"), None, J)
check("踏み込む(机)", s == 200 and "memo.md" in b and "試し" in b, b[:300])
s, h, b, _ = req("GET", "/peek?path=diary", None, J)
check("日記には踏み込めない", s == 400, s)
s, h, b, _ = req("POST", "/peek", {"path": "desk/memo.md", "reason": "見る"}, J)
check("踏み込む(フォーム)", s == 302 and h.get("location", "").startswith("/peek?path=desk%2Fmemo.md"), (s, h.get("location")))
s, h, b, _ = req("GET", h.get("location", "/"), None, J)
check("踏み込んだファイル", s == 200 and "desk memo" in b, b[:300])
s, h, b, _ = req("GET", "/diary/public/2026-12-01", None, J)
check("公開の日記", s == 200 and "public diary body &lt;i&gt;" in b and "mood: calm" in b, b[:400])
s, h, b, _ = req("GET", "/diary/public/nope", None, J)
check("日付でないものは断る", s == 400, s)

s, h, b, _ = req("GET", "/publish", None, J)
check("公開の管理に候補", s == 200 and '<option value="site">' in b, b[:400])
s, h, b, _ = req("POST", "/publish", {"action": "publish", "folder": "site"}, J)
check("公開する", s == 303 and h.get("location") == "/publish?saved=published", (s, h))
s, h, b, _ = req("GET", "/open")
check("公開一覧(入らなくても見える)", s == 200 and "/open/site/" in b, b[:300])
s, h, b, _ = req("GET", "/open/site/")
check("公開ページ(束ねたデータは \\u003c)", s == 200 and '<script type="application/json" id="loka-bundle-data.txt">"{\\"a\\":\\"\\u003cx>\\"}"</script>' in b
      and "sandbox" in h.get("content-security-policy", ""), (b, h))
s, h, b, _ = req("GET", "/open/site/data.txt")
check("公開ページの中のファイル", s == 200 and b == '{"a":"<x>"}', b)
s, h, b, _ = req("GET", "/open/nope/")
check("無い公開ページ", s == 404, s)
s, h, b, _ = req("POST", "/publish", {"action": "unpublish", "folder": "site"}, J)
check("公開をやめる", s == 303 and h.get("location") == "/publish?saved=unpublished", (s, h))

s, h, b, _ = req("GET", "/settings", None, J)
check("設定に道具が並ぶ", s == 200 and 'name="tool"' in b and "声(sukhi)" in b, b[:300])
s, h, b, _ = req("POST", "/settings", "tool=clock_log&tool=not_a_tool", {**J, "content-type": "application/x-www-form-urlencoded"})
check("設定を保存", s == 302 and h.get("location") == "/settings?saved=1", (s, h))
saved = json.load(open(DATA + "/state/settings.json"))
check("settings.json(知らない道具は落とす)", saved.get("kuro43_", {}).get("readonly") == ["clock_log"], saved)
s, h, b, _ = req("GET", "/settings?saved=1", None, J)
check("保存した印", 'value="clock_log" checked="checked"' in b and "保存しました。" in b, re.findall(r'<input[^>]*clock_log[^>]*>', b))

team = f"なかま{int(time.time())}"
s, h, b, _ = req("POST", "/teams", {"name": team}, J)
loc = h.get("location", "")
check("チームを作る", s == 302 and loc.startswith("/team/"), (s, h, b[:200]))
s, h, b, _ = req("GET", loc, None, J)
check("チームの一枚", s == 200 and team in b and "kuro43_" in b, b[:300])

s, h, b, _ = req("GET", "/publish", None, {"x-loka-account": "kuro43_"})
check("外からの x-loka-account は効かない", s == 401, s)
s, h, b, _ = req("GET", "/", None, port=8792)
check("画面に直接(合鍵なし)は断る", s == 403, s)
s, h, b, _ = req("GET", "/publish", None, {"authorization": "Bearer test-key", "x-loka-account": "kuro43_"}, port=8792)
check("画面は 127.0.0.1 からの合鍵つきなら通す(殻の役)", s == 200, s)
s, h, b, _ = req("POST", "/leave", "", J)
check("出る", s in (302, 303), s)
print("ALL OK" if ok else "SOME NG")
sys.exit(0 if ok else 1)
