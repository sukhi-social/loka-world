// (試作)loka の薄い殻。Rust(rmcp + axum + oxide-auth)。
//
//   /mcp                 … MCP(Streamable HTTP)。トークンを確かめ、道具は Node へ(アカウントを添えて)
//   /oauth/* /.well-known/* … 認可サーバー(oxide-auth)と、sukhi でのログイン(oauth2)
//   /enter /enter/google /leave … 窓口の出入り(合鍵・Google は openidconnect)。cookie は Node と同じ形
//   /healthz             … 殻が生きているか
//   窓口の画面(/ /publish /settings /peek /team/* /open/* …) … Racket(screens/)へ。cookie は殻が確かめる
//   ほか                 … アン・声・Mac の道は Node へ
//
// 殻が立っているあいだ、認可の記録(state/auth.json)を書くのは殻ひとり。Node は WORLD_BEHIND_SHELL=1 で立てる。
//
// 環境:
//   WORLD_PORT(8790) / WORLD_HOST(127.0.0.1)  … 殻が待つところ
//   WORLD_NODE_URL(http://127.0.0.1:8791)       … 裏の Node(WORLD_TRANSPORT=http WORLD_PORT=8791 WORLD_BEHIND_SHELL=1)
//   WORLD_SCREENS_URL(http://127.0.0.1:8792)    … 裏の画面(racket screens/main.rkt)
//   WORLD_PUBLIC_HOST / WORLD_PUBLIC_ORIGIN     … 外から来る名前(server.mjs と同じ)
//   WORLD_DATA / WORLD_STATE                    … 認可の記録のありか(paths.mjs と同じ)
//   WORLD_MCP_KEEPALIVE_SECONDS(15)            … 待つあいだの progress の間隔
//   WORLD_RHOMBUS=1                             … rhombus_eval を置く(道具を Rhombus から呼ぶ。rhombus/install.sh が要る)
//   WORLD_RHOMBUS_TOOLS(rhombus/tool_host.rhm) … 中身を Rhombus に移した道具の家。off で、すべて Node へ
//   SUKHI_* / WORLD_ALLOWED_ACCOUNTS / WORLD_GOOGLE_* / WORLD_OAUTH_* … Node と同じ

mod backend;
mod eval;
mod login;
mod mcp;
mod oauth;
mod session;
mod store;
mod tool_host;
mod web;

use std::path::PathBuf;
use std::sync::Arc;
use std::time::Duration;

use axum::Router;
use axum::extract::{Request, State};
use axum::middleware::{self, Next};
use axum::response::{IntoResponse, Response};
use axum::routing::{get, post};
use http::StatusCode;
use rmcp::transport::streamable_http_server::session::local::LocalSessionManager;
use rmcp::transport::streamable_http_server::{StreamableHttpServerConfig, StreamableHttpService};
use serde_json::json;

use crate::backend::Backend;
use crate::mcp::{Caller, Shell};
use crate::store::Paths;

#[derive(Clone)]
pub struct AppState {
    pub backend: Backend,
    pub screens: Backend,
    pub oauth: oauth::Shared,
    pub paths: Paths,
}

fn env_or(name: &str, default: &str) -> String {
    std::env::var(name).ok().filter(|s| !s.is_empty()).unwrap_or_else(|| default.to_string())
}

fn state_dir() -> PathBuf {
    if let Ok(dir) = std::env::var("WORLD_STATE") {
        return PathBuf::from(dir);
    }
    let data = std::env::var("WORLD_DATA")
        .map(PathBuf::from)
        .unwrap_or_else(|_| PathBuf::from(env_or("HOME", "/")).join(".shiro").join("world"));
    data.join("state")
}

// /mcp の門。通れば、持ち主のアカウントを extensions に入れて先へ。
async fn gate(State(paths): State<Paths>, mut req: Request, next: Next) -> Response {
    let given = req
        .headers()
        .get("authorization")
        .and_then(|v| v.to_str().ok())
        .map(|v| if v.to_ascii_lowercase().starts_with("bearer ") { v[7..].trim() } else { v.trim() }.to_string())
        .unwrap_or_default();
    let found = tokio::task::spawn_blocking(move || store::token_account(&paths, &given)).await.ok().flatten();
    match found {
        Some(account) => {
            req.extensions_mut().insert(Caller { account });
            next.run(req).await
        }
        None => {
            let origin = web::origin_of(req.headers());
            (
                StatusCode::UNAUTHORIZED,
                [("www-authenticate", format!("Bearer resource_metadata=\"{origin}/.well-known/oauth-protected-resource\""))],
                axum::Json(json!({ "error": "token が要ります" })),
            )
                .into_response()
        }
    }
}

// Node の挨拶(instructions)を、一度だけもらう。Node が起きるまで少し待つ。
async fn fetch_instructions(backend: &Backend) -> Option<String> {
    let params = json!({ "protocolVersion": "2025-06-18", "capabilities": {}, "clientInfo": { "name": "loka-shell", "version": "0.1.0" } });
    for _ in 0..30 {
        if let Ok(result) = backend.rpc(store::OWNER_ACCOUNT, "initialize", params.clone()).await {
            return result.get("instructions").and_then(|v| v.as_str()).map(str::to_string);
        }
        tokio::time::sleep(Duration::from_secs(1)).await;
    }
    eprintln!("loka-shell: Node から挨拶をもらえなかった。instructions なしで始める");
    None
}

