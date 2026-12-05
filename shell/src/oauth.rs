// OAuth 2.1 の認可サーバー。Web の AI のコネクタ登録を通す(oauth.mjs を移したもの)。
//
//   GET  /.well-known/oauth-protected-resource(/mcp)   この resource の AS はここ
//   GET  /.well-known/oauth-authorization-server       AS のメタデータ
//   POST /oauth/register                               DCR(手書き。oxide-auth に無い)
//   GET  /oauth/authorize                              合鍵を尋ねるページ(sukhi へ進む道もある)
//   POST /oauth/authorize                              合鍵を見て code を返す
//   POST /oauth/token                                  code / refresh を token に
//
// code を出す・token に換える・refresh の決まりは oxide-auth に任せる。PKCE は S256 だけ、送られたときに見る
// (固定クライアントは送らないことがある。oauth.mjs と同じ)。誰が許したかの確かめ(合鍵・sukhi)は、
// oxide-auth の前に殻が済ませ、結果だけを OwnerSolicitor として渡す。

use std::borrow::Cow;
use std::collections::HashMap;
use std::sync::{Arc, Mutex};

use axum::body::Body;
use axum::response::{IntoResponse, Response};
use base64::Engine;
use http::{HeaderMap, HeaderValue, StatusCode, header};
use oxide_auth::endpoint::{AccessTokenFlow, AuthorizationFlow, OwnerConsent, RefreshFlow, Solicitation};
use oxide_auth::frontends::simple::endpoint::{FnSolicitor, Generic, Vacant};
use oxide_auth::frontends::simple::extensions::{AddonList, Extended, Pkce};
use oxide_auth::frontends::simple::request::{Body as OBody, Request as OReq, Response as OResp, Status};
use oxide_auth::primitives::authorizer::AuthMap;
use oxide_auth::primitives::generator::RandomGenerator;
use oxide_auth::primitives::grant::{Extensions, Grant};
use oxide_auth::primitives::issuer::{IssuedToken, Issuer, RefreshedToken, TokenType};
use oxide_auth::primitives::registrar::{
    BoundClient, ClientUrl, PreGrant, RegisteredUrl, Registrar, RegistrarError,
};
use oxide_auth::primitives::scope::Scope;
use serde_json::{Map, Value, json};

use crate::store::{
    self, AuthData, Paths, client_secret_ok, get_client, issue_pair, peek_refresh, redirect_allowed, take_refresh_from,
};

pub const CORS: [(&str, &str); 3] = [
    ("access-control-allow-origin", "*"),
    ("access-control-allow-headers", "content-type, authorization"),
    ("access-control-allow-methods", "GET, POST, OPTIONS"),
];

// 合鍵で許したときの持ち主(auth.json には null で残る)。
pub const OWNER: &str = "\u{0}owner";

pub fn protected_resource(origin: &str) -> Value {
    json!({
        "resource": format!("{origin}/mcp"),
        "authorization_servers": [origin],
        "scopes_supported": ["world", "offline_access"],
        "bearer_methods_supported": ["header"],
        "resource_documentation": format!("{origin}/"),
    })
}

pub fn auth_server(origin: &str) -> Value {
    json!({
        "issuer": origin,
        "authorization_endpoint": format!("{origin}/oauth/authorize"),
        "token_endpoint": format!("{origin}/oauth/token"),
        "registration_endpoint": format!("{origin}/oauth/register"),
        "scopes_supported": ["world", "offline_access"],
        "response_types_supported": ["code"],
        "grant_types_supported": ["authorization_code", "refresh_token"],
        "code_challenge_methods_supported": ["S256"],
        "token_endpoint_auth_methods_supported": ["none", "client_secret_post", "client_secret_basic"],
    })
}

// ── oxide-auth に渡す三つ ────────────────────────────────────────────────

struct Clients<'a> {
    clients: &'a Map<String, Value>,
    static_client: &'a Value,
}

impl Clients<'_> {
    fn get(&self, id: &str) -> Option<Value> {
        get_client(self.clients, self.static_client, id)
    }
}

