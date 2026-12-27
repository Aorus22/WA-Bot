//! Mentions in message text. Shared by the chat bubbles, the chat list preview
//! and OS notifications, so a mention reads the same everywhere.

use std::ops::Range;

use wabot_backend_client::dto::{GroupCache, Message};

/// A mention inside rendered message text: where it sits and who it points at.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct MentionSpan {
    pub range: Range<usize>,
    pub jid: String,
}

/// Label for a mention whose name nobody knows yet.
const UNKNOWN_MENTION: &str = "Unknown";

/// Rewrites `@<id>` tokens to the contact's name and returns the byte ranges of
/// every mention in the rewritten text, so callers can colour them.
pub fn render_message_mentions_with_spans(
    content: &str,
    message: &Message,
    group: Option<&GroupCache>,
) -> (String, Vec<MentionSpan>) {
    let Some(extra) = message.extra.as_ref() else { return (content.to_string(), Vec::new()) };
    let mut names = std::collections::HashMap::new();
    let mut mentioned = std::collections::HashMap::new();
    for jid in &extra.mentions {
        let id = jid.split('@').next().unwrap_or(jid);
        mentioned.insert(id, extra.mention_chats.get(jid).unwrap_or(jid).as_str());
        let label = extra.mention_names.get(jid).map(String::as_str)
            .filter(|name| !name.trim().is_empty())
            .or_else(|| group.and_then(|group| {
                group.participants.iter().find(|member| member.jid == *jid)
                    .and_then(|member| member.name.as_deref()).filter(|name| !name.trim().is_empty())
            }));
        if let Some(label) = label {
            names.insert(id, label);
        }
    }
    // Match complete IDs so @123 cannot rewrite the prefix of @12345.
    let mut parts = content.split('@');
    let mut rendered = parts.next().unwrap_or_default().to_owned();
    let mut spans = Vec::new();
    for part in parts {
        let end = part.find(|c: char| !c.is_ascii_digit()).unwrap_or(part.len());
        let number = &part[..end];
        let start = rendered.len();
        rendered.push('@');
        // A mentioned person without a known name is "Unknown", never a raw LID.
        let fallback = if mentioned.contains_key(number) { UNKNOWN_MENTION } else { number };
        rendered.push_str(names.get(number).copied().unwrap_or(fallback));
        if let Some(jid) = mentioned.get(number) {
            spans.push(MentionSpan { range: start..rendered.len(), jid: (*jid).to_string() });
        }
        rendered.push_str(&part[end..]);
    }
    (rendered, spans)
}

#[cfg(test)]
mod tests {
    use super::*;

    fn render_message_mentions(content: &str, message: &Message, group: Option<&GroupCache>) -> String {
        render_message_mentions_with_spans(content, message, group).0
    }

    fn message(mentions: serde_json::Value, names: serde_json::Value) -> Message {
        serde_json::from_value(serde_json::json!({
            "id": "m1", "chatId": "123@g.us", "extra": {"mentions": mentions, "mentionNames": names}
        })).unwrap()
    }

    #[test]
    fn lid_mentions_show_names_before_group_info_has_loaded() {
        let m = message(serde_json::json!(["242622887161958@lid"]), serde_json::json!({"242622887161958@lid": "Nama kontak"}));
        assert_eq!(render_message_mentions("halo @242622887161958!", &m, None), "halo @Nama kontak!");
    }

    #[test]
    fn mention_replacement_matches_whole_ids_and_preserves_other_text() {
        let m = message(serde_json::json!(["123@lid"]), serde_json::json!({"123@lid": "Zoë Putri"}));
        assert_eq!(render_message_mentions("@123, @12345\n@123 🙂", &m, None), "@Zoë Putri, @12345\n@Zoë Putri 🙂");
    }

    #[test]
    fn mention_spans_cover_the_rendered_names_only() {
        let m = message(serde_json::json!(["123@lid"]), serde_json::json!({"123@lid": "Zoë"}));
        let (text, spans) = render_message_mentions_with_spans("hi @123 and @456", &m, None);
        assert_eq!(text, "hi @Zoë and @456");
        assert_eq!(spans.iter().map(|m| &text[m.range.clone()]).collect::<Vec<_>>(), ["@Zoë"]);
        assert_eq!(spans[0].jid, "123@lid");
    }

    #[test]
    fn unresolved_mentions_read_unknown_and_plain_at_text_is_kept() {
        let m = message(serde_json::json!(["123@lid"]), serde_json::json!({}));
        assert_eq!(render_message_mentions("halo @123 dan @456", &m, None), "halo @Unknown dan @456");
        let plain = message(serde_json::json!([]), serde_json::json!({"123@lid": "Nama"}));
        assert_eq!(render_message_mentions("@123", &plain, None), "@123");
    }

    #[test]
    fn older_messages_can_resolve_names_from_the_group_cache() {
        let m = message(serde_json::json!(["123@s.whatsapp.net"]), serde_json::json!({}));
        let group: GroupCache = serde_json::from_value(serde_json::json!({
            "jid": "123@g.us", "name": "Test group", "participants": [{"jid": "123@s.whatsapp.net", "name": "Nama anggota"}]
        })).unwrap();
        assert_eq!(render_message_mentions("@123", &m, Some(&group)), "@Nama anggota");
    }
}