async fn mac_or_node(State(app): State<AppState>, req: Request) -> Response {
    backend::proxy(State(app.backend), req).await
}

#[tokio::main]
async fn main() -> anyhow::Result<()> {
    let port: u16 = env_or("WORLD_PORT", "8790").parse()?;
    let host = env_or("WORLD_HOST", "127.0.0.1");
    let paths = Paths { state_dir: state_dir() };
    // 合鍵と固定クライアントは、殻がここで決める(無ければ作る)。Node はそれを読む。
    let key = paths.passphrase();
    let oauth = oauth::OAuth::new(paths.clone());
    let backend = Backend::new(&env_or("WORLD_NODE_URL", "http://127.0.0.1:8791"), key.clone())?;
    let screens = Backend::new(&env_or("WORLD_SCREENS_URL", "http://127.0.0.1:8792"), key)?;
    let keepalive = Duration::from_secs(env_or("WORLD_MCP_KEEPALIVE_SECONDS", "15").parse::<u64>().unwrap_or(15).max(1));

    let instructions = Arc::new(fetch_instructions(&backend).await);
    // rhombus_eval は、WORLD_RHOMBUS=1 で、走り手(rhombus/install.sh)と箱があるときだけ置く。
    let eval = (std::env::var("WORLD_RHOMBUS").as_deref() == Ok("1"))
        .then(|| Arc::new(eval::Evaluator::new(backend.clone())))
        .filter(|e| {
            let ok = e.available();
            if !ok {
                eprintln!("loka-shell: rhombus_eval を置かない(走り手か箱が無い)");
            }
            ok
        });
    let shell = Shell { backend: backend.clone(), eval, instructions, keepalive };

    let mut hosts = vec!["127.0.0.1".to_string(), "localhost".to_string(), "::1".to_string()];
    if let Ok(public) = std::env::var("WORLD_PUBLIC_HOST") {
        hosts.push(public);
    }
    let mut config = StreamableHttpServerConfig::default();
    config.allowed_hosts = hosts;
    config.legacy_session_mode = false; // 状態は部屋にある。毎回あたらしくてよい
    config.json_response = true; // progress を送ったときだけ、流れる形になる
    config.sse_keep_alive = Some(keepalive);
    let service = StreamableHttpService::new(move || Ok(shell.clone()), Arc::new(LocalSessionManager::default()), config);

    let mcp = Router::new()
        .route_service("/mcp", service)
        .layer(middleware::from_fn_with_state(paths.clone(), gate));

    let app_state = AppState { backend, screens, oauth, paths };
    let auth_routes = Router::new()
        .route("/.well-known/oauth-protected-resource", get(web::protected_resource).options(web::preflight))
        .route("/.well-known/oauth-protected-resource/mcp", get(web::protected_resource).options(web::preflight))
        .route("/.well-known/oauth-authorization-server", get(web::auth_server).options(web::preflight))
        .route("/oauth/register", post(web::register).options(web::preflight).fallback(web::method_not_allowed))
        .route("/oauth/authorize", get(web::authorize_get).post(web::authorize_post).options(web::preflight))
        .route("/oauth/token", post(web::token).options(web::preflight).fallback(web::method_not_allowed))
        .route("/oauth/sukhi/login", get(web::sukhi_login))
        .route("/oauth/sukhi/start", get(web::sukhi_start))
        .route("/oauth/sukhi/callback", get(web::sukhi_callback))
        // Mac の道と声の戻りは Node が持つ
        .route("/oauth/sukhi/mac", get(mac_or_node))
        .route("/oauth/sukhi/voice-callback", get(mac_or_node))
        .route("/enter", post(web::enter))
        .route("/enter/google", post(web::enter_google))
        .route("/leave", post(web::leave))
        // 窓口の画面は Racket(screens/)。cookie を確かめて、アカウントを添えて渡す
        .route("/", get(web::screen))
        .route("/publish", get(web::screen).post(web::screen))
        .route("/settings", get(web::screen).post(web::screen))
        .route("/peek", get(web::screen).post(web::screen))
        .route("/teams", post(web::screen))
        .route("/loka.js", get(web::screen))
        .route("/favicon.ico", get(web::screen))
        .route("/open", get(web::screen))
        .route("/open/", get(web::screen))
        .route("/open/{*rest}", get(web::screen))
        .route("/shared/{*rest}", get(web::screen))
        .route("/raw/{*rest}", get(web::screen))
        .route("/diary/public/{*rest}", get(web::screen))
        .route("/team/{*rest}", get(web::screen).post(web::screen))
        .with_state(app_state.clone());

    let app = Router::new()
        .route("/healthz", get(|| async { axum::Json(json!({ "ok": true, "name": "loka-shell", "transport": "http" })) }))
        .merge(mcp)
        .merge(auth_routes)
        .fallback(backend::proxy)
        .with_state(app_state.backend.clone());

    let listener = tokio::net::TcpListener::bind((host.as_str(), port)).await?;
    eprintln!("loka-shell: http://{host}:{port}/  (mcp: /mcp、認証は殻、ほかは Node へ)");
    axum::serve(listener, app).await?;
    Ok(())
}
