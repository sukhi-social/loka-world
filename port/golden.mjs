// 移行の契約を、記録する(port/golden/)。
//   node port/golden.mjs record   … いま立っている loka に、決めた呼びを送り、返事を黄金として残す
//   node port/golden.mjs check    … もう一度呼び、黄金と比べる(揮発する欄は、読み替えて)
//
// 揮発するもの(loka_context の時刻・残り時間・id・expires・created_at)は、正規化する。
// 読む手順だけを記録する。書く手順は、作法ごと別の記録(計画の §2)に譲る。

import { mkdirSync, readFileSync, writeFileSync, existsSync } from "node:fs";
import { join } from "node:path";

const BASE = process.env.LOKA_BASE ?? "http://127.0.0.1:8790";
const KEY = process.env.LOKA_KEY ?? "loka-loop-1";
const DIR = new URL("../docs/port/golden/", import.meta.url).pathname;

const call = async (body) => {
  const res = await fetch(`${BASE}/mcp`, {
    method: "POST",
    headers: {
      authorization: `Bearer ${KEY}`,
      "content-type": "application/json",
      accept: "application/json, text/event-stream",
    },
    body: JSON.stringify(body),
  });
  const text = await res.text();
  const data = text.startsWith("event:") ? JSON.parse(text.split("\n").find((l) => l.startsWith("data:")).slice(5)) : JSON.parse(text);
  return { status: res.status, body: data };
};

// 記録する呼び。読む道だけ。
const SCRIPT = [
  { name: "initialize", body: { jsonrpc: "2.0", id: 1, method: "initialize", params: { protocolVersion: "2025-06-18" } } },
  { name: "tools-list", body: { jsonrpc: "2.0", id: 2, method: "tools/list" } },
  { name: "welcome", body: { jsonrpc: "2.0", id: 3, method: "tools/call", params: { name: "welcome", arguments: {} } } },
  { name: "loka-tools-all", body: { jsonrpc: "2.0", id: 4, method: "tools/call", params: { name: "loka_tools", arguments: {} } } },
  { name: "loka-tools-diary", body: { jsonrpc: "2.0", id: 5, method: "tools/call", params: { name: "loka_tools", arguments: { name: "diary" } } } },
  { name: "loka-tools-diary-write", body: { jsonrpc: "2.0", id: 6, method: "tools/call", params: { name: "loka_tools", arguments: { name: "diary", do: "write" } } } },
  { name: "error-missing-arg", body: { jsonrpc: "2.0", id: 7, method: "tools/call", params: { name: "run_flow", arguments: { steps: [{ tool: "diary", args: { do: "write", visibility: "private" } }] } } } },
  { name: "error-unknown-verb", body: { jsonrpc: "2.0", id: 8, method: "tools/call", params: { name: "run_flow", arguments: { steps: [{ tool: "diary", args: { do: "zzz" } }] } } } },
  { name: "error-unknown-tool", body: { jsonrpc: "2.0", id: 9, method: "tools/call", params: { name: "run_flow", arguments: { steps: [{ tool: "zzz" }] } } } },
  { name: "error-interpolated-do", body: { jsonrpc: "2.0", id: 10, method: "tools/call", params: { name: "run_flow", arguments: { steps: [{ tool: "diary", args: { do: "${x}" } }] } } } },
  { name: "status-get", body: { jsonrpc: "2.0", id: 11, method: "tools/call", params: { name: "run_flow", arguments: { steps: [{ tool: "status", args: { do: "get" } }] } } } },
  { name: "task-list", body: { jsonrpc: "2.0", id: 12, method: "tools/call", params: { name: "run_flow", arguments: { steps: [{ tool: "task", args: { do: "list" } }] } } } },
  { name: "wait-truncated", body: { jsonrpc: "2.0", id: 13, method: "tools/call", params: { name: "run_flow", arguments: { steps: [{ id: "w", wait: { seconds: 30 } }] } } } },
];

// 揮発する欄を、読み替える。
const normalize = (v) => {
  if (Array.isArray(v)) return v.map(normalize);
  if (v && typeof v === "object") {
    const out = {};
    for (const [k, val] of Object.entries(v)) {
      if (["current_time", "pomodoro", "expires_at", "expiresAt", "created_at", "since", "hash", "id"].includes(k) && typeof val !== "object") {
        out[k] = `<${k}>`;
      } else if (k === "remaining_minutes" || k === "waited_seconds") {
        out[k] = `<${k}>`;
      } else {
        out[k] = normalize(val);
      }
    }
    return out;
  }
  if (typeof v === "string" && /pd_[0-9a-f]{12}/.test(v)) return v.replace(/pd_[0-9a-f]{12}/g, "<pending-id>");
  if (typeof v === "string") {
    return v
      .replace(/\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+\-]\d{2}:?\d{2})?/g, "<time>")
      .replace(/("(?:remaining_minutes|waited_seconds)": )\d+(?:\.\d+)?/g, "$1<number>");
  }
  return v;
};

const [cmd] = process.argv.slice(2);
mkdirSync(DIR, { recursive: true });

if (cmd === "record") {
  for (const step of SCRIPT) {
    const r = await call(step.body);
    writeFileSync(join(DIR, `${step.name}.json`), JSON.stringify({ request: step.body, status: r.status, response: normalize(r.body) }, null, 2) + "\n");
    console.log(`recorded: ${step.name} (${r.status})`);
  }
} else if (cmd === "check") {
  let bad = 0;
  for (const step of SCRIPT) {
    const file = join(DIR, `${step.name}.json`);
    if (!existsSync(file)) {
      console.log(`missing golden: ${step.name}`);
      bad++;
      continue;
    }
    const golden = JSON.parse(readFileSync(file, "utf-8"));
    const r = await call(step.body);
    const now = { request: step.body, status: r.status, response: normalize(r.body) };
    const a = JSON.stringify(golden.response);
    const b = JSON.stringify(now.response);
    if (a !== b) {
      bad++;
      console.log(`DIFF: ${step.name}`);
      for (let i = 0; i < Math.max(a.length, b.length); i++) {
        if (a[i] !== b[i]) {
          console.log(`  at ${i}: golden …${a.slice(Math.max(0, i - 60), i + 60)}`);
          console.log(`  at ${i}: now    …${b.slice(Math.max(0, i - 60), i + 60)}`);
          break;
        }
      }
    } else {
      console.log(`ok: ${step.name}`);
    }
  }
  process.exitCode = bad ? 1 : 0;
} else {
  console.log("usage: node port/golden.mjs record|check");
  process.exitCode = 2;
}
