pub mod client;
pub mod dto;
pub mod error;
#[cfg(target_arch = "wasm32")]
pub mod http_shim;
mod interactive;
#[cfg(not(target_arch = "wasm32"))]
pub mod multipart;
#[cfg(target_arch = "wasm32")]
pub mod multipart {
    use crate::client::HttpClient;
    use crate::dto::{GroupCache, IdResult, OptIdResult};
    use crate::error::{ClientError, Result};

    #[derive(Debug, Clone, Default)]
    pub struct SendMediaOptions {
        pub ptt: Option<bool>,
        pub seconds: Option<f64>,
        pub waveform: Option<String>,
        pub view_once: Option<bool>,
        pub secret: Option<String>,
    }

    pub struct SendMediaBuilder;

    impl SendMediaBuilder {
        pub fn new(
            _target: impl Into<String>,
            _media_type: impl Into<String>,
            _file_bytes: Vec<u8>,
            _file_name: impl Into<String>,
        ) -> Self {
            Self
        }
        pub fn caption(self, _caption: impl Into<String>) -> Self { self }
        pub fn mime_type(self, _mime: impl Into<String>) -> Self { self }
        pub fn mentions(self, _mentions: Vec<String>) -> Self { self }
        pub fn options(self, _options: SendMediaOptions) -> Self { self }
        pub fn ptt(self, _ptt: bool) -> Self { self }
        pub fn seconds(self, _seconds: f64) -> Self { self }
        pub fn waveform(self, _waveform: impl Into<String>) -> Self { self }
        pub fn view_once(self, _view_once: bool) -> Self { self }
    }

    impl HttpClient {
        pub async fn send_media(&self, _builder: SendMediaBuilder) -> Result<IdResult> {
            Err(ClientError::Custom("Media upload is not yet enabled in the WASM build".into()))
        }
        pub async fn send_audio(
            &self,
            _target: &str,
            _file_bytes: Vec<u8>,
            _file_name: &str,
            _ptt: bool,
            _seconds: Option<f64>,
            _waveform: Option<String>,
        ) -> Result<IdResult> {
            Err(ClientError::Custom("Audio upload is not yet enabled in the WASM build".into()))
        }
        pub async fn set_group_photo(
            &self,
            _group_id: &str,
            _image_bytes: Vec<u8>,
            _file_name: &str,
        ) -> Result<GroupCache> {
            Err(ClientError::Custom("Photo upload is not yet enabled in the WASM build".into()))
        }
        pub async fn post_status_media(
            &self,
            _media_type: &str,
            _file_bytes: Vec<u8>,
            _file_name: &str,
            _caption: Option<&str>,
        ) -> Result<IdResult> {
            Err(ClientError::Custom("Status media upload is not yet enabled in the WASM build".into()))
        }
        pub async fn send_album(
            &self,
            _chat_id: &str,
            _files: Vec<(String, Vec<u8>, Option<String>)>,
            _caption: Option<&str>,
            _mentions: &[String],
        ) -> Result<OptIdResult> {
            Err(ClientError::Custom("Album upload is not yet enabled in the WASM build".into()))
        }
    }
}
mod sticker_audio;
pub mod ws;

pub use client::HttpClient;
pub use dto::*;
pub use error::{ClientError, Result};
pub use multipart::{SendMediaBuilder, SendMediaOptions};
pub use ws::{WsClient, WsEvent, WsMessage};
