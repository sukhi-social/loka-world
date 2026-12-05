// 認証の道(殻が持つ)。画面のうち、認証に要るもの(合鍵を尋ねる・鍵を見せる)だけをここで出す。
// 窓口の画面そのもの(/ や /peek など)は、まだ Node(のちに Racket)。

use std::collections::HashMap;

use axum::body::Bytes;
use axum::extract::{Query, Request, State};
use axum::response::{Html, IntoResponse, Redirect, Response};
use http::{HeaderMap, HeaderValue, Method, StatusCode, header};
use serde_json::{Value, json};

use crate::AppState;
use crate::login;
use crate::oauth::{self, OWNER};
use crate::session;
use crate::store::OWNER_ACCOUNT;

const STYLE: &str = r#"
  :root { color-scheme: light; }
  body { font: 16px/1.7 system-ui, sans-serif; max-width: 40rem; margin: 3rem auto;
         padding: 0 1rem 4rem; color: #4a3f37; background: #fbf6ee; }
  h1 { font-weight: normal; font-size: 1.2rem; letter-spacing: .02em; }
  h2 { font-weight: normal; font-size: 1rem; color: #8a7c6d; margin-top: 2rem; }
  a { color: #9a5b3f; }
  ul { padding-left: 1.2rem; }
  li { margin: .2rem 0; }
  code { background: #fff; border: 1px solid #eee3d5; border-radius: 4px; padding: .1rem .3rem; }
  form { margin: .6rem 0; }
  input[type=password], input[type=text] { font: inherit; padding: .4rem .5rem;
        border: 1px solid #e0d4c4; border-radius: 6px; background: #fff; width: 100%; box-sizing: border-box; }
  button { font: inherit; padding: .4rem .9rem; border: 1px solid #e0d4c4; border-radius: 6px;
        background: #fff; color: #4a3f37; cursor: pointer; }
  .muted { color: #a99a89; font-size: .88rem; }
  .card { background: #fff; border: 1px solid #eee3d5; border-radius: 10px; padding: 1rem 1.2rem; margin: 1rem 0; }
"#;

pub fn esc(s: &str) -> String {
    s.replace('&', "&amp;").replace('<', "&lt;").replace('>', "&gt;").replace('"', "&quot;")
}

pub fn page(status: StatusCode, title: &str, body: &str) -> Response {
    let html = format!(
        "<!doctype html><meta charset=\"utf-8\">\n<meta name=\"viewport\" content=\"width=device-width,initial-scale=1\">\n\
         <title>{} · world</title><style>{STYLE}</style>\n<body><h1>{}</h1>{body}",
        esc(title),
        esc(title)
    );
    (status, Html(html)).into_response()
}

// web.mjs の originOf と同じ。
pub fn origin_of(headers: &HeaderMap) -> String {
    if let Ok(o) = std::env::var("WORLD_PUBLIC_ORIGIN") {
        if !o.is_empty() {
            return o.trim_end_matches('/').to_string();
        }
    }
    let get = |n: &str| headers.get(n).and_then(|v| v.to_str().ok()).map(|s| s.split(',').next().unwrap_or("").trim().to_string());
    let host = get("x-forwarded-host").or_else(|| get("host")).unwrap_or_else(|| "localhost".into());
    let proto = if get("x-forwarded-proto").as_deref() == Some("https") { "https" } else { "http" };
    format!("{proto}://{host}")
}

fn cors_json(status: StatusCode, v: Value) -> Response {
    let mut resp = (status, axum::Json(v)).into_response();
    for (k, val) in oauth::CORS {
        resp.headers_mut().insert(k, HeaderValue::from_static(val));
    }
    resp
}

fn with_cookies(mut resp: Response, cookies: [String; 2]) -> Response {
    for c in cookies {
        if let Ok(v) = HeaderValue::from_str(&c) {
            resp.headers_mut().append(header::SET_COOKIE, v);
        }
    }
    resp
}

fn form(body: &Bytes) -> HashMap<String, String> {
    url::form_urlencoded::parse(body).into_owned().collect()
}

fn query_string(params: &HashMap<String, String>) -> String {
    let mut keys: Vec<_> = params.keys().collect();
    keys.sort();
    let mut s = url::form_urlencoded::Serializer::new(String::new());
    for k in keys {
        s.append_pair(k, &params[k]);
    }
    s.finish()
}

fn cant(msg: &str) -> Response {
    page(StatusCode::BAD_REQUEST, "入口を渡せません", &format!("<p>{}</p>", esc(msg)))
}

// ── メタデータ・DCR ──────────────────────────────────────────────────────

pub async fn preflight() -> Response {
    let mut resp = StatusCode::NO_CONTENT.into_response();
    for (k, v) in oauth::CORS {
        resp.headers_mut().insert(k, HeaderValue::from_static(v));
    }
    resp
}

pub async fn protected_resource(headers: HeaderMap) -> Response {
    cors_json(StatusCode::OK, oauth::protected_resource(&origin_of(&headers)))
}

pub async fn auth_server(headers: HeaderMap) -> Response {
    cors_json(StatusCode::OK, oauth::auth_server(&origin_of(&headers)))
}

pub async fn register(State(app): State<AppState>, body: Bytes) -> Response {
    let meta: Value = if body.is_empty() {
        json!({})
    } else {
        match serde_json::from_slice(&body) {
            Ok(v @ Value::Object(_)) => v,
            _ => return cors_json(StatusCode::BAD_REQUEST, json!({ "error": "invalid_client_metadata" })),
        }
    };
    match app.oauth.register(&meta) {
        Ok(client) => cors_json(StatusCode::CREATED, client),
        Err(e) => cors_json(StatusCode::INTERNAL_SERVER_ERROR, json!({ "error": "server_error", "error_description": e.to_string() })),
    }
}

// ── 同意 ─────────────────────────────────────────────────────────────────

fn authorize_form(params: &HashMap<String, String>, message: Option<&str>) -> Response {
    let mut keys: Vec<_> = params.keys().filter(|k| k.as_str() != "passphrase").collect();
    keys.sort();
    let hidden: String = keys
        .iter()
        .map(|k| format!("<input type=\"hidden\" name=\"{}\" value=\"{}\">", esc(k), esc(&params[*k])))
        .collect();
    let mut shown = params.clone();
    shown.remove("passphrase");
    let msg = message.map(|m| format!("<p class=\"muted\">{}</p>", esc(m))).unwrap_or_default();
    let body = format!(
        "<div class=\"card\">\n<p>AI に、シロの部屋への入口を渡します。</p>\n\
         <p><a href=\"/oauth/sukhi/start?{}\">sukhi アカウントでログインして渡す</a> <span class=\"muted\">(推奨)</span></p>\n<hr>\n\
         <p class=\"muted\">または、合鍵を入れて渡す:</p>\n{msg}\n\
         <form method=\"post\" action=\"/oauth/authorize\">{hidden}\
         <input type=\"password\" name=\"passphrase\" autocomplete=\"current-password\" placeholder=\"合鍵\">\
         <p><button type=\"submit\">合鍵で渡す</button></p></form>\n</div>",
        esc(&query_string(&shown))
    );
    page(StatusCode::OK, "入口を渡す", &body)
}

// client と redirect_uri を先に確かめる(違えば、相手に送り返さず、ここで止める)。
fn known(app: &AppState, p: &HashMap<String, String>) -> Result<(), Response> {
    let id = p.get("client_id").map(String::as_str).unwrap_or("");
    let Some(client) = app.oauth.client(id) else { return Err(cant("知らない client です。")) };
    if !crate::store::redirect_allowed(&client, p.get("redirect_uri").map(String::as_str).unwrap_or("")) {
        return Err(cant("redirect_uri が登録と違います。"));
    }
    Ok(())
}

pub async fn authorize_get(State(app): State<AppState>, Query(p): Query<HashMap<String, String>>) -> Response {
    if let Err(r) = known(&app, &p) {
        return r;
    }
    if p.get("response_type").map(String::as_str) != Some("code") {
        // oxide-auth に渡すと、決まりどおり redirect_uri に error をつけて返す。
        return oauth::to_response(app.oauth.authorize(p, OWNER.into()), false);
    }
    authorize_form(&p, None)
}

pub async fn authorize_post(State(app): State<AppState>, body: Bytes) -> Response {
    let mut p = form(&body);
    if let Err(r) = known(&app, &p) {
        return r;
    }
    let given = p.remove("passphrase").unwrap_or_default();
    if !app.oauth.passphrase_ok(&given) {
        return authorize_form(&p, Some("合鍵が違うようです。"));
    }
    oauth::to_response(app.oauth.authorize(p, OWNER.into()), false)
}

pub async fn token(State(app): State<AppState>, headers: HeaderMap, body: Bytes) -> Response {
    let ctype = headers.get(header::CONTENT_TYPE).and_then(|v| v.to_str().ok()).unwrap_or("");
    let mut f = form(&body);
    if ctype.split(';').next().unwrap_or("").trim() == "application/json" {
        match serde_json::from_slice::<serde_json::Map<String, Value>>(&body) {
            Ok(m) => {
                for (k, v) in m {
                    f.insert(k, v.as_str().map(str::to_string).unwrap_or_else(|| v.to_string()));
                }
            }
            Err(_) => return cors_json(StatusCode::BAD_REQUEST, json!({ "error": "invalid_request" })),
        }
    }
    let auth = headers.get(header::AUTHORIZATION).and_then(|v| v.to_str().ok()).map(str::to_string);
    let oauth = app.oauth.clone();
    let resp = tokio::task::spawn_blocking(move || oauth.token(f, auth)).await;
    match resp {
        Ok(r) => oauth::to_response(r, true),
        Err(_) => cors_json(StatusCode::INTERNAL_SERVER_ERROR, json!({ "error": "server_error" })),
    }
}

// ── sukhi でログイン ─────────────────────────────────────────────────────

async fn to_sukhi(app: &AppState, headers: &HeaderMap, state: Value) -> Response {
    let signed = session::sign_state(&app.paths.passphrase(), &state);
    match login::sukhi_authorize_url(&app.paths, &origin_of(headers), signed).await {
        Ok(url) => Redirect::to(&url).into_response(),
        Err(e) => page(StatusCode::BAD_GATEWAY, "sukhi と話せません", &format!("<p>{}</p>", esc(&e.to_string()))),
    }
}

pub async fn sukhi_login(State(app): State<AppState>, headers: HeaderMap) -> Response {
    to_sukhi(&app, &headers, json!({ "purpose": "key" })).await
}

pub async fn sukhi_start(State(app): State<AppState>, headers: HeaderMap, Query(p): Query<HashMap<String, String>>) -> Response {
    if known(&app, &p).is_err() {
        return page(StatusCode::BAD_REQUEST, "入口を渡せません", "<p>client か redirect_uri が違います。</p>");
    }
    let get = |k: &str| p.get(k).cloned();
    let state = json!({
        "purpose": "client",
        "client_id": get("client_id"),
        "redirect_uri": get("redirect_uri"),
        "state": get("state").unwrap_or_default(),
        "code_challenge": get("code_challenge"),
        "code_challenge_method": get("code_challenge_method"),
        "scope": get("scope").unwrap_or_else(|| "world".into()),
        "resource": get("resource"),
    });
    to_sukhi(&app, &headers, state).await
}

// sukhi からの戻り。Mac の道(purpose: mac)は、Node が持つので、そのまま渡す。
pub async fn sukhi_callback(State(app): State<AppState>, req: Request) -> Response {
    let headers = req.headers().clone();
    let p: HashMap<String, String> = req.uri().query().map(|q| url::form_urlencoded::parse(q.as_bytes()).into_owned().collect()).unwrap_or_default();
    let key = app.paths.passphrase();
    let Some(st) = p.get("state").and_then(|s| session::verify_state(&key, s)) else {
        return page(StatusCode::BAD_REQUEST, "ログイン", "<p>state が読めません。もう一度、最初から。</p>");
    };
    if st.get("purpose").and_then(Value::as_str) == Some("mac") {
        return crate::backend::proxy(State(app.backend.clone()), req).await;
    }
    if let Some(e) = p.get("error") {
        return page(StatusCode::BAD_REQUEST, "ログイン", &format!("<p>sukhi: {}</p>", esc(e)));
    }
    let origin = origin_of(&headers);
    let acct = match login::sukhi_who(&app.paths, &origin, p.get("code").map(String::as_str).unwrap_or("")).await {
        Ok(a) => a,
        Err(e) => return page(StatusCode::BAD_GATEWAY, "sukhi と話せません", &format!("<p>{}</p>", esc(&e.to_string()))),
    };
    if !login::account_allowed(&acct) {
        return page(StatusCode::FORBIDDEN, "通せません", &format!("<p>@{} は、この部屋の許容に居ません。</p>", esc(&acct)));
    }
    let s = |k: &str| st.get(k).and_then(Value::as_str).map(str::to_string);
    match s("purpose").as_deref() {
        Some("key") => key_page(&app, &headers, &acct),
        Some("client") => {
            let mut params = HashMap::new();
            params.insert("response_type".to_string(), "code".to_string());
            for k in ["client_id", "redirect_uri", "state", "code_challenge", "code_challenge_method", "scope"] {
                if let Some(v) = s(k).filter(|v| !v.is_empty()) {
                    params.insert(k.into(), v);
                }
            }
            if params.contains_key("code_challenge") && !params.contains_key("code_challenge_method") {
                // oauth.mjs は challenge を S256 として見ていた。古い state のために合わせる。
                params.insert("code_challenge_method".into(), "S256".into());
            }
            oauth::to_response(app.oauth.authorize(params, acct), false)
        }
        _ => page(StatusCode::BAD_REQUEST, "ログイン", "<p>state が読めません。もう一度、最初から。</p>"),
    }
}

// 人間が自分の鍵を取りに来たとき(oauth.mjs の purpose: key と同じ)。
fn key_page(app: &AppState, headers: &HeaderMap, acct: &str) -> Response {
    let mut data = crate::store::AuthData::load(&app.paths);
    let (access, _, _) = data.issue("sukhi-login", "world", Some(acct));
    if let Err(e) = data.save(&app.paths) {
        return page(StatusCode::INTERNAL_SERVER_ERROR, "鍵", &format!("<p>鍵を残せませんでした: {}</p>", esc(&e.to_string())));
    }
    let rooms = [
        ("共有ドライブ", "/"),
        ("机(desk)", "/peek?path=desk"),
        ("書庫(library)", "/peek?path=library"),
        ("成果(achievements)", "/peek?path=achievements"),
        ("公開の日記", "/"),
    ];
    let items: String = rooms.iter().map(|(l, h)| format!("<li><a href=\"{h}\">{}</a></li>", esc(l))).collect();
    let days = crate::store::ACCESS_TTL_MS / 86_400_000;
    let body = format!(
        "<div class=\"card\"><p>@{a} として入れました。これで、この部屋に入れます。</p>\
         <p class=\"muted\">AI に渡す鍵:</p><p><code style=\"word-break:break-all\">{t}</code></p>\
         <p class=\"muted\">AI に渡すときは、この鍵を Bearer トークンとして使わせてください。期限は {days} 日。</p></div>\
         <div class=\"card\"><h2>入れる部屋</h2><ul>{items}</ul></div><p><a href=\"/\">窓口へ</a></p>",
        a = esc(acct),
        t = esc(&access)
    );
    with_cookies(page(StatusCode::OK, "鍵", &body), session::enter_cookies(&app.paths.passphrase(), headers, acct))
}

// ── 窓口の出入り ─────────────────────────────────────────────────────────
// 入れなかったときは、窓口(Racket の画面)へ戻し、決まった言葉を出してもらう(?m=)。
// 相手の言葉(Google の失敗の中身など)は URL に載せず、殻の記録にだけ残す。

fn retry(code: &str) -> Response {
    Redirect::to(&format!("/?m={code}")).into_response()
}

pub async fn enter(State(app): State<AppState>, headers: HeaderMap, body: Bytes) -> Response {
    let f = form(&body);
    if !app.oauth.passphrase_ok(f.get("passphrase").map(String::as_str).unwrap_or("")) {
        return retry("badkey");
    }
    with_cookies(Redirect::to("/").into_response(), session::enter_cookies(&app.paths.passphrase(), &headers, OWNER_ACCOUNT))
}

pub async fn enter_google(State(app): State<AppState>, headers: HeaderMap, body: Bytes) -> Response {
    let Some(client_id) = login::google_client_id() else { return retry("google-off") };
    let f = form(&body);
    let cookie = session::cookies(&headers).into_iter().find(|(k, _)| k == "g_csrf_token").map(|(_, v)| v);
    let sent = f.get("g_csrf_token");
    if cookie.is_none() || sent.is_none() || cookie.as_ref() != sent {
        return retry("google-csrf");
    }
    match login::google_email(f.get("credential").map(String::as_str).unwrap_or(""), &client_id).await {
        Ok(email) => with_cookies(Redirect::to("/").into_response(), session::enter_cookies(&app.paths.passphrase(), &headers, &email)),
        Err(e) => {
            eprintln!("loka-shell: Google ログインを確かめられなかった: {e}");
            retry("google")
        }
    }
}

pub async fn leave(headers: HeaderMap) -> Response {
    with_cookies(Redirect::to("/").into_response(), session::leave_cookies(&headers))
}

pub async fn method_not_allowed(method: Method) -> Response {
    cors_json(StatusCode::METHOD_NOT_ALLOWED, json!({ "error": "method_not_allowed", "method": method.as_str() }))
}

// ── 窓口の画面(Racket へ) ──────────────────────────────────────────────

pub async fn screen(State(app): State<AppState>, req: Request) -> Response {
    let account = session::session_account(&app.paths.passphrase(), req.headers());
    crate::backend::forward(&app.screens, req, Some(account)).await
}
