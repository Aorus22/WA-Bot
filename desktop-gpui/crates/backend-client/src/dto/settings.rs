use std::collections::HashMap;
use serde::{Deserialize, Serialize};

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct SettingsResponse {
    #[serde(default)]
    pub has_gemini_key: Option<bool>,
    #[serde(default)]
    pub has_fish_key: Option<bool>,
    #[serde(default)]
    pub has_ai_key: Option<bool>,
    #[serde(default)]
    pub settings: HashMap<String, String>,
}

impl SettingsResponse {
    pub fn get(&self, key: &str) -> Option<&str> {
        self.settings.get(key).map(|s| s.as_str())
    }

    pub fn ai_server_url(&self) -> &str {
        self.get("ai_server_url").unwrap_or("http://localhost:8981")
    }

    /// "gemini", "openai" or "claude".
    pub fn ai_provider(&self) -> &str {
        match self.get("ai_provider") {
            Some(p @ ("openai" | "claude")) => p,
            _ => "gemini",
        }
    }

    pub fn ai_base_url(&self) -> &str {
        self.get("ai_base_url").unwrap_or("")
    }

    pub fn ai_model(&self) -> &str {
        self.get("ai_model").unwrap_or("")
    }

    pub fn call_tts_provider(&self) -> &str {
        self.get("call_tts_provider").unwrap_or("")
    }

    pub fn call_tts_default_voice(&self) -> &str {
        self.get("call_tts_default_voice").unwrap_or("")
    }

    pub fn call_tts_fish_audio_model(&self) -> &str {
        self.get("call_tts_fish_audio_model").unwrap_or("")
    }

    pub fn call_tts_fish_audio_voice_id(&self) -> &str {
        self.get("call_tts_fish_audio_voice_id").unwrap_or("")
    }

    /// `saved` shows address-book names (or the phone number), `profile` the
    /// name each contact chose for themselves.
    pub fn contact_name_mode(&self) -> &str {
        match self.get("contact_name_mode") {
            Some("saved") => "saved",
            _ => "profile",
        }
    }

    pub fn read_receipts(&self) -> bool {
        self.get("read_receipts").map(|v| v != "false").unwrap_or(true)
    }

    /// Whether Muse shows its custom name and photo (default false; only exact `"true"` turns it on).
    pub fn muse_custom_identity(&self) -> bool {
        self.get("muse_custom_identity") == Some("true")
    }

    /// Whether Muse animates its custom avatar when a video variant is available
    /// (default false; only exact `"true"` turns it on).
    pub fn muse_animate_avatar(&self) -> bool {
        self.get("muse_animate_avatar") == Some("true")
    }
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct AssistantResponse {
    pub answer: String,
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn muse_custom_identity_defaults_off() {
        let unset = SettingsResponse {
            has_gemini_key: None,
            has_fish_key: None,
            has_ai_key: None,
            settings: HashMap::new(),
        };
        assert!(!unset.muse_custom_identity());
        let mut s = HashMap::new();
        s.insert("muse_custom_identity".into(), "1".into());
        assert!(!SettingsResponse { settings: s.clone(), ..unset.clone() }.muse_custom_identity());
        s.insert("muse_custom_identity".into(), "false".into());
        assert!(!SettingsResponse { settings: s.clone(), ..unset.clone() }.muse_custom_identity());
        s.insert("muse_custom_identity".into(), "true".into());
        assert!(SettingsResponse { settings: s, ..unset }.muse_custom_identity());
    }

    #[test]
    fn muse_animate_avatar_defaults_off() {
        let unset = SettingsResponse {
            has_gemini_key: None,
            has_fish_key: None,
            has_ai_key: None,
            settings: HashMap::new(),
        };
        assert!(!unset.muse_animate_avatar());
        let mut s = HashMap::new();
        s.insert("muse_animate_avatar".into(), "1".into());
        assert!(!SettingsResponse { settings: s.clone(), ..unset.clone() }.muse_animate_avatar());
        s.insert("muse_animate_avatar".into(), "false".into());
        assert!(!SettingsResponse { settings: s.clone(), ..unset.clone() }.muse_animate_avatar());
        s.insert("muse_animate_avatar".into(), "true".into());
        assert!(SettingsResponse { settings: s, ..unset }.muse_animate_avatar());
    }
}
