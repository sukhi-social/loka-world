#!/usr/bin/env python3
# 殻の認可の流れを、最初から最後まで(run.sh から呼ぶ)。報告ではなく、返ってきたものだけで判断する。
import base64, hashlib, http.client, json, re, sys, urllib.parse as up
H, P = "127.0.0.1", 8790
ok = True
def req(method, path, body=None, headers=None):
    c = http.client.HTTPConnection(H, P, timeout=30)
    h = {"host": f"{H}:{P}"}; h.update(headers or {})
    if isinstance(body, dict): body = up.urlencode(body); h.setdefault("content-type", "application/x-www-form-urlencoded")
    c.request(method, path, body=body, headers=h); r = c.getresponse()
    return r.status, {k.lower(): v for k, v in r.getheaders()}, r.read().decode(), r.headers.get_all("set-cookie") or []
def check(name, cond, extra=""):
    global ok; ok &= bool(cond); print(("OK  " if cond else "NG  ") + name + (f"  {extra}" if extra and not cond else ""))
def mcp(token, method="tools/list"):
    return req("POST", "/mcp", json.dumps({"jsonrpc": "2.0", "id": 1, "method": method, "params": {}}),
               {"authorization": f"Bearer {token}", "content-type": "application/json", "accept": "application/json, text/event-stream", "mcp-protocol-version": "2025-06-18"})

s, h, b, _ = req("GET", "/.well-known/oauth-authorization-server")
check("メタデータ", s == 200 and json.loads(b)["token_endpoint"].endswith("/oauth/token") and h.get("access-control-allow-origin") == "*", b)
s, h, b, _ = req("POST", "/oauth/register", json.dumps({"client_name": "t", "redirect_uris": ["https://client.example/cb"]}), {"content-type": "application/json"})
client = json.loads(b); cid = client["client_id"]
check("DCR", s == 201 and cid.startswith("c_"), b)

verifier = "v" * 50
challenge = base64.urlsafe_b64encode(hashlib.sha256(verifier.encode()).digest()).rstrip(b"=").decode()
q = {"response_type": "code", "client_id": cid, "redirect_uri": "https://client.example/cb", "state": "st1",
     "code_challenge": challenge, "code_challenge_method": "S256", "scope": "world"}
s, h, b, _ = req("GET", "/oauth/authorize?" + up.urlencode(q))
check("同意の画面", s == 200 and "合鍵で渡す" in b and 'name="code_challenge"' in b, s)
s, h, b, _ = req("GET", "/oauth/authorize?" + up.urlencode({**q, "redirect_uri": "https://evil.example/cb"}))
check("違う redirect_uri は止める(相手に送らない)", s == 400 and "location" not in h, s)
s, h, b, _ = req("POST", "/oauth/authorize", {**q, "passphrase": "wrong"})
check("合鍵ちがい", s == 200 and "合鍵が違う" in b, s)
s, h, b, _ = req("POST", "/oauth/authorize", {**q, "passphrase": "test-key"})
loc = h.get("location", ""); qs = dict(up.parse_qsl(up.urlparse(loc).query))
check("code が返る", s in (302, 303) and loc.startswith("https://client.example/cb") and qs.get("state") == "st1" and qs.get("code"), f"{s} {loc}")
code = qs.get("code", "")

tok = {"grant_type": "authorization_code", "code": code, "redirect_uri": "https://client.example/cb", "client_id": cid}
s, h, b, _ = req("POST", "/oauth/token", {**tok, "code_verifier": "x" * 50})
check("PKCE ちがいは断る", s == 400, f"{s} {b}")
s, h, b, _ = req("POST", "/oauth/token", {**tok, "code_verifier": verifier})
check("code は一度だけ(PKCE ちがいで使われた)", s == 400, f"{s} {b}")

# もう一度、正しく
s, h, b, _ = req("POST", "/oauth/authorize", {**q, "passphrase": "test-key"})
code = dict(up.parse_qsl(up.urlparse(h.get("location", "")).query)).get("code", "")
s, h, b, _ = req("POST", "/oauth/token", {**tok, "code": code, "code_verifier": verifier})
t = json.loads(b) if b.startswith("{") else {}
check("token が出る", s == 200 and t.get("access_token", "").startswith("a_") and t.get("refresh_token", "").startswith("r_"), f"{s} {b}")
check("token の窓口は CORS と no-store", h.get("access-control-allow-origin") == "*" and h.get("cache-control") == "no-store", h)
s, h, b, _ = mcp(t.get("access_token", ""))
check("出た token で /mcp", s == 200 and "loka_tools" in b, f"{s} {b[:200]}")
auth = json.load(open(sys.argv[1] + "/state/auth.json"))
check("auth.json は Node と同じ形(持ち主は null)", auth["tokens"][t["access_token"]]["account"] is None and auth["tokens"][t["access_token"]]["client_id"] == cid, auth["tokens"].get(t.get("access_token")))

