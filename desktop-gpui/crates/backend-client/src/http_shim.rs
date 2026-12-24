//! Minimal `reqwest`-compatible HTTP shim backed by `window.fetch` on `wasm32`.
//!
//! Keeps all 120 REST endpoints in `client.rs` (plus `interactive.rs` and
//! `sticker_audio.rs`) compiled identically on desktop and browser with zero
//! endpoint duplication.

use serde::de::DeserializeOwned;
use serde::Serialize;
use wasm_bindgen::JsCast;
use wasm_bindgen_futures::JsFuture;

use crate::error::{ClientError, Result};

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct StatusCode(pub u16);

impl StatusCode {
    pub const NO_CONTENT: Self = Self(204);
    pub const NOT_FOUND: Self = Self(404);
    pub const CONFLICT: Self = Self(409);

    pub fn is_success(self) -> bool {
        (200..300).contains(&self.0)
    }

    pub fn as_u16(self) -> u16 {
        self.0
    }
}

impl std::fmt::Display for StatusCode {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        write!(f, "{}", self.0)
    }
}

#[derive(Debug, Clone, Default)]
pub struct ClientBuilder;

impl ClientBuilder {
    pub fn build(self) -> Result<Client> {
        Ok(Client)
    }
}

#[derive(Debug, Clone, Default)]
pub struct Client;

impl Client {
    pub fn builder() -> ClientBuilder {
        ClientBuilder
    }

    pub fn get(&self, url: impl Into<String>) -> RequestBuilder {
        RequestBuilder::new("GET", url.into())
    }

    pub fn post(&self, url: impl Into<String>) -> RequestBuilder {
        RequestBuilder::new("POST", url.into())
    }

    pub fn put(&self, url: impl Into<String>) -> RequestBuilder {
        RequestBuilder::new("PUT", url.into())
    }

    pub fn patch(&self, url: impl Into<String>) -> RequestBuilder {
        RequestBuilder::new("PATCH", url.into())
    }

    pub fn delete(&self, url: impl Into<String>) -> RequestBuilder {
        RequestBuilder::new("DELETE", url.into())
    }
}

pub struct RequestBuilder {
    method: &'static str,
    url: String,
    json_body: Option<Result<String>>,
}

impl RequestBuilder {
    fn new(method: &'static str, url: String) -> Self {
        Self {
            method,
            url,
            json_body: None,
        }
    }

    pub fn json<T: Serialize + ?Sized>(mut self, value: &T) -> Self {
        self.json_body = Some(serde_json::to_string(value).map_err(ClientError::Json));
        self
    }

    pub fn query<K: AsRef<str>, V: AsRef<str>>(mut self, pairs: &[(K, V)]) -> Self {
        if pairs.is_empty() {
            return self;
        }
        let sep = if self.url.contains('?') { '&' } else { '?' };
        let encoded: Vec<String> = pairs
            .iter()
            .map(|(k, v)| {
                format!(
                    "{}={}",
                    js_sys::encode_uri_component(k.as_ref()),
                    js_sys::encode_uri_component(v.as_ref())
                )
            })
            .collect();
        self.url = format!("{}{sep}{}", self.url, encoded.join("&"));
        self
    }

    pub async fn send(self) -> Result<Response> {
        let window = web_sys::window()
            .ok_or_else(|| ClientError::Http("browser window unavailable".into()))?;
        let init = web_sys::RequestInit::new();
        init.set_method(self.method);
        if let Some(body_res) = self.json_body {
            let body = body_res?;
            let headers = web_sys::Headers::new()
                .map_err(|e| ClientError::Http(format!("{e:?}")))?;
            headers
                .set("Content-Type", "application/json")
                .map_err(|e| ClientError::Http(format!("{e:?}")))?;
            init.set_headers(&headers);
            init.set_body(&wasm_bindgen::JsValue::from_str(&body));
        }
        let resp = JsFuture::from(window.fetch_with_str_and_init(&self.url, &init))
            .await
            .map_err(|e| ClientError::Http(format!("{e:?}")))?
            .dyn_into::<web_sys::Response>()
            .map_err(|_| ClientError::Http("unexpected fetch response".into()))?;
        Ok(Response(resp))
    }
}

pub struct Response(web_sys::Response);

impl Response {
    pub fn status(&self) -> StatusCode {
        StatusCode(self.0.status())
    }

    pub async fn text(self) -> Result<String> {
        let val = JsFuture::from(
            self.0
                .text()
                .map_err(|e| ClientError::Http(format!("{e:?}")))?,
        )
        .await
        .map_err(|e| ClientError::Http(format!("{e:?}")))?;
        Ok(val.as_string().unwrap_or_default())
    }

    pub async fn bytes(self) -> Result<Vec<u8>> {
        let buf = JsFuture::from(
            self.0
                .array_buffer()
                .map_err(|e| ClientError::Http(format!("{e:?}")))?,
        )
        .await
        .map_err(|e| ClientError::Http(format!("{e:?}")))?;
        Ok(js_sys::Uint8Array::new(&buf).to_vec())
    }

    pub async fn json<T: DeserializeOwned>(self) -> Result<T> {
        let text = self.text().await?;
        Ok(serde_json::from_str(&text)?)
    }
}