impl Registrar for Clients<'_> {
    fn bound_redirect<'a>(&self, bound: ClientUrl<'a>) -> Result<BoundClient<'a>, RegistrarError> {
        let client = self.get(&bound.client_id).ok_or(RegistrarError::Unspecified)?;
        let uri = bound.redirect_uri.ok_or(RegistrarError::Unspecified)?;
        if !redirect_allowed(&client, uri.as_str()) {
            return Err(RegistrarError::Unspecified);
        }
        Ok(BoundClient { client_id: bound.client_id, redirect_uri: Cow::Owned(RegisteredUrl::Exact(uri.into_owned())) })
    }

    fn negotiate(&self, client: BoundClient, scope: Option<Scope>) -> Result<PreGrant, RegistrarError> {
        let scope = match scope {
            Some(s) => s,
            None => "world".parse().map_err(|_| RegistrarError::PrimitiveError)?,
        };
        Ok(PreGrant { client_id: client.client_id.into_owned(), redirect_uri: client.redirect_uri.into_owned(), scope })
    }

    fn check(&self, client_id: &str, passphrase: Option<&[u8]>) -> Result<(), RegistrarError> {
        let client = self.get(client_id).ok_or(RegistrarError::Unspecified)?;
        let given = passphrase.map(|p| String::from_utf8_lossy(p).into_owned());
        if client_secret_ok(&client, given.as_deref()) { Ok(()) } else { Err(RegistrarError::Unspecified) }
    }
}

struct Tokens<'a> {
    tokens: &'a mut Map<String, Value>,
    refresh: &'a mut Map<String, Value>,
    dirty: &'a mut bool,
}

fn until(ms: u64) -> chrono::DateTime<chrono::Utc> {
    chrono::DateTime::from_timestamp_millis(ms as i64).unwrap_or_else(chrono::Utc::now)
}

fn account_of(owner_id: &str) -> Option<&str> {
    (owner_id != OWNER).then_some(owner_id)
}

// 記録から Grant を作りなおす(refresh のとき)。redirect_uri は記録に無いので、使われない仮のもの。
fn grant_from(rec: &Value) -> Option<Grant> {
    let s = |k: &str| rec.get(k).and_then(Value::as_str).map(str::to_string);
    Some(Grant {
        owner_id: s("account").unwrap_or_else(|| OWNER.to_string()),
        client_id: s("client_id")?,
        scope: s("scope").unwrap_or_else(|| "world".into()).parse().ok()?,
        redirect_uri: "http://localhost/".parse().ok()?,
        until: until(rec.get("expires_at")?.as_f64()? as u64),
        extensions: Extensions::new(),
    })
}

impl Issuer for Tokens<'_> {
    fn issue(&mut self, grant: Grant) -> Result<IssuedToken, ()> {
        let (token, refresh, expires) =
            issue_pair(self.tokens, self.refresh, &grant.client_id, &grant.scope.to_string(), account_of(&grant.owner_id));
        *self.dirty = true;
        Ok(IssuedToken { token, refresh: Some(refresh), until: until(expires), token_type: TokenType::Bearer })
    }

    // 古い refresh は使い捨て、新しい一組を出す(oauth.mjs と同じ)。
    fn refresh(&mut self, old: &str, grant: Grant) -> Result<RefreshedToken, ()> {
        take_refresh_from(self.refresh, old).ok_or(())?;
        let (token, refresh, expires) =
            issue_pair(self.tokens, self.refresh, &grant.client_id, &grant.scope.to_string(), account_of(&grant.owner_id));
        *self.dirty = true;
        Ok(RefreshedToken { token, refresh: Some(refresh), until: until(expires), token_type: TokenType::Bearer })
    }

    fn recover_token<'a>(&'a self, token: &'a str) -> Result<Option<Grant>, ()> {
        Ok(self.tokens.get(token).and_then(grant_from))
    }

    fn recover_refresh<'a>(&'a self, token: &'a str) -> Result<Option<Grant>, ()> {
        Ok(peek_refresh(self.refresh, token).as_ref().and_then(grant_from))
    }
}

// ── 流れ ─────────────────────────────────────────────────────────────────

