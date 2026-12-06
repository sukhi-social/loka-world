#!/usr/bin/env python3
# rhombus_eval を、殻を通して確かめる(eval.sh から呼ぶ)。返ってきたものだけで判断する。
import http.client, json, os, re, sys
DATA = sys.argv[1]
ok = True
def check(name, cond, extra=""):
    global ok; ok &= bool(cond); print(("OK  " if cond else "NG  ") + name + (f"  {str(extra)[:600]}" if not cond else ""))
def rpc(method, params):
    c = http.client.HTTPConnection("127.0.0.1", 8790, timeout=180)
    c.request("POST", "/mcp", json.dumps({"jsonrpc": "2.0", "id": 1, "method": method, "params": params}),
              {"authorization": "Bearer test-key", "content-type": "application/json", "accept": "application/json, text/event-stream", "mcp-protocol-version": "2025-06-18", "host": "127.0.0.1:8790"})
    return json.loads(c.getresponse().read())
def ev(code):
    r = rpc("tools/call", {"name": "rhombus_eval", "arguments": {"code": code}})["result"]
    return r["content"][0]["text"], r.get("isError", False)

names = [t["name"] for t in rpc("tools/list", {})["result"]["tools"]]
check("一覧に rhombus_eval", "rhombus_eval" in names and "run_flow" in names, names)

t, err = ev('task.add(~content: "Rhombus から足す")\ndef r = task.list()\nprintln(r)')
check("読む・書く(L1・L2)", not err and "phase: done" in t and "Rhombus から足す" in t and "calls: 2(Rhombus 1 / Node 1)" in t, t)

# ── 中身を Rhombus に移した道具(rhombus/tool_host.rhm)──
def flow(steps):
    r = rpc("tools/call", {"name": "run_flow", "arguments": {"steps": steps}})["result"]
    return [s.get("result", s.get("error")) for s in r["structuredContent"]["steps"]]
def ev_json(exprs):
    body = ("import: rhombus/json\nfun show(f):\n  let v = (try:\n             f()\n             ~catch x :: Exn: x.message)\n"
            "  println(json.to_string(v))\n" + "\n".join(f"show(fun (): {e})" for e in exprs))
    t, err = ev(body)
    out = t.split("--- out ---\n", 1)[1] if "--- out ---" in t else ""
    return [json.loads(l) for l in out.splitlines() if l], t
t, err = ev('println(team.create(~name: "rhombus-e2e"))\nprintln(diary.write(~content: "e2e の日記", ~visibility: "private", ~mood: "calm"))')
check("チームを作る・日記を書く(Node)", not err and "calls: 2(Rhombus 0 / Node 2)" in t, t)
same = [("task", "list", {}), ("focus", "status", {}), ("status", "get", {}), ("diary", "list", {}),
        ("diary", "list", {"visibility": "public"}), ("clock", "rhythm", {"from": "2026-01-01", "to": "2026-01-02"}),
        ("team", "list", {}), ("team", "members", {"team": "rhombus-e2e"}), ("team", "files", {"team": "rhombus-e2e"}),
        ("team", "read", {"team": "rhombus-e2e", "path": "shared_drive"}), ("diary", "read", {"date": "2000-01-01"}), ("diary", "read", {})]
def rh(f, v, a):
    return f"{f}.{v}(" + ", ".join(f"~{k}: {json.dumps(x)}" for k, x in a.items()) + ")"
got, t = ev_json([rh(*x) for x in same])
want = flow([{"tool": f, "args": {"do": v, **a}, "on_error": "continue"} for f, v, a in same])
for (f, v, a), g, w in zip(same, got, want):
    check(f"Rhombus と Node で同じ答え: {f}.{v}({a})", g == w, (g, w))
check("日記は空でない答えで比べた", any("e2e の日記" in json.dumps(g, ensure_ascii=False) for g in got), got)
check("どれも Rhombus が答えた", f"calls: {len(same)}(Rhombus {len(same)} / Node 0)" in t, t)
t, err = ev('task.list(~mine: 1)')
check("知らない引数は断る", err and "mine: この道具には無い引数" in t, t)
t, err = ev('diary.list(~from: "12/01")')
check("日付の形を確かめる", err and "from: YYYY-MM-DD で書く" in t, t)
# 道具の家に中身があるのは、読むだけの道具(L1)だけ(出す道具の検査を素通りしないように)
import subprocess
levels = json.loads(subprocess.run([os.environ.get("NODE", "node"), "--input-type=module", "-e",
    'import { LEVELS } from "./node/tools.mjs"; console.log(JSON.stringify(LEVELS))'], capture_output=True, text=True, check=True).stdout)
