use serde_json::json;

use crate::client::HttpClient;
use crate::dto::OptIdResult;
use crate::error::{ClientError, Result};

pub(crate) fn urlencoding(s: &str) -> String {
    let mut encoded = String::new();
    for b in s.bytes() {
        if b.is_ascii_alphanumeric() || b == b'-' || b == b'_' || b == b'.' || b == b'~' {
            encoded.push(b as char);
        } else {
            encoded.push_str(&format!("%{:02X}", b));
        }
    }
    encoded
}

impl HttpClient {
    async fn post_interactive(
        &self,
        chat_id: &str,
        endpoint: &str,
        payload: serde_json::Value,
    ) -> Result<OptIdResult> {
        let resp = self
            .client()
            .post(format!(
                "{}/chats/{}/{}",
                self.base_url(),
                urlencoding(chat_id),
                endpoint
            ))
            .json(&payload)
            .send()
            .await?;
        let status = resp.status();
        if !status.is_success() {
            let message = resp.text().await.unwrap_or_default();
            return Err(ClientError::Api { status, message });
        }
        Ok(resp.json::<OptIdResult>().await?)
    }

    pub async fn send_buttons(
        &self,
        chat_id: &str,
        body: &str,
        footer: Option<&str>,
        buttons: &[serde_json::Value],
    ) -> Result<OptIdResult> {
        let mut payload = json!({
            "body": body,
            "buttons": buttons,
        });
        if let Some(f) = footer.filter(|s| !s.trim().is_empty()) {
            payload["footer"] = json!(f);
        }
        self.post_interactive(chat_id, "buttons", payload).await
    }

    pub async fn send_cta_url(
        &self,
        chat_id: &str,
        body: &str,
        display_text: &str,
        url: &str,
        footer: Option<&str>,
    ) -> Result<OptIdResult> {
        let mut payload = json!({
            "body": body,
            "text": display_text,
            "url": url,
        });
        if let Some(f) = footer.filter(|s| !s.trim().is_empty()) {
            payload["footer"] = json!(f);
        }
        self.post_interactive(chat_id, "cta-url", payload).await
    }

    pub async fn send_cta_copy(
        &self,
        chat_id: &str,
        body: &str,
        display_text: &str,
        copy_code: &str,
        footer: Option<&str>,
    ) -> Result<OptIdResult> {
        let mut payload = json!({
            "body": body,
            "text": display_text,
            "copyCode": copy_code,
        });
        if let Some(f) = footer.filter(|s| !s.trim().is_empty()) {
            payload["footer"] = json!(f);
        }
        self.post_interactive(chat_id, "cta-copy", payload).await
    }

    pub async fn send_cta(
        &self,
        chat_id: &str,
        body: &str,
        footer: Option<&str>,
        buttons: &[serde_json::Value],
    ) -> Result<OptIdResult> {
        let mut payload = json!({
            "body": body,
            "buttons": buttons,
        });
        if let Some(f) = footer.filter(|s| !s.trim().is_empty()) {
            payload["footer"] = json!(f);
        }
        self.post_interactive(chat_id, "cta", payload).await
    }

    pub async fn send_list(
        &self,
        chat_id: &str,
        title: Option<&str>,
        body: &str,
        footer: Option<&str>,
        button_text: &str,
        sections: &[serde_json::Value],
    ) -> Result<OptIdResult> {
        let mut payload = json!({
            "body": body,
            "buttonText": button_text,
            "sections": sections,
        });
        if let Some(t) = title.filter(|s| !s.trim().is_empty()) {
            payload["title"] = json!(t);
        }
        if let Some(f) = footer.filter(|s| !s.trim().is_empty()) {
            payload["footer"] = json!(f);
        }
        self.post_interactive(chat_id, "list", payload).await
    }

    pub async fn send_carousel(
        &self,
        chat_id: &str,
        body: &str,
        footer: Option<&str>,
        cards: &[serde_json::Value],
    ) -> Result<OptIdResult> {
        let mut payload = json!({
            "body": body,
            "cards": cards,
        });
        if let Some(f) = footer.filter(|s| !s.trim().is_empty()) {
            payload["footer"] = json!(f);
        }
        self.post_interactive(chat_id, "carousel", payload).await
    }
}
