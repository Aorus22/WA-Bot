use serde::{Deserialize, Serialize};

pub const DENY_ONLY_NOTE: &str =
    "This request can't be approved here because some details can't be shown. Open WhatsApp on your phone to approve it.";

pub const NO_OPTIONS_NOTE: &str =
    "Open WhatsApp on your phone to answer this request.";

/// In-memory Muse human-in-the-loop approval record from `GET /api/approvals`
/// and the `bot_approval` WebSocket event.
#[derive(Debug, Clone, Default, Serialize, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct BotApproval {
    #[serde(default)]
    pub approval_id: String,
    #[serde(default)]
    pub chat_id: String,
    #[serde(default)]
    pub thread_id: String,
    #[serde(default)]
    pub state: String,
    #[serde(default)]
    pub decision: String,
    #[serde(default)]
    pub outcome_label: String,
    #[serde(default)]
    pub error: String,
    #[serde(default)]
    pub is_exclusive: bool,
    #[serde(default)]
    pub requested_at_ms: i64,
    #[serde(default)]
    pub expires_at_ms: i64,
    #[serde(default)]
    pub editable_message_available: bool,
    #[serde(default)]
    pub message_revision: i32,
    #[serde(default)]
    pub payload_type: String,
    #[serde(default)]
    pub presentation_kind: String,
    #[serde(default)]
    pub title: String,
    #[serde(default)]
    pub question: String,
    #[serde(default)]
    pub purpose_summary: String,
    #[serde(default)]
    pub summary_title: String,
    #[serde(default)]
    pub review_text: String,
    #[serde(default)]
    pub permission_caption: String,
    #[serde(default)]
    pub attention_label: String,
    #[serde(default)]
    pub attention_mode: String,
    #[serde(default)]
    pub rich_explanation: String,
    #[serde(default)]
    pub scope_summary: String,
    #[serde(default)]
    pub footer: String,
    #[serde(default)]
    pub icon_key: String,
    #[serde(default)]
    pub host: String,
    #[serde(default)]
    pub method: String,
    #[serde(default)]
    pub policy_subject: String,
    #[serde(default)]
    pub payload_preview: String,
    #[serde(default)]
    pub detail_rows: Vec<ApprovalRow>,
    #[serde(default)]
    pub preview_blocks: Vec<ApprovalPreviewBlock>,
    #[serde(default)]
    pub options: Vec<ApprovalOption>,
    #[serde(default)]
    pub deny_only: bool,
    #[serde(default)]
    pub deny_only_reason: String,
}

#[derive(Debug, Clone, Default, Serialize, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct ApprovalOption {
    #[serde(default)]
    pub kind: String,
    #[serde(default)]
    pub label_text: String,
    #[serde(default)]
    pub always_scope: String,
}

#[derive(Debug, Clone, Default, Serialize, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct ApprovalRow {
    #[serde(default)]
    pub label: String,
    #[serde(default)]
    pub value: String,
}

#[derive(Debug, Clone, Default, Serialize, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct ApprovalPreviewBlock {
    #[serde(rename = "type", default)]
    pub block_type: String,
    #[serde(default)]
    pub label: String,
    #[serde(default)]
    pub text: String,
    #[serde(default)]
    pub rows: Vec<ApprovalRow>,
    #[serde(default)]
    pub items: Vec<String>,
    #[serde(default)]
    pub links: Vec<ApprovalLink>,
    #[serde(default)]
    pub attachments: Vec<ApprovalAttachment>,
}

#[derive(Debug, Clone, Default, Serialize, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct ApprovalLink {
    #[serde(default)]
    pub label: String,
    #[serde(default)]
    pub url: String,
}

#[derive(Debug, Clone, Default, Serialize, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct ApprovalAttachment {
    #[serde(default)]
    pub kind: String,
    #[serde(default)]
    pub file_name: String,
    #[serde(default)]
    pub size_bytes: i64,
}

