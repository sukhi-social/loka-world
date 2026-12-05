// rhombus_eval … 道具を Rhombus から呼ぶ。
//
// 本文は Landlock の箱(loka-sandbox)の中の Racket で一度だけ走る(rhombus/tool_eval.rkt)。
// 本文が道具を呼ぶと、箱から一行の頼みが来る。中身を Rhombus に移した道具なら、殻は道具の家(tool_host.rs)に頼む。
// ほかは Node の run_flow の一手として呼ぶ(段・流れから呼べない道具・L5/L7 の下書きと検査は、これまでどおり Node が決める)。
//
// 下書き(L5・L7)は、殻が id ごとに預かる。はい(yes)が通るのは:
//   - 前の rhombus_eval で作った下書き(同じ一回の中で作った下書きには通らない。返事を読んでから言うため)
//   - 同じアカウント、15 分以内、一度だけ
//   - hash が同じ、ack が dangers と一字一句同じ
// dangers は殻が道具と引数から決める(本文の申告ではない)。

use std::collections::HashMap;
use std::process::Stdio;
use std::sync::Mutex;
use std::sync::atomic::{AtomicU64, Ordering};
use std::time::{Duration, Instant};

use rmcp::model::{CallToolResult, ContentBlock};
use serde_json::{Map, Value, json};
use tokio::io::{AsyncBufReadExt, AsyncWriteExt, BufReader};
use tokio::process::Command;

use crate::backend::Backend;
use crate::tool_host::ToolHost;

const PENDING_TTL: Duration = Duration::from_secs(15 * 60);
const MAX_CALLS: usize = 50;
const MAX_LINE: usize = 1024 * 1024;

#[derive(Clone, Debug)]
struct PendingRec {
    account: String,
    run: u64,
    step: Value,
    hash: String,
    dangers: Vec<String>,
    created: Instant,
}

pub struct Evaluator {
    backend: Backend,
    host: Option<ToolHost>,
    racket: String,
    runner: String,
    sandbox: String,
    wall: Duration,
    runs: AtomicU64,
    pending: Mutex<HashMap<String, PendingRec>>,
}

fn env_or(name: &str, default: &str) -> String {
    std::env::var(name).ok().filter(|s| !s.is_empty()).unwrap_or_else(|| default.to_string())
}

fn short(s: &str, n: usize) -> String {
    let one_line = s.split_whitespace().collect::<Vec<_>>().join(" ");
    if one_line.chars().count() > n { format!("{}…", one_line.chars().take(n).collect::<String>()) } else { one_line }
}

// 下書きの「危ないこと」。殻が道具と引数から決める。
// 本文に字面のまま書き写すので、" と \\ は入れない(' と / に替える)。
fn dangers_of(op: &str, args: &Map<String, Value>) -> Vec<String> {
    let clean = |s: String| s.replace('"', "'").replace('\\', "/");
    if op == "mac_exec" {
        let cmd = args.get("cmd").and_then(Value::as_str).unwrap_or("");
        return vec![clean(format!("Mac で走らせる: {}", short(cmd, 120)))];
    }
    let text = ["text", "note", "comment", "title", "display_name", "topic"]
        .iter()
        .find_map(|k| args.get(*k).and_then(Value::as_str))
        .map(str::to_string)
        .unwrap_or_else(|| {
            let mut keys: Vec<_> = args.keys().collect();
            keys.sort();
            keys.iter()
                .map(|k| match &args[*k] {
                    Value::String(v) => format!("{k}={v}"),
                    v => format!("{k}={v}"),
                })
                .collect::<Vec<_>>()
                .join(" ")
        });
    vec![clean(format!("外に出す({op}): {}", short(&text, 80)))]
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn dangers_can_be_copied_into_a_string_literal() {
        let args = serde_json::from_value(json!({ "item_path": "desk/x.md", "n": 2 })).unwrap();
        assert_eq!(dangers_of("move_to_shared_drive", &args), vec!["外に出す(move_to_shared_drive): item_path=desk/x.md n=2"]);
        let args = serde_json::from_value(json!({ "text": "say \"hi\"\\n  twice" })).unwrap();
        assert_eq!(dangers_of("sukhi_post", &args), vec!["外に出す(sukhi_post): say 'hi'/n twice"]);
    }
}

