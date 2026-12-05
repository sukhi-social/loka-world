// 認可の記録(state/auth.json)と、合鍵・固定クライアント。auth.mjs と同じ形で読み書きする。
//
// 殻が立っているあいだ、auth.json を書くのは殻ひとり(Node は WORLD_BEHIND_SHELL=1 で書かない)。
// 形は Node と同じ: { clients, codes, tokens, refresh }。トークンは a_ / r_、client は c_ で始まる。
// これまでに Node が配ったトークンは、そのまま通る。認可 code は短命なので、殻のメモリーに置く。

use std::path::{Path, PathBuf};
use std::time::{SystemTime, UNIX_EPOCH};

use rand::RngCore;
use serde_json::{Map, Value, json};
use subtle::ConstantTimeEq;

pub const OWNER_ACCOUNT: &str = "kuro43_";
pub const ACCESS_TTL_MS: u64 = 90 * 24 * 60 * 60 * 1000;
pub const REFRESH_TTL_MS: u64 = 365 * 24 * 60 * 60 * 1000;

pub fn now_ms() -> u64 {
    SystemTime::now().duration_since(UNIX_EPOCH).map(|d| d.as_millis() as u64).unwrap_or(0)
}

pub fn random_hex(bytes: usize) -> String {
    let mut buf = vec![0u8; bytes];
    rand::rng().fill_bytes(&mut buf);
    hex::encode(buf)
}

fn random_b64url(bytes: usize) -> String {
    use base64::Engine;
    let mut buf = vec![0u8; bytes];
    rand::rng().fill_bytes(&mut buf);
    base64::engine::general_purpose::URL_SAFE_NO_PAD.encode(buf)
}

pub fn same(a: &str, b: &str) -> bool {
    bool::from(a.as_bytes().ct_eq(b.as_bytes()))
}

// 書きかけを見せないよう、隣に書いてから名前を変える。持ち主だけが読める。
fn write_private(path: &Path, text: &str) -> std::io::Result<()> {
    use std::os::unix::fs::{OpenOptionsExt, PermissionsExt};
    if let Some(dir) = path.parent() {
        std::fs::create_dir_all(dir)?;
        let _ = std::fs::set_permissions(dir, std::fs::Permissions::from_mode(0o700));
    }
    let tmp = path.with_extension(format!("{}.tmp", std::process::id()));
    {
        use std::io::Write;
        let mut f = std::fs::OpenOptions::new().write(true).create(true).truncate(true).mode(0o600).open(&tmp)?;
        f.write_all(text.as_bytes())?;
    }
    std::fs::rename(&tmp, path)?;
    let _ = std::fs::set_permissions(path, std::fs::Permissions::from_mode(0o600));
    Ok(())
}

#[derive(Clone, Debug)]
pub struct Paths {
    pub state_dir: PathBuf,
}

impl Paths {
    pub fn auth_file(&self) -> PathBuf {
        self.state_dir.join("auth.json")
    }

    // 合鍵。WORLD_PASSPHRASE → WORLD_TOKEN → state/passphrase。無ければ作って残す(auth.mjs と同じ)。
    pub fn passphrase(&self) -> String {
        for name in ["WORLD_PASSPHRASE", "WORLD_TOKEN"] {
            if let Ok(v) = std::env::var(name) {
                if !v.is_empty() {
                    return v;
                }
            }
        }
        let file = self.state_dir.join("passphrase");
        if let Ok(text) = std::fs::read_to_string(&file) {
            let key = text.trim().to_string();
            if !key.is_empty() {
                return key;
            }
        }
        let key = random_b64url(24);
        match write_private(&file, &format!("{key}\n")) {
            Ok(()) => eprintln!("loka-shell: 合鍵を作りました → {}\nloka-shell: 合鍵: {key}", file.display()),
            Err(e) => eprintln!("loka-shell: 合鍵を残せなかった({e})。この起動のあいだだけ使う"),
        }
        key
    }

    // 固定の OAuth クライアント(DCR を使わない相手)。環境 → state/oauth_client.json → 作って残す。
    pub fn static_client(&self) -> Value {
        if let Ok(id) = std::env::var("WORLD_OAUTH_CLIENT_ID") {
            if !id.is_empty() {
                let uris: Vec<String> = std::env::var("WORLD_OAUTH_REDIRECT_URIS")
                    .unwrap_or_else(|_| "*".into())
                    .split(',')
                    .map(|s| s.trim().to_string())
                    .filter(|s| !s.is_empty())
                    .collect();
                let secret = std::env::var("WORLD_OAUTH_CLIENT_SECRET").ok().filter(|s| !s.is_empty());
                return json!({ "client_id": id, "client_secret": secret, "client_name": "static", "redirect_uris": uris });
            }
        }
        let file = self.state_dir.join("oauth_client.json");
        if let Some(v) = std::fs::read_to_string(&file).ok().and_then(|t| serde_json::from_str(&t).ok()) {
            return v;
        }
        let client = json!({
            "client_id": format!("c_{}", random_hex(16)),
            "client_secret": random_b64url(24),
            "client_name": "static",
            "redirect_uris": ["*"],
        });
        match write_private(&file, &format!("{}\n", serde_json::to_string_pretty(&client).unwrap_or_default())) {
            Ok(()) => eprintln!(
                "loka-shell: OAuth client を作りました → {}\nloka-shell: client_id: {}\nloka-shell: client_secret: {}",
                file.display(),
                client["client_id"].as_str().unwrap_or(""),
                client["client_secret"].as_str().unwrap_or("")
            ),
            Err(e) => eprintln!("loka-shell: OAuth client を残せなかった({e})"),
        }
        client
    }
}