#[derive(Debug, Clone, Default, Serialize, Deserialize, PartialEq)]
#[serde(rename_all = "camelCase")]
pub struct ApprovalDecisionRequest {
    pub decision: String,
    #[serde(skip_serializing_if = "String::is_empty")]
    pub always_scope: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub message_revision: Option<i32>,
}

pub fn replace_assistant(text: &str, assistant_name: &str) -> String {
    let name = if assistant_name.trim().is_empty() {
        "Muse"
    } else {
        assistant_name.trim()
    };
    text.replace("{assistant}", name)
}

pub fn is_allow_kind(kind: &str) -> bool {
    kind.starts_with("allow_") || kind == "auto_allow"
}

pub fn is_deny_kind(kind: &str) -> bool {
    kind.starts_with("deny")
}

impl BotApproval {
    pub fn display_title(&self, assistant_name: &str) -> String {
        let raw = if !self.title.trim().is_empty() {
            self.title.as_str()
        } else if !self.question.trim().is_empty() {
            self.question.as_str()
        } else if self.payload_type == "device" {
            "Allow {assistant} to use your device?"
        } else {
            "Approval required"
        };
        replace_assistant(raw, assistant_name)
    }

    /// Returns `permission_question.text` when both `card_title` and
    /// `permission_question.text` are present and differ, so neither is hidden.
    pub fn secondary_question(&self, assistant_name: &str) -> Option<String> {
        let t = self.title.trim();
        let q = self.question.trim();
        if !t.is_empty() && !q.is_empty() && t != q {
            Some(replace_assistant(q, assistant_name))
        } else {
            None
        }
    }

    /// Order: one-time allow, other allows, neutral/unknown kinds, then denies.
    pub fn sorted_options(&self) -> Vec<&ApprovalOption> {
        let mut allow_once = Vec::new();
        let mut allow_other = Vec::new();
        let mut neutral = Vec::new();
        let mut denies = Vec::new();
        for opt in &self.options {
            if opt.kind == "allow_once" {
                allow_once.push(opt);
            } else if is_allow_kind(&opt.kind) {
                allow_other.push(opt);
            } else if is_deny_kind(&opt.kind) {
                denies.push(opt);
            } else {
                neutral.push(opt);
            }
        }
        allow_once.extend(allow_other);
        allow_once.extend(neutral);
        allow_once.extend(denies);
        allow_once
    }