impl Evaluator {
    pub fn new(backend: Backend) -> Self {
        let home = env_or("WORLD_RHOMBUS_HOME", "/usr/local/lib/loka-rhombus");
        Self {
            backend,
            host: ToolHost::from_env(),
            racket: env_or("WORLD_RACKET", "/usr/local/racket/bin/racket"),
            runner: format!("{home}/tool_eval.rkt"),
            sandbox: env_or("WORLD_SANDBOX", "/usr/local/bin/loka-sandbox"),
            wall: Duration::from_secs(env_or("WORLD_RHOMBUS_EVAL_SECONDS", "120").parse().unwrap_or(120)),
            runs: AtomicU64::new(0),
            pending: Mutex::new(HashMap::new()),
        }
    }

    pub fn available(&self) -> bool {
        std::path::Path::new(&self.runner).exists() && std::path::Path::new(&self.sandbox).exists()
    }

    // 道具を一手だけ、Node の run_flow で呼ぶ。返すのは、本文への返事({ok}/{error}/{pending})。
    async fn step(&self, account: &str, run: u64, step: Value, op: &str, args: &Map<String, Value>) -> Value {
        let call = json!({ "name": "run_flow", "arguments": { "steps": [step.clone()] } });
        let result = match self.backend.rpc(account, "tools/call", call).await {
            Ok(r) => r,
            Err(e) => return json!({ "error": e.message }),
        };
        let structured = result.get("structuredContent").cloned().or_else(|| {
            result.pointer("/content/0/text").and_then(Value::as_str).and_then(|t| serde_json::from_str(t).ok())
        });
        if result.get("isError").and_then(Value::as_bool) == Some(true) {
            let text = result.pointer("/content/0/text").and_then(Value::as_str).unwrap_or("断られた");
            return json!({ "error": text });
        }
        let Some(first) = structured.as_ref().and_then(|s| s.pointer("/steps/0")) else {
            return json!({ "error": "部屋(Node)の返事が読めない" });
        };
        match first.get("status").and_then(Value::as_str) {
            Some("ok") => {
                let r = first.get("result").cloned().unwrap_or(Value::Null);
                if r.get("status").and_then(Value::as_str) == Some("pending") {
                    let id = r.pointer("/pending/id").and_then(Value::as_str).unwrap_or("").to_string();
                    let hash = r.pointer("/pending/hash").and_then(Value::as_str).unwrap_or("").to_string();
                    let dangers = dangers_of(op, args);
                    let rec = PendingRec { account: account.into(), run, step, hash: hash.clone(), dangers: dangers.clone(), created: Instant::now() };
                    let mut map = self.pending.lock().unwrap_or_else(|e| e.into_inner());
                    map.retain(|_, p| p.created.elapsed() < PENDING_TTL);
                    map.insert(id.clone(), rec);
                    return json!({ "pending": { "id": id, "hash": hash, "dangers": dangers } });
                }
                json!({ "ok": r })
            }
            Some("failed") => json!({ "error": first.get("error").cloned().unwrap_or(json!("失敗した")) }),
            other => json!({ "error": format!("呼べなかった({})", other.unwrap_or("?")) }),
        }
    }

    // 返すのは(本文への返事, Rhombus の道具の家が答えたか)。
    async fn call(&self, account: &str, run: u64, c: &Value) -> (Value, bool) {
        let args = c.get("args").and_then(Value::as_object).cloned().unwrap_or_default();
        // op は本文の申告を使わず、family と verb から決める(Node へ送る呼びかたと同じものを指すように)。
        let (tool, op, mut step_args) = match (c.get("family").and_then(Value::as_str), c.get("verb").and_then(Value::as_str)) {
            (Some(f), Some(v)) => {
                let mut a = Map::new();
                a.insert("do".into(), json!(v));
                (f.to_string(), format!("{f}_{v}"), a)
            }
            _ => {
                let op = c.get("op").and_then(Value::as_str).unwrap_or("").to_string();
                (op.clone(), op, Map::new())
            }
        };
        if args.contains_key("do") {
            return (json!({ "error": "do は書かない(family.verb で選ぶ)" }), false);
        }
        if let Some(host) = &self.host {
            if let Some(reply) = host.call(account, &op, &args).await {
                return (reply, true);
            }
        }
        step_args.extend(args.clone());
        (self.step(account, run, json!({ "tool": tool, "args": step_args }), &op, &args).await, false)
    }