pub struct OAuth {
    paths: Paths,
    static_client: Value,
    // 認可 code は短命(oxide-auth の既定で10分)。殻のメモリーだけに置く。
    codes: Mutex<AuthMap<RandomGenerator>>,
}

pub type Shared = Arc<OAuth>;

fn pkce_addons() -> AddonList {
    let mut addons = AddonList::new();
    let pkce = Arc::new(Pkce::optional());
    addons.push_authorization(pkce.clone());
    addons.push_access_token(pkce);
    addons
}

impl OAuth {
    pub fn new(paths: Paths) -> Shared {
        let static_client = paths.static_client();
        Arc::new(Self { paths, static_client, codes: Mutex::new(AuthMap::new(RandomGenerator::new(32))) })
    }

    pub fn client(&self, id: &str) -> Option<Value> {
        get_client(&AuthData::load(&self.paths).clients, &self.static_client, id)
    }

    pub fn register(&self, meta: &Value) -> std::io::Result<Value> {
        let _guard = self.codes.lock().unwrap_or_else(|e| e.into_inner());
        let mut data = AuthData::load(&self.paths);
        let client = data.register(meta);
        data.save(&self.paths)?;
        Ok(client)
    }

    // owner(合鍵なら OWNER、sukhi なら acct)が許したものとして、code を出してリダイレクトする。
    pub fn authorize(&self, params: HashMap<String, String>, owner: String) -> OResp {
        let mut codes = self.codes.lock().unwrap_or_else(|e| e.into_inner());
        let mut data = AuthData::load(&self.paths);
        let AuthData { clients, tokens, refresh, dirty, .. } = &mut data;
        let endpoint = Extended::extend_with(
            Generic {
                registrar: Clients { clients, static_client: &self.static_client },
                authorizer: &mut *codes,
                issuer: Tokens { tokens, refresh, dirty },
                solicitor: FnSolicitor(move |_: &mut OReq, _: Solicitation| OwnerConsent::Authorized(owner.clone())),
                scopes: Vacant,
                response: Vacant,
            },
            pkce_addons(),
        );
        let req = OReq { query: params, urlbody: HashMap::new(), auth: None };
        match AuthorizationFlow::prepare(endpoint).and_then(|mut flow| flow.execute(req)) {
            Ok(resp) => resp,
            Err(_) => bad_request(),
        }
    }

    // token の窓口。client は Basic か本文(client_secret_post)から。
    //   code … oxide-auth の allow_credentials_in_body で、本文の client_id / client_secret を読ませる
    //   refresh … oxide-auth は Basic しか見ないので、本文の client を Basic に直して渡す。
    //             公開クライアント(secret なし)の取り違えは oxide-auth が見ないので、先にここで断る(oauth.mjs と同じ)
    pub fn token(&self, form: HashMap<String, String>, authorization: Option<String>) -> OResp {
        let mut codes = self.codes.lock().unwrap_or_else(|e| e.into_inner());
        let mut data = AuthData::load(&self.paths);
        let basic = authorization.filter(|a| a.to_ascii_lowercase().starts_with("basic "));
        let is_refresh = form.get("grant_type").map(String::as_str) == Some("refresh_token");
        let auth = if is_refresh {
            if let (Some(id), Some(rec)) = (form.get("client_id"), form.get("refresh_token").and_then(|t| peek_refresh(&data.refresh, t))) {
                if rec.get("client_id").and_then(Value::as_str) != Some(id.as_str()) {
                    return json_error(StatusOr::Bad, "invalid_grant");
                }
            }
            basic.or_else(|| {
                let id = form.get("client_id")?;
                let secret = form.get("client_secret").map(String::as_str).unwrap_or("");
                let enc = |s: &str| url::form_urlencoded::byte_serialize(s.as_bytes()).collect::<String>();
                Some(format!("Basic {}", base64::engine::general_purpose::STANDARD.encode(format!("{}:{}", enc(id), enc(secret)))))
            })
        } else {
            basic
        };
        // Basic と本文の両方に client_id があると、oxide-auth は重複として断る。oauth.mjs は通していたので、
        // 同じ client なら本文の写しを落とす。違えば、ここで断る。
        let mut form = form;
        if let (Some(header), Some(body_id)) = (auth.as_deref(), form.get("client_id").cloned()) {
            if basic_user(header).as_deref() != Some(body_id.as_str()) {
                return json_error(StatusOr::Bad, "invalid_client");
            }
            form.remove("client_id");
        }
        let grant_type = form.get("grant_type").cloned().unwrap_or_default();
        let req = OReq { query: HashMap::new(), urlbody: form, auth };
        let resp = {
            let AuthData { clients, tokens, refresh, dirty, .. } = &mut data;
            let endpoint = Extended::extend_with(
                Generic {
                    registrar: Clients { clients, static_client: &self.static_client },
                    authorizer: &mut *codes,
                    issuer: Tokens { tokens, refresh, dirty },
                    solicitor: Vacant,
                    scopes: Vacant,
                    response: Vacant,
                },
                pkce_addons(),
            );
            match grant_type.as_str() {
                "authorization_code" => AccessTokenFlow::prepare(endpoint).and_then(|mut f| {
                    f.allow_credentials_in_body(true);
                    f.execute(req)
                }),
                "refresh_token" => RefreshFlow::prepare(endpoint).and_then(|mut f| f.execute(req)),
                _ => return json_error(StatusOr::Bad, "unsupported_grant_type"),
            }
        };
        if let Err(e) = data.save(&self.paths) {
            eprintln!("loka-shell: auth.json を書けなかった: {e}");
            return json_error(StatusOr::Bad, "server_error");
        }
        resp.unwrap_or_else(|_| json_error(StatusOr::Bad, "invalid_request"))
    }