    /// Fingerprint of ALL shown approval content (excluding `state`, `error`,
    /// `decision`, and `outcome_label`) used for the 500 ms accidental-click guard.
    pub fn guard_key(&self) -> String {
        #[derive(Serialize)]
        struct GuardSnapshot<'a> {
            approval_id: &'a str,
            message_revision: i32,
            editable_message_available: bool,
            payload_type: &'a str,
            presentation_kind: &'a str,
            title: &'a str,
            question: &'a str,
            purpose_summary: &'a str,
            summary_title: &'a str,
            review_text: &'a str,
            permission_caption: &'a str,
            attention_label: &'a str,
            rich_explanation: &'a str,
            scope_summary: &'a str,
            footer: &'a str,
            host: &'a str,
            method: &'a str,
            policy_subject: &'a str,
            payload_preview: &'a str,
            expires_at_ms: i64,
            deny_only: bool,
            detail_rows: &'a [ApprovalRow],
            preview_blocks: &'a [ApprovalPreviewBlock],
            options: &'a [ApprovalOption],
        }
        serde_json::to_string(&GuardSnapshot {
            approval_id: &self.approval_id,
            message_revision: self.message_revision,
            editable_message_available: self.editable_message_available,
            payload_type: &self.payload_type,
            presentation_kind: &self.presentation_kind,
            title: &self.title,
            question: &self.question,
            purpose_summary: &self.purpose_summary,
            summary_title: &self.summary_title,
            review_text: &self.review_text,
            permission_caption: &self.permission_caption,
            attention_label: &self.attention_label,
            rich_explanation: &self.rich_explanation,
            scope_summary: &self.scope_summary,
            footer: &self.footer,
            host: &self.host,
            method: &self.method,
            policy_subject: &self.policy_subject,
            payload_preview: &self.payload_preview,
            expires_at_ms: self.expires_at_ms,
            deny_only: self.deny_only,
            detail_rows: &self.detail_rows,
            preview_blocks: &self.preview_blocks,
            options: &self.options,
        })
        .unwrap_or_else(|_| format!("{}:{}", self.approval_id, self.message_revision))
    }

    pub fn buttons_enabled(&self) -> bool {
        self.state == "pending" && !self.options.is_empty()
    }

    pub fn status_note(&self) -> Option<String> {
        match self.state.as_str() {
            "sending" => Some("Sending...".to_string()),
            "sent" => Some("Sent — waiting for confirmation".to_string()),
            "expired" => Some("Expired".to_string()),
            "settled" => {
                if !self.outcome_label.trim().is_empty() {
                    Some(self.outcome_label.clone())
                } else {
                    Some("Answered on another device".to_string())
                }
            }
            "pending" if !self.error.trim().is_empty() => Some(self.error.clone()),
            _ => None,
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn approval_dto_decodes_orders_buttons_and_replaces_assistant() {
        let json = r#"{
            "approvalId": "ap-1",
            "chatId": "muse@bot",
            "state": "pending",
            "payloadType": "device",
            "messageRevision": 2,
            "options": [
                {"kind": "deny", "labelText": "Deny"},
                {"kind": "ask_later", "labelText": "Ask later"},
                {"kind": "allow_always", "labelText": "Always allow", "alwaysScope": "host"},
                {"kind": "allow_once", "labelText": "Allow once"}
            ]
        }"#;
        let a: BotApproval = serde_json::from_str(json).unwrap();
        assert_eq!(a.display_title("Nova"), "Allow Nova to use your device?");
        assert_eq!(a.display_title(""), "Allow Muse to use your device?");
        let ordered: Vec<&str> = a.sorted_options().iter().map(|o| o.kind.as_str()).collect();
        assert_eq!(ordered, vec!["allow_once", "allow_always", "ask_later", "deny"]);

        let k1 = a.guard_key();
        let mut b = a.clone();
        b.message_revision = 3;
        assert_ne!(k1, b.guard_key());
        assert!(a.buttons_enabled());
        b.state = "sending".into();
        assert!(!b.buttons_enabled());
        assert_eq!(b.status_note().as_deref(), Some("Sending..."));
        b.state = "settled".into();
        b.outcome_label = "Denied".into();
        assert_eq!(b.status_note().as_deref(), Some("Denied"));

        // Changing state or error must NOT alter guard_key.
        let mut same_content = a.clone();
        same_content.state = "sending".into();
        same_content.error = "Temporary error".into();
        assert_eq!(a.guard_key(), same_content.guard_key());

        // Changing row or preview block text with the same count MUST alter guard_key.
        let mut row_a = a.clone();
        row_a.detail_rows = vec![ApprovalRow { label: "Host".into(), value: "a.example".into() }];
        let mut row_b = row_a.clone();
        row_b.detail_rows[0].value = "b.example".into();
        assert_ne!(row_a.guard_key(), row_b.guard_key());

        let mut blk_a = a.clone();
        blk_a.preview_blocks = vec![ApprovalPreviewBlock { block_type: "text".into(), text: "one".into(), ..Default::default() }];
        let mut blk_b = blk_a.clone();
        blk_b.preview_blocks[0].text = "two".into();
        assert_ne!(blk_a.guard_key(), blk_b.guard_key());

        // Distinct card_title and permission_question.text must both be surfaced.
        let mut both = a.clone();
        both.title = "Confirm action".into();
        both.question = "Allow {assistant} to run this?".into();
        assert_eq!(both.secondary_question("Nova").as_deref(), Some("Allow Nova to run this?"));
        both.question = "Confirm action".into();
        assert_eq!(both.secondary_question("Nova"), None);
    }
}