// auth.json の中身。知らない鍵も、そのまま残して書き戻す。
#[derive(Debug, Default)]
pub struct AuthData {
    pub clients: Map<String, Value>,
    pub tokens: Map<String, Value>,
    pub refresh: Map<String, Value>,
    rest: Map<String, Value>,
    pub dirty: bool,
}

impl AuthData {
    pub fn load(paths: &Paths) -> Self {
        let mut all: Map<String, Value> = std::fs::read_to_string(paths.auth_file())
            .ok()
            .and_then(|t| serde_json::from_str(&t).ok())
            .unwrap_or_default();
        let mut take = |k: &str| match all.remove(k) {
            Some(Value::Object(m)) => m,
            _ => Map::new(),
        };
        let clients = take("clients");
        let tokens = take("tokens");
        let refresh = take("refresh");
        Self { clients, tokens, refresh, rest: all, dirty: false }
    }

    pub fn save(&mut self, paths: &Paths) -> std::io::Result<()> {
        if !self.dirty {
            return Ok(());
        }
        let mut all = self.rest.clone();
        all.entry("codes").or_insert_with(|| json!({}));
        all.insert("clients".into(), Value::Object(self.clients.clone()));
        all.insert("tokens".into(), Value::Object(self.tokens.clone()));
        all.insert("refresh".into(), Value::Object(self.refresh.clone()));
        write_private(&paths.auth_file(), &serde_json::to_string_pretty(&Value::Object(all)).unwrap_or_default())?;
        self.dirty = false;
        Ok(())
    }

    // DCR。auth.mjs の registerClient と同じ形。
    pub fn register(&mut self, meta: &Value) -> Value {
        let id = format!("c_{}", random_hex(32));
        let uris = meta.get("redirect_uris").filter(|v| v.is_array()).cloned().unwrap_or_else(|| json!([]));
        let client = json!({
            "client_id": id,
            "client_id_issued_at": now_ms() / 1000,
            "client_name": meta.get("client_name").cloned().unwrap_or_else(|| json!("unknown")),
            "redirect_uris": uris,
            "token_endpoint_auth_method": "none",
            "grant_types": ["authorization_code", "refresh_token"],
            "response_types": ["code"],
            "scope": meta.get("scope").cloned().unwrap_or_else(|| json!("world")),
        });
        self.clients.insert(id, client.clone());
        self.dirty = true;
        client
    }

    pub fn issue(&mut self, client_id: &str, scope: &str, account: Option<&str>) -> (String, String, u64) {
        self.dirty = true;
        issue_pair(&mut self.tokens, &mut self.refresh, client_id, scope, account)
    }

}

fn live(rec: Value) -> Option<Value> {
    let expires = rec.get("expires_at").and_then(Value::as_f64).unwrap_or(0.0);
    (expires >= now_ms() as f64).then_some(rec)
}

// a_ と r_ を一組出す。account は None(持ち主。null で残す)か、sukhi・Google のアカウント。
pub fn issue_pair(
    tokens: &mut Map<String, Value>,
    refresh: &mut Map<String, Value>,
    client_id: &str,
    scope: &str,
    account: Option<&str>,
) -> (String, String, u64) {
    let access = format!("a_{}", random_hex(32));
    let refresh_token = format!("r_{}", random_hex(32));
    let now = now_ms();
    let acct = account.map(Value::from).unwrap_or(Value::Null);
    tokens.insert(
        access.clone(),
        json!({ "client_id": client_id, "scope": scope, "account": acct, "expires_at": now + ACCESS_TTL_MS }),
    );
    refresh.insert(
        refresh_token.clone(),
        json!({ "client_id": client_id, "scope": scope, "account": acct, "expires_at": now + REFRESH_TTL_MS }),
    );
    (access, refresh_token, now + ACCESS_TTL_MS)
}

// 使い捨て。期限切れでも消す(auth.mjs の takeRefresh と同じ)。
pub fn take_refresh_from(refresh: &mut Map<String, Value>, token: &str) -> Option<Value> {
    live(refresh.remove(token)?)
}