    async fn yes(&self, account: &str, run: u64, y: &Value) -> Value {
        let id = y.get("id").and_then(Value::as_str).unwrap_or("");
        let hash = y.get("hash").and_then(Value::as_str).unwrap_or("");
        let ack: Vec<String> = y.get("ack").and_then(Value::as_array).into_iter().flatten().filter_map(|v| v.as_str().map(str::to_string)).collect();
        let rec = {
            let mut map = self.pending.lock().unwrap_or_else(|e| e.into_inner());
            map.retain(|_, p| p.created.elapsed() < PENDING_TTL);
            match map.get(id) {
                None => return json!({ "error": "預かっている下書きがない(15 分を過ぎたか、もう使った)" }),
                Some(p) if p.account != account => return json!({ "error": "預かっている下書きがない(15 分を過ぎたか、もう使った)" }),
                Some(p) if p.run == run => {
                    return json!({ "error": "同じ一回の中で作った下書きには、はいと言えない。返事を読んでから、次の rhombus_eval で言う" });
                }
                Some(p) if p.hash != hash => return json!({ "error": "hash が下書きと合わない。表示された hash を書き写す" }),
                Some(p) if p.dangers != ack => return json!({ "error": "ack が dangers と合わない。表示された各行を、そのまま書き写す" }),
                Some(_) => map.remove(id).expect("いま見た"),
            }
        };
        let mut step = rec.step.clone();
        step["accept"] = json!({ "id": id, "hash": rec.hash });
        let op = step.pointer("/tool").and_then(Value::as_str).unwrap_or("").to_string();
        let args = step.pointer("/args").and_then(Value::as_object).cloned().unwrap_or_default();
        let reply = self.step(account, run, step, &op, &args).await;
        eprintln!("loka-shell: rhombus_eval yes: {account} {id} {:?}", rec.dangers);
        reply
    }

    pub async fn run(&self, account: &str, code: &str) -> CallToolResult {
        let run = self.runs.fetch_add(1, Ordering::SeqCst) + 1;
        match self.run_inner(account, code, run).await {
            Ok((text, ok)) => {
                if ok { CallToolResult::success(vec![ContentBlock::text(text)]) } else { CallToolResult::error(vec![ContentBlock::text(text)]) }
            }
            Err(e) => CallToolResult::error(vec![ContentBlock::text(format!("rhombus_eval を走らせられない: {e}"))]),
        }
    }

