//! Bridge GPUI's asset requests to the application's Tokio runtime.
use futures_util::{future::BoxFuture, AsyncReadExt};
use http_client::{
    http::HeaderValue, AsyncBody, HttpClient, RedirectPolicy, Request, RequestTimeout, Response,
    Url,
};
use std::time::Duration;
use reqwest::{redirect::Policy, Client};
use wabot_app::runtime;

pub struct AssetClient {
    agent: HeaderValue,
    direct: Client,
    redirects: Client,
}

impl AssetClient {
    pub fn new() -> anyhow::Result<Self> {
        Ok(Self {
            agent: HeaderValue::from_static("wabot/1.0"),
            direct: Client::builder()
                .connect_timeout(Duration::from_secs(5))
                .timeout(Duration::from_secs(30))
                .redirect(Policy::none())
                .build()?,
            redirects: Client::builder()
                .connect_timeout(Duration::from_secs(5))
                .timeout(Duration::from_secs(30))
                .build()?,
        })
    }
}

impl HttpClient for AssetClient {
    fn user_agent(&self) -> Option<&HeaderValue> {
        Some(&self.agent)
    }
    fn proxy(&self) -> Option<&Url> {
        None
    }

    fn send(
        &self,
        req: Request<AsyncBody>,
    ) -> BoxFuture<'static, anyhow::Result<Response<AsyncBody>>> {
        let (parts, mut body) = req.into_parts();
        let agent = self.agent.clone();
        let client = match parts.extensions.get::<RedirectPolicy>() {
            Some(RedirectPolicy::FollowAll) => Ok(self.redirects.clone()),
            Some(RedirectPolicy::FollowLimit(n)) => Client::builder()
                .connect_timeout(Duration::from_secs(5))
                .timeout(Duration::from_secs(30))
                .redirect(Policy::limited(*n as usize))
                .build(),
            _ => Ok(self.direct.clone()),
        };
        Box::pin(async move {
            let client = client?;
            let mut bytes = Vec::new();
            body.read_to_end(&mut bytes).await?;
            runtime::spawn(async move {
                    let mut request = client
                        .request(parts.method, parts.uri.to_string())
                        .header(reqwest::header::USER_AGENT, agent)
                        .headers(parts.headers);
                    if !bytes.is_empty() {
                        request = request.body(bytes);
                    }
                    if let Some(timeout) = parts.extensions.get::<RequestTimeout>() {
                        request = request.timeout(timeout.0);
                    }
                    let response = request.send().await?;
                    let mut result = Response::builder()
                        .status(response.status())
                        .version(response.version());
                    *result.headers_mut().unwrap() = response.headers().clone();
                    Ok::<_, anyhow::Error>(result.body(AsyncBody::from(response.bytes().await?))?)
                })
                .await?
        })
    }
}