    pub fn passphrase_ok(&self, given: &str) -> bool {
        store::same(given, &self.paths.passphrase())
    }
}

// "Basic base64(id:secret)" の id(form-urlencoded を戻したもの)。
fn basic_user(header: &str) -> Option<String> {
    let raw = base64::engine::general_purpose::STANDARD.decode(header.get(6..)?.trim()).ok()?;
    let text = String::from_utf8(raw).ok()?;
    let id = text.split(':').next()?;
    Some(url::form_urlencoded::parse(format!("v={id}").as_bytes()).next()?.1.into_owned())
}

enum StatusOr {
    Bad,
}

fn json_error(_: StatusOr, code: &str) -> OResp {
    OResp { status: Status::BadRequest, location: None, www_authenticate: None, body: Some(OBody::Json(json!({ "error": code }).to_string())) }
}

fn bad_request() -> OResp {
    OResp { status: Status::BadRequest, location: None, www_authenticate: None, body: Some(OBody::Text("入口を渡せません".into())) }
}

// oxide-auth の返事を axum の返事に。token の窓口は CORS と no-store をつける。
pub fn to_response(resp: OResp, cors: bool) -> Response {
    let status = match resp.status {
        Status::Ok => StatusCode::OK,
        Status::Redirect => StatusCode::FOUND,
        Status::BadRequest => StatusCode::BAD_REQUEST,
        Status::Unauthorized => StatusCode::UNAUTHORIZED,
    };
    let mut headers = HeaderMap::new();
    if let Some(loc) = resp.location.and_then(|u| HeaderValue::from_str(u.as_str()).ok()) {
        headers.insert(header::LOCATION, loc);
    }
    if let Some(w) = resp.www_authenticate.and_then(|w| HeaderValue::from_str(&w).ok()) {
        headers.insert(header::WWW_AUTHENTICATE, w);
    }
    if cors {
        for (k, v) in CORS {
            headers.insert(k, HeaderValue::from_static(v));
        }
        headers.insert(header::CACHE_CONTROL, HeaderValue::from_static("no-store"));
    }
    let body = match resp.body {
        Some(OBody::Json(j)) => {
            headers.insert(header::CONTENT_TYPE, HeaderValue::from_static("application/json"));
            Body::from(j)
        }
        Some(OBody::Text(t)) => {
            headers.insert(header::CONTENT_TYPE, HeaderValue::from_static("text/plain; charset=utf-8"));
            Body::from(t)
        }
        None => Body::empty(),
    };
    (status, headers, body).into_response()
}
