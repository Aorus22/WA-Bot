use serde::{Deserialize, Serialize};

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct Contact {
    pub id: String,
    pub name: String,
    pub jid: String,
    #[serde(default)]
    pub avatar: String,
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct StickerFavorite {
    pub id: String,
    pub media_url: String,
    #[serde(default)]
    pub is_animated: bool,
    /// `wa` for stickers starred in WhatsApp, `custom` for ones added from
    /// this app, `recent` for recently sent ones.
    #[serde(default)]
    pub source: Option<String>,
    /// Attached audio clip URL for sound stickers.
    #[serde(default)]
    pub audio_url: Option<String>,
}
