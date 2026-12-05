// 署名つきの state と、窓口の cookie。auth.mjs と同じ形にして、Node の窓口がそのまま読めるようにする。
//   state         … base64url(JSON) + "." + base64url(HMAC-SHA256(合鍵, payload))
//   world_visit   … hex(HMAC-SHA256(合鍵, "world_visit"))
//   world_acct    … encodeURIComponent(signState({ account, version: 2 }))

use base64::Engine;
use base64::engine::general_purpose::URL_SAFE_NO_PAD;
use hmac::{Hmac, Mac};
use http::HeaderMap;
use serde_json::{Value, json};
use sha2::Sha256;

use crate::store::same;

const VISIT_TTL_S: u64 = 7 * 24 * 60 * 60;

fn mac(key: &str, data: &[u8]) -> Vec<u8> {
    let mut m = Hmac::<Sha256>::new_from_slice(key.as_bytes()).expect("HMAC は鍵の長さを選ばない");
    m.update(data);
    m.finalize().into_bytes().to_vec()
}

pub fn sign_state(key: &str, value: &Value) -> String {
    let payload = URL_SAFE_NO_PAD.encode(serde_json::to_vec(value).unwrap_or_default());
    let sig = URL_SAFE_NO_PAD.encode(mac(key, payload.as_bytes()));
    format!("{payload}.{sig}")
}

pub fn verify_state(key: &str, text: &str) -> Option<Value> {
    let (payload, sig) = text.split_once('.')?;
    if payload.is_empty() || sig.is_empty() || sig.contains('.') {
        return None;
    }
    let want = URL_SAFE_NO_PAD.encode(mac(key, payload.as_bytes()));
    if !same(sig, &want) {
        return None;
    }
    // Node の Buffer.from(_, "base64url") は、末尾の = があっても無くても読む。
    let bytes = URL_SAFE_NO_PAD.decode(payload.trim_end_matches('=')).ok()?;
    serde_json::from_slice(&bytes).ok()
}

fn visit_value(key: &str) -> String {
    hex::encode(mac(key, b"world_visit"))
}

fn secure(headers: &HeaderMap) -> bool {
    headers
        .get("x-forwarded-proto")
        .and_then(|v| v.to_str().ok())
        .map(|v| v.split(',').next().unwrap_or("").trim() == "https")
        .unwrap_or(false)
}

fn cookie(headers: &HeaderMap, name: &str, value: &str, max_age: u64) -> String {
    let mut parts = vec![format!("{name}={value}"), format!("Max-Age={max_age}"), "Path=/".into(), "HttpOnly".into(), "SameSite=Lax".into()];
    if secure(headers) {
        parts.push("Secure".into());
    }
    parts.join("; ")
}

// 入った印(二つ)。
pub fn enter_cookies(key: &str, headers: &HeaderMap, account: &str) -> [String; 2] {
    let acct = sign_state(key, &json!({ "account": account, "version": 2 }));
    [
        cookie(headers, "world_visit", &visit_value(key), VISIT_TTL_S),
        cookie(headers, "world_acct", &url::form_urlencoded::byte_serialize(acct.as_bytes()).collect::<String>(), VISIT_TTL_S),
    ]
}

pub fn leave_cookies(headers: &HeaderMap) -> [String; 2] {
    [cookie(headers, "world_visit", "", 0), cookie(headers, "world_acct", "", 0)]
}

// 窓口の cookie から、入った人のアカウント(auth.mjs の visitOk + accountFrom と同じ)。
pub fn session_account(key: &str, headers: &HeaderMap) -> Option<String> {
    let jar = cookies(headers);
    let get = |n: &str| jar.iter().find(|(k, _)| k == n).map(|(_, v)| v.clone());
    let visit = get("world_visit").filter(|v| !v.is_empty())?;
    if !same(&visit, &visit_value(key)) {
        return None;
    }
    let v = verify_state(key, &get("world_acct")?)?;
    let account = v.get("account")?.as_str()?;
    if v.get("version").and_then(Value::as_i64) == Some(2) {
        Some(account.to_string())
    } else if account == "owner" {
        Some(crate::store::OWNER_ACCOUNT.to_string())
    } else {
        None
    }
}

pub fn cookies(headers: &HeaderMap) -> Vec<(String, String)> {
    headers
        .get_all("cookie")
        .iter()
        .filter_map(|v| v.to_str().ok())
        .flat_map(|v| v.split(';'))
        .filter_map(|part| {
            let (k, v) = part.split_once('=')?;
            let v = url::form_urlencoded::parse(format!("v={}", v.trim()).as_bytes()).next()?.1.into_owned();
            Some((k.trim().to_string(), v))
        })
        .collect()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn state_round_trips_and_rejects_tampering() {
        let s = sign_state("k", &json!({ "purpose": "client", "state": "x" }));
        assert_eq!(verify_state("k", &s).unwrap()["purpose"], "client");
        assert!(verify_state("other", &s).is_none());
        let (p, sig) = s.split_once('.').unwrap();
        let forged = format!("{}.{sig}", URL_SAFE_NO_PAD.encode(br#"{"purpose":"mac"}"#));
        assert!(verify_state("k", &forged).is_none());
        assert!(verify_state("k", p).is_none());
    }

    // Node(auth.mjs)が "k" で作った値。node-24 -e で作って写した。
    #[test]
    fn session_reads_the_cookies_it_wrote() {
        let mut h = HeaderMap::new();
        let [visit, acct] = enter_cookies("k", &h, "someone");
        let jar = [visit, acct].iter().map(|c| c.split(';').next().unwrap().to_string()).collect::<Vec<_>>().join("; ");
        h.insert("cookie", jar.parse().unwrap());
        assert_eq!(session_account("k", &h).as_deref(), Some("someone"));
        assert_eq!(session_account("other", &h), None);
        let mut only_acct = HeaderMap::new();
        only_acct.insert("cookie", jar.split("; ").nth(1).unwrap().parse().unwrap());
        assert_eq!(session_account("k", &only_acct), None);
    }

    #[test]
    fn matches_values_made_by_node() {
        assert_eq!(visit_value("k"), NODE_VISIT);
        assert_eq!(verify_state("k", NODE_STATE).unwrap()["account"], "kuro43_");
    }
    const NODE_VISIT: &str = "6e2077560a2f6a95de8d1945fa1664e1f2a45c85ff2cafa07effc753470e833f";
    const NODE_STATE: &str = "eyJhY2NvdW50Ijoia3VybzQzXyIsInZlcnNpb24iOjJ9.lWKRDWkBqXD9SoaFXE0lLF8TqW5lUR13HpIlZEdIRcQ";
}