s, h, b, _ = req("POST", "/oauth/token", {"grant_type": "refresh_token", "refresh_token": t["refresh_token"], "client_id": cid})
t2 = json.loads(b) if b.startswith("{") else {}
check("refresh で新しい一組", s == 200 and t2.get("access_token") not in (None, t["access_token"]), f"{s} {b}")
s, h, b, _ = req("POST", "/oauth/token", {"grant_type": "refresh_token", "refresh_token": t["refresh_token"], "client_id": cid})
check("古い refresh は使い捨て", s == 400, f"{s} {b}")
s, h, b, _ = req("POST", "/oauth/token", {"grant_type": "refresh_token", "refresh_token": t2.get("refresh_token", ""), "client_id": "c_other"})
check("ほかの client の refresh は断る", s in (400, 401), f"{s} {b}")

# 固定クライアント(client_secret_post、PKCE なし)
sc = json.load(open(sys.argv[1] + "/state/oauth_client.json"))
q2 = {"response_type": "code", "client_id": sc["client_id"], "redirect_uri": "https://gemini.example/cb", "state": "s2"}
s, h, b, _ = req("POST", "/oauth/authorize", {**q2, "passphrase": "test-key"})
code2 = dict(up.parse_qsl(up.urlparse(h.get("location", "")).query)).get("code", "")
base = {"grant_type": "authorization_code", "code": code2, "redirect_uri": "https://gemini.example/cb", "client_id": sc["client_id"]}
s, h, b, _ = req("POST", "/oauth/token", {**base, "client_secret": "wrong"})
check("固定クライアントの secret ちがい", s in (400, 401), f"{s} {b}")
s, h, b, _ = req("POST", "/oauth/authorize", {**q2, "passphrase": "test-key"})
code2 = dict(up.parse_qsl(up.urlparse(h.get("location", "")).query)).get("code", "")
s, h, b, _ = req("POST", "/oauth/token", {**base, "code": code2, "client_secret": sc["client_secret"]})
check("固定クライアント(client_secret_post)", s == 200 and "access_token" in b, f"{s} {b}")
basic = base64.b64encode(f'{sc["client_id"]}:{sc["client_secret"]}'.encode()).decode()
s, h, b, _ = req("POST", "/oauth/authorize", {**q2, "passphrase": "test-key"})
code3 = dict(up.parse_qsl(up.urlparse(h.get("location", "")).query)).get("code", "")
s, h, b, _ = req("POST", "/oauth/token", {**base, "code": code3}, {"authorization": f"Basic {basic}"})
check("固定クライアント(client_secret_basic)", s == 200 and "access_token" in b, f"{s} {b}")

# Node が前に配ったトークン(auth.json にあったもの)
s, h, b, _ = mcp("a_from_node_before")
check("前からある token もそのまま通る", s == 200 and "loka_tools" in b, f"{s} {b[:200]}")
s, h, b, _ = mcp("a_expired")
check("期限切れは 401", s == 401, s)

# 窓口の出入り(cookie は Node の窓口がそのまま読む)
s, h, b, c = req("POST", "/enter", {"passphrase": "nope"})
check("窓口: 合鍵ちがい(窓口へ戻す)", s in (302, 303) and h.get("location") == "/?m=badkey" and not c, (s, h))
s, h, b, c = req("POST", "/enter", {"passphrase": "test-key"})
check("窓口: 入る", s in (302, 303) and any(x.startswith("world_visit=") for x in c) and any(x.startswith("world_acct=") for x in c), f"{s} {c}")
cookie = "; ".join(x.split(";")[0] for x in c)
s, h, b, _ = req("GET", "/", None, {"cookie": cookie})
check("窓口の画面(Racket)が殻の cookie で開く", s == 200 and 'action="/enter"' not in b, s)
s, h, b, _ = req("GET", "/")
check("cookie なしは入口", s == 200 and 'action="/enter"' in b, s)
s, h, b, c = req("POST", "/leave", "", {"cookie": cookie})
check("窓口: 出る", s in (302, 303) and any("Max-Age=0" in x for x in c), c)

# 裏の Node に直接(殻を通らない)
c = http.client.HTTPConnection(H, 8791, timeout=10)
c.request("POST", "/mcp", json.dumps({"jsonrpc": "2.0", "id": 1, "method": "tools/list"}), {"authorization": "Bearer test-key", "content-type": "application/json", "accept": "application/json, text/event-stream"})
check("Node は殻の印なしの /mcp を断る", c.getresponse().status == 401)
c = http.client.HTTPConnection(H, 8791, timeout=10)
c.request("POST", "/oauth/token", "grant_type=x", {"content-type": "application/x-www-form-urlencoded"})
check("Node は OAuth を受けない", c.getresponse().status == 404)
print("ALL OK" if ok else "SOME NG")
sys.exit(0 if ok else 1)