    async fn run_inner(&self, account: &str, code: &str, run: u64) -> anyhow::Result<(String, bool)> {
        let ws = std::env::temp_dir().join(format!("loka-eval-{}", crate::store::random_hex(8)));
        std::fs::create_dir_all(ws.join("tmp"))?;
        let guard = scopeguard(ws.clone());
        let code_file = ws.join("code.rhm");
        std::fs::write(&code_file, code)?;

        let mut cmd = Command::new(&self.sandbox);
        cmd.arg(&ws).arg("--").arg(&self.racket).arg(&self.runner).arg(&code_file)
            .env_clear()
            .env("PATH", "/usr/local/bin:/usr/bin:/bin")
            .env("HOME", &ws)
            .env("TMPDIR", ws.join("tmp"))
            .env("PLT_USERHOME", ws.join("tmp"))
            .env("LANG", "C.UTF-8")
            .current_dir(&ws)
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .kill_on_drop(true)
            .process_group(0);
        let cpu = self.wall.as_secs().max(2);
        // SAFETY: fork と exec のあいだで、async-signal-safe な setrlimit だけを呼ぶ。
        unsafe {
            cmd.pre_exec(move || {
                let as_bytes: libc::rlim_t = 1024 * 1024 * 1024;
                let lim = libc::rlimit { rlim_cur: as_bytes, rlim_max: as_bytes };
                libc::setrlimit(libc::RLIMIT_AS, &lim);
                let c = libc::rlimit { rlim_cur: cpu as libc::rlim_t, rlim_max: cpu as libc::rlim_t };
                libc::setrlimit(libc::RLIMIT_CPU, &c);
                Ok(())
            });
        }
        let mut child = cmd.spawn()?;
        let mut stdin = child.stdin.take().expect("stdin");
        let mut lines = BufReader::new(child.stdout.take().expect("stdout")).lines();
        let mut stderr = child.stderr.take().expect("stderr");
        let err_task = tokio::spawn(async move {
            let mut s = String::new();
            let _ = tokio::io::AsyncReadExt::read_to_string(&mut stderr, &mut s).await;
            s
        });

        let deadline = Instant::now() + self.wall;
        let mut calls = 0usize;
        let mut by_rhombus = 0usize;
        let mut end: Option<Value> = None;
        loop {
            let left = deadline.saturating_duration_since(Instant::now());
            let line = match tokio::time::timeout(left, lines.next_line()).await {
                Err(_) => break,
                Ok(Ok(Some(l))) => l,
                Ok(_) => break,
            };
            if line.len() > MAX_LINE {
                break;
            }
            let Ok(msg) = serde_json::from_str::<Value>(&line) else { break };
            let reply = if let Some(e) = msg.get("end") {
                end = Some(e.clone());
                break;
            } else if let Some(c) = msg.get("call") {
                calls += 1;
                if calls > MAX_CALLS {
                    json!({ "error": format!("一回で呼べる道具は {MAX_CALLS} までと決めている") })
                } else {
                    let (reply, here) = self.call(account, run, c).await;
                    by_rhombus += usize::from(here);
                    reply
                }
            } else if let Some(y) = msg.get("yes") {
                self.yes(account, run, y).await
            } else {
                json!({ "error": "知らない頼み" })
            };
            stdin.write_all(format!("{reply}\n").as_bytes()).await?;
            stdin.flush().await?;
        }
        let timed_out = end.is_none() && Instant::now() >= deadline;
        let _ = child.start_kill();
        let _ = child.wait().await;
        let err_text = err_task.await.unwrap_or_default();
        drop(guard);

        let Some(end) = end else {
            let why = if timed_out { format!("時間切れ({} 秒)", self.wall.as_secs()) } else { "走り手が途中で止まった".to_string() };
            return Ok((format!("phase: stopped\n{why}\n{}", short(&err_text, 2000)), false));
        };
        let phase = end.get("phase").and_then(Value::as_str).unwrap_or("?");
        let out = end.get("out").and_then(Value::as_str).unwrap_or("");
        let mut text = format!("phase: {phase}");
        if let Some(ms) = end.get("compile_ms") {
            text += &format!("  compile_ms: {ms}");
        }
        if let Some(ms) = end.get("run_ms") {
            text += &format!("  run_ms: {ms}");
        }
        text += &format!("  calls: {calls}(Rhombus {by_rhombus} / Node {})\n", calls - by_rhombus);
        if !out.is_empty() {
            text += &format!("--- out ---\n{out}");
            if !out.ends_with('\n') {
                text.push('\n');
            }
        }
        if let Some(e) = end.get("error").and_then(Value::as_str) {
            text += &format!("--- error ---\n{e}");
        }
        Ok((text, phase == "done"))
    }
}

// 一時の作業場を、終わったら片づける。
struct Cleanup(std::path::PathBuf);
impl Drop for Cleanup {
    fn drop(&mut self) {
        let _ = std::fs::remove_dir_all(&self.0);
    }
}
fn scopeguard(p: std::path::PathBuf) -> Cleanup {
    Cleanup(p)
}

pub const DESCRIPTION: &str = "(試作)loka の道具を、Rhombus の短いコードで呼ぶ。本文だけを書く(#lang は要らない)。\
道具は family.verb(~名前: 値) の形(例: task.list() / diary.write(~visibility: \"private\", ~body: \"…\") / sukhi.post(~text: \"…\"))。\
ファミリーのない道具は名前のまま(karadani_kiku(~ask: [\"…\"]))。一覧と引数の形は loka_tools。返事は Map / List / String で、失敗は例外(try で受けられる)。\
本文は箱の中で一度だけ走り、println したものが out に返る。phase: compile(書いたものに誤り。何も動いていない)/ run(走っていて失敗)/ done。\
L5(外に出す)と L7(Mac)の道具は、書いても実行せず、下書き(id・hash・dangers)を表示する。読んだうえで、次の rhombus_eval に \
yes(\"id\", ~hash: \"hash\", ~ack: [\"dangers の各行\"]) と、表示を字面のまま書き写すと、一度だけ実行される(式や変数では書けない。15 分以内)。";