pub fn peek_refresh(refresh: &Map<String, Value>, token: &str) -> Option<Value> {
    live(refresh.get(token)?.clone())
}

// 固定クライアントも含めて、client を引く(auth.mjs の getClient と同じ)。
pub fn get_client(clients: &Map<String, Value>, static_client: &Value, client_id: &str) -> Option<Value> {
    if let Some(c) = clients.get(client_id) {
        return Some(c.clone());
    }
    if static_client.get("client_id").and_then(Value::as_str) == Some(client_id) {
        let mut c = static_client.clone();
        let has_secret = c.get("client_secret").and_then(Value::as_str).is_some_and(|s| !s.is_empty());
        c["token_endpoint_auth_method"] = json!(if has_secret { "client_secret_post" } else { "none" });
        c["grant_types"] = json!(["authorization_code", "refresh_token"]);
        c["response_types"] = json!(["code"]);
        c["scope"] = json!("world");
        return Some(c);
    }
    None
}

// "*" はどこへでも、末尾 "*" は前方一致、ほかは完全一致(auth.mjs の redirectAllowed と同じ)。
pub fn redirect_allowed(client: &Value, redirect_uri: &str) -> bool {
    if redirect_uri.is_empty() {
        return false;
    }
    client
        .get("redirect_uris")
        .and_then(Value::as_array)
        .into_iter()
        .flatten()
        .filter_map(Value::as_str)
        .any(|p| match p {
            "*" => true,
            p if p.ends_with('*') => redirect_uri.starts_with(&p[..p.len() - 1]),
            p => p == redirect_uri,
        })
}

// 公開クライアント(secret なし)は通す。秘密があれば、時間の揺れない比べかたで。
pub fn client_secret_ok(client: &Value, provided: Option<&str>) -> bool {
    match client.get("client_secret").and_then(Value::as_str).filter(|s| !s.is_empty()) {
        None => true,
        Some(secret) => same(provided.unwrap_or(""), secret),
    }
}

// トークンの持ち主(auth.mjs の tokenAccount と同じ)。通らなければ None。
pub fn token_account(paths: &Paths, given: &str) -> Option<String> {
    if given.is_empty() {
        return None;
    }
    if same(given, &paths.passphrase()) {
        return Some(OWNER_ACCOUNT.to_string());
    }
    let data = AuthData::load(paths);
    let rec = data.tokens.get(given)?;
    let expires = rec.get("expires_at").and_then(Value::as_f64)?;
    if expires < now_ms() as f64 {
        return None;
    }
    let account = rec.get("account").and_then(Value::as_str).unwrap_or(OWNER_ACCOUNT);
    Some(if account == "owner" { OWNER_ACCOUNT } else { account }.to_string())
}

#[cfg(test)]
mod tests {
    use super::*;

    fn temp_paths(name: &str) -> Paths {
        let dir = std::env::temp_dir().join(format!("loka-shell-{name}-{}", std::process::id()));
        let _ = std::fs::remove_dir_all(&dir);
        Paths { state_dir: dir }
    }

    #[test]
    fn redirects_follow_auth_mjs() {
        let c = json!({ "redirect_uris": ["https://a.example/cb", "https://b.example/*"] });
        assert!(redirect_allowed(&c, "https://a.example/cb"));
        assert!(!redirect_allowed(&c, "https://a.example/cb2"));
        assert!(redirect_allowed(&c, "https://b.example/x/y"));
        assert!(!redirect_allowed(&c, "https://c.example/"));
        assert!(!redirect_allowed(&c, ""));
        assert!(redirect_allowed(&json!({ "redirect_uris": ["*"] }), "https://any.example/"));
    }

    #[test]
    fn issued_tokens_are_kept_in_the_node_shape_and_unknown_keys_survive() {
        let paths = temp_paths("issue");
        write_private(&paths.auth_file(), r#"{"clients":{},"codes":{},"tokens":{},"refresh":{},"extra":{"keep":1}}"#).unwrap();
        // SAFETY: テストの中だけ。
        unsafe { std::env::set_var("WORLD_PASSPHRASE", "k") };
        let mut data = AuthData::load(&paths);
        let (access, refresh, _) = data.issue("c_1", "world", Some("someone"));
        data.save(&paths).unwrap();
        let raw: Value = serde_json::from_str(&std::fs::read_to_string(paths.auth_file()).unwrap()).unwrap();
        assert_eq!(raw["extra"]["keep"], 1);
        assert_eq!(raw["tokens"][&access]["account"], "someone");
        assert!(access.starts_with("a_") && access.len() == 66);
        assert_eq!(token_account(&paths, &access).as_deref(), Some("someone"));
        let mut data = AuthData::load(&paths);
        assert!(take_refresh_from(&mut data.refresh, &refresh).is_some());
        assert!(take_refresh_from(&mut data.refresh, &refresh).is_none());
        let _ = std::fs::remove_dir_all(&paths.state_dir);
    }
}
