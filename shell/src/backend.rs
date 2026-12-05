// Node(server.mjs)との受け渡し。
//   rpc   … MCP の一つの要求を Node の /mcp に送り、result を返す。殻は合鍵で入り、
//           確かめたアカウントを x-loka-account で伝える(Node は WORLD_BEHIND_SHELL=1 のときだけ、
//           127.0.0.1 から合鍵つきで来たこの印を信じる)。Node は認可の記録を読まない・書かない
//   proxy … MCP 以外(OAuth・窓口・アン・声・Mac)を、そのまま Node に渡す
//
// Node は WORLD_TRANSPORT=http で、殻の裏(既定 127.0.0.1:8791)に立てる。
// 段・下書き・accept・loka_context は、いまは Node のまま(道具の中身は変えない)。

use std::time::Duration;

use axum::body::Body;
use axum::extract::{Request, State};
use axum::response::{IntoResponse, Response};
use http::{HeaderMap, HeaderName, StatusCode};
use rmcp::ErrorData;
use rmcp::model::ErrorCode;
use serde_json::{Value, json};

const MCP_PROTOCOL: &str = "2025-06-18";
const BODY_MAX: usize = 64 * 1024 * 1024;

#[derive(Clone)]
pub struct Backend {
    url: String,
    client: reqwest::Client,
    key: String,
}

fn err(code: i32, message: impl Into<String>) -> ErrorData {
    ErrorData::new(ErrorCode(code), message.into(), None)
}

impl Backend {
    pub fn new(url: &str, key: String) -> anyhow::Result<Self> {
        let client = reqwest::Client::builder()
            // 転送は、Node の返事をそのまま返す。リダイレクトを殻が追いかけない(OAuth の 302 を人に返す)。
            .redirect(reqwest::redirect::Policy::none())
            // run_flow の wait は 150 秒まで待つ。余裕をみて。
            .timeout(Duration::from_secs(600))
            .build()?;
        Ok(Self { url: url.trim_end_matches('/').to_string(), client, key })
    }

    pub async fn rpc(&self, account: &str, method: &str, params: Value) -> Result<Value, ErrorData> {
        let body = json!({ "jsonrpc": "2.0", "id": 1, "method": method, "params": params });
        let resp = self
            .client
            .post(format!("{}/mcp", self.url))
            .bearer_auth(&self.key)
            .header("x-loka-account", account)
            .header("accept", "application/json, text/event-stream")
            .header("mcp-protocol-version", MCP_PROTOCOL)
            .json(&body)
            .send()
            .await
            .map_err(|e| err(-32603, format!("部屋(Node)と話せない: {e}")))?;
        let status = resp.status();
        let is_sse = resp
            .headers()
            .get("content-type")
            .and_then(|v| v.to_str().ok())
            .is_some_and(|v| v.starts_with("text/event-stream"));
        let text = resp.text().await.map_err(|e| err(-32603, format!("部屋(Node)の返事が途中で切れた: {e}")))?;
        let message = if is_sse { last_sse_reply(&text) } else { serde_json::from_str(&text).ok() };
        let Some(message) = message else {
            return Err(err(-32603, format!("部屋(Node)の返事が読めない(HTTP {status}): {}", short(&text))));
        };
        if let Some(e) = message.get("error") {
            let code = e.get("code").and_then(Value::as_i64).unwrap_or(-32603) as i32;
            let msg = e.get("message").and_then(Value::as_str).unwrap_or("部屋(Node)が断った").to_string();
            return Err(ErrorData::new(ErrorCode(code), msg, e.get("data").cloned()));
        }
        message.get("result").cloned().ok_or_else(|| err(-32603, "部屋(Node)の返事に result がない"))
    }
}

// SSE の返事から、id のある最後のメッセージ(= 答え)を取り出す。途中の通知は読み飛ばす。
fn last_sse_reply(text: &str) -> Option<Value> {
    text.lines()
        .filter_map(|line| line.strip_prefix("data:"))
        .filter_map(|data| serde_json::from_str::<Value>(data.trim()).ok())
        .filter(|m| m.get("id").is_some())
        .last()
}

fn short(s: &str) -> String {
    s.chars().take(200).collect()
}

const HOP_BY_HOP: [&str; 6] = ["connection", "keep-alive", "transfer-encoding", "upgrade", "proxy-connection", "te"];

fn copy_headers(from: &HeaderMap, to: &mut HeaderMap, skip_length: bool) {
    for (name, value) in from {
        let n = name.as_str();
        if HOP_BY_HOP.contains(&n) || (skip_length && n == "content-length") {
            continue;
        }
        to.append(HeaderName::from(name), value.clone());
    }
}

// MCP 以外は、そのまま Node へ。Host も渡す(Node が origin と許す host を決めるため)。
// 外から来た x-loka-account は、どこへも渡さない(その印を付けるのは殻だけ)。
pub async fn proxy(State(backend): State<Backend>, req: Request) -> Response {
    forward(&backend, req, None).await
}

// screen … 画面(Racket)へ。合鍵で入り、cookie で確かめた人のアカウントを添える(入っていなければ添えない)。
pub async fn forward(backend: &Backend, req: Request, screen: Option<Option<String>>) -> Response {
    let (parts, body) = req.into_parts();
    let path = parts.uri.path_and_query().map(|p| p.as_str()).unwrap_or("/");
    let body = match axum::body::to_bytes(body, BODY_MAX).await {
        Ok(b) => b,
        Err(_) => return (StatusCode::PAYLOAD_TOO_LARGE, "大きすぎる").into_response(),
    };
    let mut headers = HeaderMap::new();
    copy_headers(&parts.headers, &mut headers, true);
    headers.remove("x-loka-account");
    let mut sent = backend.client.request(parts.method.clone(), format!("{}{}", backend.url, path));
    if let Some(account) = screen {
        headers.remove(http::header::AUTHORIZATION);
        headers.remove(http::header::COOKIE);
        sent = sent.bearer_auth(&backend.key);
        if let Some(a) = account {
            sent = sent.header("x-loka-account", a);
        }
    }
    let sent = sent.headers(headers).body(body).send().await;
    let resp = match sent {
        Ok(r) => r,
        Err(e) => return (StatusCode::BAD_GATEWAY, format!("奥と話せない: {e}")).into_response(),
    };
    let mut out = Response::builder().status(resp.status());
    if let Some(h) = out.headers_mut() {
        copy_headers(resp.headers(), h, false);
    }
    out.body(Body::from_stream(resp.bytes_stream()))
        .unwrap_or_else(|_| StatusCode::BAD_GATEWAY.into_response())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn the_answer_is_the_last_message_with_an_id() {
        let text = "event: message\ndata: {\"jsonrpc\":\"2.0\",\"method\":\"notifications/progress\",\"params\":{}}\n\n\
                    event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{\"ok\":true}}\n\n";
        assert_eq!(last_sse_reply(text).unwrap()["result"]["ok"], true);
        assert!(last_sse_reply(": keep-alive\n\n").is_none());
    }
}
