use serde::{Deserialize, Serialize};

use super::chat::list_or_null;

/// A person with the name this account knows them by.
#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct NamedMember {
    pub jid: String,
    #[serde(default)]
    pub name: String,
}

#[derive(Debug, Clone, Default, Serialize, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct CommunityGroup {
    pub jid: String,
    #[serde(default)]
    pub name: String,
    #[serde(default)]
    pub is_announcement: bool,
    #[serde(default)]
    pub joined: bool,
    #[serde(default)]
    pub read_only: bool,
    #[serde(default)]
    pub participant_count: usize,
}

#[derive(Debug, Clone, Default, Serialize, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct Community {
    pub jid: String,
    #[serde(default)]
    pub name: String,
    #[serde(default)]
    pub description: String,
    #[serde(default)]
    pub avatar: String,
    #[serde(default)]
    pub own_role: String,
    #[serde(default)]
    pub announcement_jid: String,
    #[serde(default, deserialize_with = "list_or_null")]
    pub groups: Vec<CommunityGroup>,
}

impl Community {
    pub fn is_admin(&self) -> bool {
        matches!(self.own_role.as_str(), "admin" | "superadmin")
    }
}

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct CreateCommunityResult {
    pub community: Option<Community>,
    /// Groups that could not be linked; the community itself exists.
    #[serde(default, deserialize_with = "list_or_null")]
    pub warnings: Vec<String>,
}
