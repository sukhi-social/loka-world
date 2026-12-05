// 外の誰かでログインしてもらう側。
//   sukhi  … oauth2 crate(Mastodon 風の OAuth2)。loka の app は、無ければ sukhi に登録して state/sukhi_app.json に残す
//   Google … openidconnect crate(Google Identity Services の ID トークンを確かめる)
// どちらも sukhi_login.mjs・portal.mjs と同じ決まり。声(voice)の app は Node のまま。

use std::time::Duration;

use oauth2::basic::BasicClient;
use oauth2::{AuthType, AuthUrl, AuthorizationCode, ClientId, ClientSecret, CsrfToken, RedirectUrl, Scope, TokenResponse, TokenUrl};
use openidconnect::core::{CoreClient, CoreIdToken, CoreProviderMetadata};
use openidconnect::{IssuerUrl, Nonce};
use serde_json::{Value, json};

use crate::store::Paths;

const TIMEOUT: Duration = Duration::from_secs(15);

fn http() -> anyhow::Result<oauth2::reqwest::Client> {
    // 認可の流れでは、リダイレクトを追わない(相手に送り返す値を、途中で漏らさない)。
    Ok(oauth2::reqwest::ClientBuilder::new()
        .redirect(oauth2::reqwest::redirect::Policy::none())
        .timeout(TIMEOUT)
        .build()?)
}

pub fn sukhi_base() -> String {
    std::env::var("SUKHI_BASE_URL")
        .ok()
        .or_else(|| std::env::var("MASTODON_API_BASE_URL").ok())
        .filter(|s| !s.is_empty())
        .unwrap_or_else(|| "https://sukhi.f3liz.casa".into())
        .trim_end_matches('/')
        .to_string()
}

fn norm(acct: &str) -> String {
    acct.trim().trim_start_matches('@').to_lowercase()
}

pub fn account_allowed(acct: &str) -> bool {
    std::env::var("WORLD_ALLOWED_ACCOUNTS")
        .unwrap_or_else(|_| "kuro43_".into())
        .split(',')
        .map(norm)
        .filter(|s| !s.is_empty())
        .any(|a| a == norm(acct))
}

struct SukhiApp {
    client_id: String,
    client_secret: String,
    redirect_uri: String,
}

const SCOPE: &str = "read";
const CALLBACK: &str = "/oauth/sukhi/callback";

// env(SUKHI_CLIENT_ID…)が先、無ければ state/sukhi_app.json、無ければ登録して残す。
async fn sukhi_app(paths: &Paths, origin: &str) -> anyhow::Result<SukhiApp> {
    if let Ok(id) = std::env::var("SUKHI_CLIENT_ID") {
        if !id.is_empty() {
            return Ok(SukhiApp {
                client_id: id,
                client_secret: std::env::var("SUKHI_CLIENT_SECRET").unwrap_or_default(),
                redirect_uri: std::env::var("SUKHI_REDIRECT_URI").unwrap_or_else(|_| format!("{origin}{CALLBACK}")),
            });
        }
    }
    let file = paths.state_dir.join("sukhi_app.json");
    if let Some(v) = std::fs::read_to_string(&file).ok().and_then(|t| serde_json::from_str::<Value>(&t).ok()) {
        if let Some(id) = v.get("client_id").and_then(Value::as_str) {
            let s = |k: &str| v.get(k).and_then(Value::as_str).unwrap_or("").to_string();
            return Ok(SukhiApp { client_id: id.into(), client_secret: s("client_secret"), redirect_uri: s("redirect_uri") });
        }
    }
    let redirect_uri = format!("{origin}{CALLBACK}");
    let resp = http()?
        .post(format!("{}/api/v1/apps", sukhi_base()))
        .json(&json!({ "client_name": "loka", "redirect_uris": redirect_uri, "scopes": SCOPE, "website": origin }))
        .send()
        .await?;
    if !resp.status().is_success() {
        anyhow::bail!("sukhi の app 登録に失敗: HTTP {}", resp.status());
    }
    let j: Value = resp.json().await?;
    let app = json!({
        "client_id": j["client_id"], "client_secret": j["client_secret"], "redirect_uri": redirect_uri, "scope": SCOPE,
    });
    if std::fs::create_dir_all(&paths.state_dir).is_ok() {
        use std::os::unix::fs::OpenOptionsExt;
        let _ = std::fs::OpenOptions::new()
            .write(true)
            .create(true)
            .truncate(true)
            .mode(0o600)
            .open(&file)
            .and_then(|mut f| std::io::Write::write_all(&mut f, format!("{}\n", serde_json::to_string_pretty(&app)?).as_bytes()));
        eprintln!("loka-shell: sukhi app(login)を登録しました → {}", file.display());
    }
    Ok(SukhiApp {
        client_id: j["client_id"].as_str().unwrap_or("").into(),
        client_secret: j["client_secret"].as_str().unwrap_or("").into(),
        redirect_uri,
    })
}