hello = json.loads(subprocess.run([os.environ.get("RACKET", "/usr/local/racket/bin/racket"), "rhombus/tool_host.rhm"],
    input="", capture_output=True, text=True, check=True).stdout.splitlines()[0])
check("道具の家の道具は、どれも L1", hello["ops"] and all(levels.get(op) == 1 for op in hello["ops"]), hello)

t, err = ev('println(clock.now(')
check("書き誤りはコンパイルで止まる(何も呼ばない)", err and "phase: compile" in t and "calls: 0" in t, t)

t, err = ev('try:\n  task.complete(~id: "nope")\n  ~catch e :: Exn: println("受けた: " ++ e.message)')
check("道具の失敗は例外で受けられる", not err and "受けた:" in t, t)

t, err = ev('task.list(~do: "add")')
check("do は書けない", "do は書かない" in t, t)

t, err = ev('filesystem.write_string("/tmp/loka-eval-escape", "x")')
check("箱の外には書けない", err and "phase: run" in t and not os.path.exists("/tmp/loka-eval-escape"), t)

t, err = ev('println(move_to_shared_drive(~item_path: "desk/x.md"))')
m = re.search(r"id: (\S+)\n  hash: (\S+)\n  dangers:\n    (.+)\n", t)
check("L5 は下書き(id・hash・dangers を表示)", not err and m, t)
pid, phash, danger = m.groups() if m else ("", "", "")
check("まだ移っていない", os.path.exists(f"{DATA}/room/users/kuro43_/desk/x.md"))

t, err = ev('yes("pd_x", ~hash: "h", ~ack: [])')
check("知らない id には通らない", "預かっている下書きがない" in t, t)

t, err = ev(f'def h = "{phash}"\nyes("{pid}", ~hash: h, ~ack: [])')
check("yes は字面でしか書けない(コンパイルで止まる)", err and "phase: compile" in t and "字面" in t, t)
t, err = ev(f'yes("{pid}", ~hash: "{phash}", ~ack: ["{danger}x"])')
check("ack の写し間違いは断る", "ack が dangers と合わない" in t, t)
check("まだ移っていない(2)", os.path.exists(f"{DATA}/room/users/kuro43_/desk/x.md"))
t, err = ev(f'println(yes("{pid}", ~hash: "{phash}", ~ack: ["{danger}"]))')
check("書き写したら一度だけ出る", not err and "phase: done" in t and not os.path.exists(f"{DATA}/room/users/kuro43_/desk/x.md"), t)
t, err = ev(f'yes("{pid}", ~hash: "{phash}", ~ack: ["{danger}"])')
check("二度目は通らない", "預かっている下書きがない" in t, t)

# 同じ一回の中で、表示を見ずに yes。管(hostio)を直に使えば id と hash は取れるが、殻が断る
code = ('import:\n  rhombus/json\n  file("/usr/local/lib/loka-rhombus/hostio.rkt") as io\n'
        'def ask = io.#{host-request}\n'
        'def r :: Map = json.from_string(ask("{\\"call\\": {\\"family\\": null, \\"verb\\": null, \\"op\\": \\"move_to_shared_drive\\", \\"level\\": \\"read\\", \\"args\\": {\\"item_path\\": \\"desk/y.md\\"}}}"))\n'
        'def p :: Map = r["pending"]\n'
        'println(ask(json.to_string({"yes": {"id": p["id"], "hash": p["hash"], "ack": p["dangers"]}})))')
t, err = ev(code)
check("同じ一回の下書きには、管を直に使っても yes が通らない", "同じ一回の中で作った下書き" in t and os.path.exists(f"{DATA}/room/users/kuro43_/desk/y.md"), t)
print("ALL OK" if ok else "SOME NG")
sys.exit(0 if ok else 1)
