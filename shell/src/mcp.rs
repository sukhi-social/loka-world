// MCP の受け口。道具の一覧と呼び出しは、呼んだ人のトークンのまま Node へ渡す。
// 待つあいだ(run_flow の wait など)、呼び手が progressToken をくれていれば、間をおいて progress を送る。
// 返事が流れる形(SSE)になり、途中で切られにくくなる(server.mjs の WORLD_MCP_SSE と同じねらい)。

use std::sync::Arc;
use std::time::Duration;

use rmcp::model::{
    CallToolRequestParams, CallToolResponse, CallToolResult, ErrorCode, InitializeResult, ListToolsResult,
    PaginatedRequestParams, ProgressNotificationParam, ServerCapabilities, ServerConfig,
};
use rmcp::service::RequestContext;
use rmcp::{ErrorData, RoleServer, ServerHandler};
use serde_json::Value;

use crate::backend::Backend;
use crate::eval::{self, Evaluator};

// 確かめを通った人。殻のミドルウェアが、要求の extensions に入れる。
#[derive(Clone, Debug)]
pub struct Caller {
    pub account: String,
}

#[derive(Clone)]
pub struct Shell {
    pub backend: Backend,
    // rhombus_eval(WORLD_RHOMBUS=1 で、走り手と箱があるときだけ)
    pub eval: Option<Arc<Evaluator>>,
    pub instructions: Arc<Option<String>>,
    pub keepalive: Duration,
}

fn caller(ctx: &RequestContext<RoleServer>) -> Result<Caller, ErrorData> {
    ctx.extensions
        .get::<http::request::Parts>()
        .and_then(|p| p.extensions.get::<Caller>().cloned())
        .ok_or_else(|| ErrorData::new(ErrorCode(-32001), "token が要ります", None))
}

fn decode<T: serde::de::DeserializeOwned>(v: Value) -> Result<T, ErrorData> {
    serde_json::from_value(v).map_err(|e| ErrorData::new(ErrorCode(-32603), format!("部屋(Node)の返事の形が違う: {e}"), None))
}

impl Shell {
    // 一つの要求を Node へ。終わるまでのあいだ、keepalive ごとに progress を送る。
    async fn forward(&self, ctx: &RequestContext<RoleServer>, method: &str, params: Value) -> Result<Value, ErrorData> {
        let who = caller(ctx)?;
        let call = self.backend.rpc(&who.account, method, params);
        tokio::pin!(call);
        let Some(token) = ctx.meta.get_progress_token() else {
            return call.await;
        };
        let mut ticks = 0u32;
        loop {
            tokio::select! {
                done = &mut call => return done,
                _ = ctx.ct.cancelled() => return Err(ErrorData::new(ErrorCode(-32800), "呼び手が取りやめた", None)),
                _ = tokio::time::sleep(self.keepalive) => {
                    ticks += 1;
                    let note = ProgressNotificationParam::new(token.clone(), f64::from(ticks))
                        .with_message(format!("待っています({} 秒)", self.keepalive.as_secs() * u64::from(ticks)));
                    let _ = ctx.peer.notify_progress(note).await;
                }
            }
        }
    }
}

impl ServerHandler for Shell {
    fn get_info(&self) -> ServerConfig {
        let info = InitializeResult::new(ServerCapabilities::builder().enable_tools().build());
        match self.instructions.as_ref() {
            Some(text) => info.with_instructions(text.clone()),
            None => info,
        }
    }

    async fn list_tools(
        &self,
        request: Option<PaginatedRequestParams>,
        ctx: RequestContext<RoleServer>,
    ) -> Result<ListToolsResult, ErrorData> {
        let params = serde_json::to_value(request).unwrap_or(Value::Null);
        let params = if params.is_null() { Value::Object(Default::default()) } else { params };
        let mut list: ListToolsResult = decode(self.forward(&ctx, "tools/list", params).await?)?;
        if self.eval.is_some() {
            let schema = serde_json::json!({
                "type": "object",
                "properties": { "code": { "type": "string", "maxLength": 65536, "description": "Rhombus の本文。最大 64KiB。" } },
                "required": ["code"],
            });
            let serde_json::Value::Object(schema) = schema else { unreachable!() };
            list.tools.push(rmcp::model::Tool::new("rhombus_eval", eval::DESCRIPTION, Arc::new(schema)));
        }
        Ok(list)
    }

    async fn call_tool(
        &self,
        request: CallToolRequestParams,
        ctx: RequestContext<RoleServer>,
    ) -> Result<CallToolResponse, ErrorData> {
        if request.name == "rhombus_eval" {
            if let Some(ev) = &self.eval {
                let code = request.arguments.as_ref().and_then(|a| a.get("code")).and_then(Value::as_str).unwrap_or("");
                if code.is_empty() || code.len() > 64 * 1024 {
                    return Err(ErrorData::new(ErrorCode(-32602), "code は 1 文字以上、64KiB まで", None));
                }
                return Ok(ev.run(&caller(&ctx)?.account, code).await.into());
            }
        }
        let params = serde_json::to_value(&request)
            .map_err(|e| ErrorData::new(ErrorCode(-32602), format!("引数が読めない: {e}"), None))?;
        let result: CallToolResult = decode(self.forward(&ctx, "tools/call", params).await?)?;
        Ok(result.into())
    }
}