fn sukhi_client(app: &SukhiApp) -> anyhow::Result<oauth2::Client<
    oauth2::basic::BasicErrorResponse,
    oauth2::basic::BasicTokenResponse,
    oauth2::basic::BasicTokenIntrospectionResponse,
    oauth2::StandardRevocableToken,
    oauth2::basic::BasicRevocationErrorResponse,
    oauth2::EndpointSet,
    oauth2::EndpointNotSet,
    oauth2::EndpointNotSet,
    oauth2::EndpointNotSet,
    oauth2::EndpointSet,
>> {
    let base = sukhi_base();
    Ok(BasicClient::new(ClientId::new(app.client_id.clone()))
        .set_client_secret(ClientSecret::new(app.client_secret.clone()))
        .set_auth_uri(AuthUrl::new(format!("{base}/oauth/authorize"))?)
        .set_token_uri(TokenUrl::new(format!("{base}/oauth/token"))?)
        .set_redirect_uri(RedirectUrl::new(app.redirect_uri.clone())?)
        .set_auth_type(AuthType::RequestBody))
}

pub async fn sukhi_authorize_url(paths: &Paths, origin: &str, state: String) -> anyhow::Result<String> {
    let app = sukhi_app(paths, origin).await?;
    let (url, _) = sukhi_client(&app)?.authorize_url(|| CsrfToken::new(state)).add_scope(Scope::new(SCOPE.into())).url();
    Ok(url.to_string())
}

// code を sukhi のトークンに換え、verify_credentials で誰かを知る。返すのは acct(先頭の @ なし)。
pub async fn sukhi_who(paths: &Paths, origin: &str, code: &str) -> anyhow::Result<String> {
    let app = sukhi_app(paths, origin).await?;
    let http = http()?;
    let token = sukhi_client(&app)?
        .exchange_code(AuthorizationCode::new(code.into()))
        .add_extra_param("scope", SCOPE)
        .request_async(&http)
        .await
        .map_err(|e| anyhow::anyhow!("sukhi の token 交換に失敗: {e}"))?;
    let me: Value = http
        .get(format!("{}/api/v1/accounts/verify_credentials", sukhi_base()))
        .bearer_auth(token.access_token().secret())
        .send()
        .await?
        .error_for_status()
        .map_err(|e| anyhow::anyhow!("sukhi の verify に失敗: {e}"))?
        .json()
        .await?;
    Ok(me.get("acct").and_then(Value::as_str).unwrap_or("").trim_start_matches('@').to_string())
}

// ── Google ───────────────────────────────────────────────────────────────

pub fn google_client_id() -> Option<String> {
    std::env::var("WORLD_GOOGLE_CLIENT_ID").ok().filter(|s| !s.is_empty())
}

pub fn google_domain() -> String {
    std::env::var("WORLD_GOOGLE_DOMAIN").unwrap_or_else(|_| "floorp.app".into()).trim_start_matches('@').to_lowercase()
}

// ID トークンを確かめて、メール(小文字)を返す。署名・期限・aud は openidconnect に任せる。
// iss は "accounts.google.com" と "https://accounts.google.com" の両方を通す(Google の決まり)。
pub async fn google_email(credential: &str, client_id: &str) -> anyhow::Result<String> {
    let http = http()?;
    let meta = CoreProviderMetadata::discover_async(IssuerUrl::new("https://accounts.google.com".into())?, &http)
        .await
        .map_err(|e| anyhow::anyhow!("Google の鍵を取れませんでした: {e}"))?;
    let client = CoreClient::from_provider_metadata(meta, openidconnect::ClientId::new(client_id.into()), None);
    let verifier = client.id_token_verifier().require_issuer_match(false);
    let token: CoreIdToken = credential.parse().map_err(|_| anyhow::anyhow!("credential の形が不正"))?;
    let claims = token
        .claims(&verifier, |_: Option<&Nonce>| Ok::<(), String>(()))
        .map_err(|e| anyhow::anyhow!("credential を確かめられない: {e}"))?;
    let iss = claims.issuer().as_str();
    if iss != "accounts.google.com" && iss != "https://accounts.google.com" {
        anyhow::bail!("iss が合わない");
    }
    if claims.email_verified() != Some(true) {
        anyhow::bail!("メールが未確認");
    }
    let email = claims.email().map(|e| e.as_str().to_lowercase()).unwrap_or_default();
    let domain = google_domain();
    if !email.ends_with(&format!("@{domain}")) {
        anyhow::bail!("@{domain} のアカウントだけ入れます");
    }
    Ok(email)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn allowed_accounts_ignore_at_and_case() {
        // SAFETY: テストの中だけ。
        unsafe { std::env::set_var("WORLD_ALLOWED_ACCOUNTS", "kuro43_, @Friend") };
        assert!(account_allowed("@Kuro43_"));
        assert!(account_allowed("friend"));
        assert!(!account_allowed("stranger"));
        assert!(!account_allowed(""));
    }
}
