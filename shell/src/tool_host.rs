// 道具の家 … 中身を Rhombus に移した道具(rhombus/tool_host.rhm)を、箱の外で一つ走らせておく。
//
// rhombus_eval の本文が道具を呼ぶと、ここに中身のある op なら、ここに頼む(無ければ Node の run_flow の一手)。
// 頼みは一つずつ(Mutex)。止まったら、次の頼みで立てなおす。
//
// 環境:
//   WORLD_RHOMBUS_TOOLS … tool_host.rhm のありか(既定: このリポジトリの rhombus/tool_host.rhm)。off で使わない
//   WORLD_RACKET        … racket(既定 /usr/local/racket/bin/racket)

use std::collections::HashSet;
use std::process::Stdio;
use std::time::Duration;

use serde_json::{Value, json};
use tokio::io::{AsyncBufReadExt, AsyncWriteExt, BufReader, Lines};
use tokio::process::{Child, ChildStdin, ChildStdout, Command};
use tokio::sync::Mutex;

const START_WAIT: Duration = Duration::from_secs(60);
const CALL_WAIT: Duration = Duration::from_secs(60);

struct Proc {
    _child: Child,
    stdin: ChildStdin,
    lines: Lines<BufReader<ChildStdout>>,
    ops: HashSet<String>,
    next: u64,
}

pub struct ToolHost {
    racket: String,
    script: String,
    proc: Mutex<Option<Proc>>,
}

impl ToolHost {
    pub fn from_env() -> Option<Self> {
        let script = std::env::var("WORLD_RHOMBUS_TOOLS")
            .ok()
            .filter(|s| !s.is_empty())
            .unwrap_or_else(|| concat!(env!("CARGO_MANIFEST_DIR"), "/../rhombus/tool_host.rhm").to_string());
        if script == "off" || !std::path::Path::new(&script).exists() {
            return None;
        }
        let racket = std::env::var("WORLD_RACKET").ok().filter(|s| !s.is_empty()).unwrap_or_else(|| "/usr/local/racket/bin/racket".into());
        Some(Self { racket, script, proc: Mutex::new(None) })
    }

    async fn start(&self) -> anyhow::Result<Proc> {
        let mut child = Command::new(&self.racket)
            .arg(&self.script)
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .stderr(Stdio::inherit())
            .kill_on_drop(true)
            .spawn()?;
        let stdin = child.stdin.take().expect("stdin");
        let mut lines = BufReader::new(child.stdout.take().expect("stdout")).lines();
        let first = tokio::time::timeout(START_WAIT, lines.next_line()).await??.ok_or_else(|| anyhow::anyhow!("道具の家が名乗らずに止まった"))?;
        let hello: Value = serde_json::from_str(&first)?;
        let ops = hello.get("ops").and_then(Value::as_array).ok_or_else(|| anyhow::anyhow!("道具の家の名乗りが読めない"))?;
        let ops = ops.iter().filter_map(|v| v.as_str().map(str::to_string)).collect();
        Ok(Proc { _child: child, stdin, lines, ops, next: 0 })
    }

    // 中身があれば Some(本文への返事 {ok}/{error})。中身が無ければ None(Node へ)。
    pub async fn call(&self, account: &str, op: &str, args: &serde_json::Map<String, Value>) -> Option<Value> {
        let mut guard = self.proc.lock().await;
        if guard.is_none() {
            match self.start().await {
                Ok(p) => *guard = Some(p),
                Err(e) => {
                    eprintln!("loka-shell: 道具の家を立てられない: {e}");
                    return None;
                }
            }
        }
        let p = guard.as_mut().expect("いま立てた");
        if !p.ops.contains(op) {
            return None;
        }
        p.next += 1;
        let id = p.next;
        let line = json!({ "id": id, "account": account, "op": op, "args": args }).to_string();
        let reply = async {
            p.stdin.write_all(format!("{line}\n").as_bytes()).await?;
            p.stdin.flush().await?;
            let l = p.lines.next_line().await?.ok_or_else(|| anyhow::anyhow!("道具の家が止まった"))?;
            let v: Value = serde_json::from_str(&l)?;
            anyhow::ensure!(v.get("id") == Some(&json!(id)), "道具の家の返事が、頼みと合わない");
            Ok::<_, anyhow::Error>(v)
        };
        match tokio::time::timeout(CALL_WAIT, reply).await {
            Ok(Ok(v)) => Some(match (v.get("ok"), v.get("error")) {
                (Some(ok), _) => json!({ "ok": ok }),
                (None, Some(e)) => json!({ "error": e }),
                _ => json!({ "error": "道具の家の返事が読めない" }),
            }),
            Ok(Err(e)) => {
                *guard = None;
                Some(json!({ "error": format!("道具の家で失敗した: {e}") }))
            }
            Err(_) => {
                *guard = None;
                Some(json!({ "error": format!("道具の家が {} 秒、返事をしない", CALL_WAIT.as_secs()) }))
            }
        }
    }
}
