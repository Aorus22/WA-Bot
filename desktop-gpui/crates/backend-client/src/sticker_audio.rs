use serde::Serialize;

use crate::client::HttpClient;
use crate::dto::IdResult;
use crate::error::{ClientError, Result};

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct SendStickerBody<'a> {
    #[serde(rename = "secret")]
    auth_token: String,
    target: &'a str,
    media_url: &'a str,
    is_animated: bool,
    #[serde(skip_serializing_if = "Option::is_none")]
    audio_url: Option<&'a str>,
}

impl HttpClient {
    /// Sends a sticker, optionally including an attached audio clip URL for
    /// WhatsApp sound stickers.
    pub async fn send_sticker_with_audio(
        &self,
        target: &str,
        media_url: &str,
        is_animated: bool,
        audio_url: Option<&str>,
    ) -> Result<IdResult> {
        let audio = audio_url.filter(|s| !s.is_empty());
        if audio.is_none() {
            return self.send_sticker(target, media_url, is_animated).await;
        }
        let body = SendStickerBody {
            auth_token: std::env::var("API_SECRET").unwrap_or_else(|_| "default-secret".to_string()),
            target,
            media_url,
            is_animated,
            audio_url: audio,
        };
        let resp = self
            .client()
            .post(format!("{}/send-sticker", self.base_url()))
            .json(&body)
            .send()
            .await?;
        let status = resp.status();
        let text = resp.text().await.unwrap_or_default();
        if !status.is_success() {
            return Err(ClientError::Api {
                status,
                message: text,
            });
        }
        Ok(serde_json::from_str(&text)?)
    }
}
