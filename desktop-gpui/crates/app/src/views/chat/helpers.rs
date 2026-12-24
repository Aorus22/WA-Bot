use crate::views::chat::*;
use crate::theme::shape::ShapeExt;
use crate::theme::surface::SurfaceExt;
use std::sync::Arc;

pub(crate) fn prepare_mention_text(text: &str, group: Option<&GroupCache>) -> (String, Vec<String>) {
    let Some(group) = group else { return (text.to_string(), Vec::new()) };
    let mut content = text.to_string();
    let mut mentions = Vec::new();
    let mut participants = group.participants.clone();
    participants.sort_by_key(|participant| std::cmp::Reverse(participant.name.as_deref().unwrap_or("").len()));
    for participant in participants {
        let label = participant.name.as_deref().filter(|name| !name.trim().is_empty())
            .unwrap_or_else(|| participant.jid.split('@').next().unwrap_or(&participant.jid));
        let token = format!("@{label}");
        if content.contains(&token) {
            content = content.replace(&token, &format!("@{}", participant.jid.split('@').next().unwrap_or(&participant.jid)));
            if !mentions.contains(&participant.jid) {
                mentions.push(participant.jid);
            }
        }
    }
    (content, mentions)
}

#[cfg(test)]
pub(crate) fn render_message_mentions(content: &str, message: &Message, group: Option<&GroupCache>) -> String {
    render_message_mentions_with_spans(content, message, group).0
}

/// A mention inside rendered message text: where it sits and who it points at.
#[derive(Clone, Debug, PartialEq, Eq)]
pub(crate) struct MentionSpan {
    pub range: Range<usize>,
    pub jid: String,
}

/// Rewrites `@<id>` tokens to the contact's name and returns the byte ranges of
/// every mention in the rewritten text, so callers can colour them.
/// Label for a mention whose name nobody knows yet.
const UNKNOWN_MENTION: &str = "Unknown";

pub(crate) fn render_message_mentions_with_spans(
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
mod mention_tests {
    use super::*;
    use core::prelude::v1::test;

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


/// Load state of the viewer image.
#[derive(Clone, Copy, PartialEq)]
pub(crate) enum PreviewLoad {
    /// Still downloading / decoding.
    Loading,
    /// Ready, with its natural pixel size.
    Ready(f32, f32),
    Failed,
}

/// Load state (and natural size) of the image at `url`. Uses the same asset
/// cache as the `img` element, so this adds no second download; gpui re-renders
/// the view when the load finishes.
pub(crate) fn preview_load_state(url: &str, window: &mut Window, cx: &mut App) -> PreviewLoad {
    match window.use_asset::<ImageAssetLoader>(&preview_resource(url), cx) {
        None => PreviewLoad::Loading,
        Some(Err(_)) => PreviewLoad::Failed,
        Some(Ok(data)) => {
            let size = data.size(0);
            PreviewLoad::Ready(size.width.0 as f32, size.height.0 as f32)
        }
    }
}

/// The decoded picture at `url`, out of the same asset cache the `img` element
/// fills. `None` while it is still loading, or after a failure.
pub(crate) fn preview_render_image(
    url: &str,
    window: &mut Window,
    cx: &mut App,
) -> Option<Arc<RenderImage>> {
    match window.use_asset::<ImageAssetLoader>(&preview_resource(url), cx) {
        Some(Ok(data)) => Some(data),
        _ => None,
    }
}

/// Where the picture at `url` is read from: a file for the local preview of an
/// attachment that is still uploading, an http(s) URI otherwise.
pub(crate) fn preview_resource(url: &str) -> Resource {
    if url.starts_with("http://") || url.starts_with("https://") {
        Resource::Uri(SharedUri::from(url.to_string()))
    } else {
        Resource::Path(std::path::Path::new(url).into())
    }
}


/// Inset the hover targets so their corners follow the menu outline.
pub(crate) fn menu_surface<T>(width: f32, cx: &Context<T>) -> Div {
    let shape = cx.shape();
    let surface = cx.surface();
    let menu_tokens = cx.design_system().menu;
    v_flex()
        .w(px(width))
        .py_2()
        .when(menu_tokens.compact_padding, |menu| menu.p(px(6.)))
        .rounded(px(shape.radius_menu_surface))
        .bg(surface.menu_surface)
        .border_1()
        .border_color(surface.menu_border)
        .when(menu_tokens.surface_elevation == crate::theme::design_system::SurfaceElevation::Stock, |menu| menu.shadow_xl())
        .when(menu_tokens.surface_elevation == crate::theme::design_system::SurfaceElevation::Soft, |menu| menu.shadow_sm())
        .when_some(menu_tokens.surface_elevation.box_shadows(), |menu, shadows| menu.shadow(shadows))
}

/// Thin rule between groups of rows.
pub(crate) fn menu_separator(color: Hsla) -> Div {
    div().h(px(1.0)).my_2().bg(color.opacity(0.5))
}

/// Hover phase of a menu row: `Idle` until the pointer first enters, so a row
/// that appears under a still pointer does not flash.
#[derive(Clone, Copy, PartialEq)]
pub(crate) enum RowHover {
    Idle,
    Over,
    Left,
}

/// Give a menu row a highlight that fades in when the pointer enters and out
/// when it leaves (gpui's `.hover()` style swaps instantly). Call it before
/// adding the row's content so the highlight sits underneath. `key` must be
/// unique among the rows on screen.
pub(crate) fn with_hover_fade(
    row: Stateful<Div>,
    key: impl Into<SharedString>,
    hover_bg: Hsla,
    radius: Pixels,
    window: &mut Window,
    cx: &mut App,
) -> Stateful<Div> {
    let key: SharedString = key.into();
    let state = window.use_keyed_state(ElementId::from(SharedString::from(format!("{key}-hover"))), cx, |_, _| RowHover::Idle);
    let phase = *state.read(cx);
    let setter = state.clone();
    let clear = hover_bg.opacity(0.0);
    let highlight = div().absolute().top_0().left_0().size_full().rounded(radius);
    let highlight = match phase {
        RowHover::Idle => highlight.into_any_element(),
        RowHover::Over | RowHover::Left => {
            let over = phase == RowHover::Over;
            let (from, to) = if over { (clear, hover_bg) } else { (hover_bg, clear) };
            highlight
                .with_animation(
                    ElementId::from(SharedString::from(format!("{key}-{}", if over { "fade-in" } else { "fade-out" }))),
                    crate::components::motion::enter(crate::components::motion::FAST_MS),
                    move |el, d| el.bg(crate::components::motion::lerp_color(from, to, d)),
                )
                .into_any_element()
        }
    };
    row.relative()
        .on_hover(move |hovered, _, cx| {
            let next = if *hovered { RowHover::Over } else { RowHover::Left };
            setter.update(cx, |phase, cx| {
                if *phase != next {
                    *phase = next;
                    cx.notify();
                }
            });
        })
        .child(highlight)
}

/// One row of a context menu: icon + label, full-width hover highlight. The
/// caller adds the click handler.
pub(crate) fn menu_row(
    window: &mut Window,
    cx: &mut App,
    id: &'static str,
    icon: &'static [u8],
    label: &'static str,
    icon_color: Hsla,
    text_color: Hsla,
    hover_bg: Hsla,
) -> Stateful<Div> {
    let shape = cx.shape();
    let menu_tokens = cx.design_system().menu;
    let radius = px(if shape.styled { shape.radius_menu_item } else { 0. });
    let row = h_flex()
        .id(id)
        .cursor_pointer()
        .items_center()
        .px_5().py_2p5().gap_4()
        .when(shape.styled, |row| {
            row.px_3().py_1p5().rounded(radius).overflow_hidden()
        })
        .when(menu_tokens.compact_rows, |row| {
            row.px(px(10.)).py(px(5.)).min_h(px(30.)).gap(px(10.))
        });
    with_hover_fade(
        row,
        id,
        hover_bg,
        radius,
        window,
        cx,
    )
    .child(svg().data(icon).size(px(menu_tokens.row_icon_size)).text_color(icon_color))
    .child(div().text_sm().text_color(text_color).child(label))
}

/// Conversation sidebar sizing: the desktop opens at 360 like before, and


pub(crate) fn avatar_color_for(id: &str) -> Hsla {
    let mut sum: usize = 0;
    for b in id.bytes() {
        sum = sum.wrapping_add(b as usize);
    }
    let hex = AVATAR_COLORS[sum % AVATAR_COLORS.len()];
    rgb(hex).into()
}

pub(crate) fn urlencode(s: &str) -> String {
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

pub(crate) fn resolve_avatar_url(avatar: &str, chat_id: &str, base_url: &str) -> String {
    let avatar = avatar.trim();
    if !avatar.is_empty() && !avatar.starts_with("data:") {
        if avatar.starts_with("http://") || avatar.starts_with("https://") {
            return avatar.to_string();
        }
        let clean_base = base_url.trim_end_matches('/');
        let clean_avatar = avatar.trim_start_matches('/');
        if clean_avatar.starts_with("api/") {
            let root = clean_base.strip_suffix("/api").unwrap_or(clean_base);
            return format!("{root}/{clean_avatar}");
        }
        return format!("{clean_base}/{clean_avatar}");
    }
    let clean_base = base_url.trim_end_matches('/');
    format!("{clean_base}/avatar/{}", urlencode(chat_id))
}

/// `media_url` prefix marking a file on this machine (the optimistic bubble's picture).
pub(crate) const LOCAL_MEDIA_PREFIX: &str = "file://";

pub(crate) fn resolve_media_url(media_url: &str, base_url: &str) -> String {
    let media_url = media_url.trim();
    if media_url.starts_with("http://") || media_url.starts_with("https://") {
        return media_url.to_string();
    }
    // Local preview of an attachment that is still uploading: a plain file path.
    if let Some(path) = media_url.strip_prefix(LOCAL_MEDIA_PREFIX) {
        return path.to_string();
    }
    let clean_base = base_url.trim_end_matches('/');
    let clean_url = media_url.trim_start_matches('/');
    if clean_url.starts_with("api/") {
        let root = clean_base.strip_suffix("/api").unwrap_or(clean_base);
        format!("{root}/{clean_url}")
    } else {
        format!("{clean_base}/{clean_url}")
    }
}

#[derive(IntoElement)]
struct SharpAvatar {
    avatar_url: String,
    initial: String,
    color: Hsla,
    is_group: bool,
    size_px: f32,
    theme: ActiveTokens,
}

impl RenderOnce for SharpAvatar {
    fn render(self, window: &mut Window, cx: &mut App) -> impl IntoElement {
        if let Some(picture) =
            crate::views::chat::media::thumbnail::avatar_picture(&self.avatar_url, self.size_px, window, cx)
        {
            return img(ImageSource::Render(picture))
                .w(px(self.size_px))
                .h(px(self.size_px))
                .rounded_full()
                .flex_shrink_0()
                .object_fit(ObjectFit::Cover);
        }

        let fallback_init = self.initial.clone();
        let fallback_theme = self.theme;
        let fallback_color = self.color;
        let fallback_group = self.is_group;
        let fallback_size = self.size_px;

        let make_fallback = move || -> AnyElement {
            if fallback_group {
                div()
                    .w(px(fallback_size))
                    .h(px(fallback_size))
                    .rounded_full()
                    .bg(fallback_theme.primary.opacity(0.15))
                    .flex()
                    .items_center()
                    .justify_center()
                    .flex_shrink_0()
                    .child(svg().data(USERS_SVG).size(px(fallback_size * 0.46)).text_color(fallback_theme.primary))
                    .into_any_element()
            } else {
                div()
                    .w(px(fallback_size))
                    .h(px(fallback_size))
                    .rounded_full()
                    .bg(fallback_color.opacity(0.18))
                    .flex()
                    .items_center()
                    .justify_center()
                    .flex_shrink_0()
                    .text_size(px(fallback_size * 0.38))
                    .font_weight(FontWeight::BOLD)
                    .text_color(fallback_color)
                    .child(fallback_init.clone())
                    .into_any_element()
            }
        };

        let loading_init = self.initial;
        let loading_theme = self.theme;
        let loading_color = self.color;
        let loading_group = self.is_group;
        let loading_size = self.size_px;

        let make_loading = move || -> AnyElement {
            if loading_group {
                div()
                    .w(px(loading_size))
                    .h(px(loading_size))
                    .rounded_full()
                    .bg(loading_theme.primary.opacity(0.15))
                    .flex()
                    .items_center()
                    .justify_center()
                    .flex_shrink_0()
                    .child(svg().data(USERS_SVG).size(px(loading_size * 0.46)).text_color(loading_theme.primary))
                    .into_any_element()
            } else {
                div()
                    .w(px(loading_size))
                    .h(px(loading_size))
                    .rounded_full()
                    .bg(loading_color.opacity(0.18))
                    .flex()
                    .items_center()
                    .justify_center()
                    .flex_shrink_0()
                    .text_size(px(loading_size * 0.38))
                    .font_weight(FontWeight::BOLD)
                    .text_color(loading_color)
                    .child(loading_init.clone())
                    .into_any_element()
            }
        };

        img(self.avatar_url)
            .w(px(self.size_px))
            .h(px(self.size_px))
            .rounded_full()
            .flex_shrink_0()
            .object_fit(ObjectFit::Cover)
            .with_fallback(make_fallback)
            .with_loading(make_loading)
    }
}

/// Overlay avatar image that fills its parent container while using the global
/// Lanczos3 `AvatarCache` for crisp downscaling.
#[derive(IntoElement)]
pub(crate) struct SharpAvatarOverlay {
    pub(crate) url: String,
    pub(crate) size_px: f32,
}

impl RenderOnce for SharpAvatarOverlay {
    fn render(self, window: &mut Window, cx: &mut App) -> impl IntoElement {
        let source = match crate::views::chat::media::thumbnail::avatar_picture(
            &self.url,
            self.size_px,
            window,
            cx,
        ) {
            Some(picture) => ImageSource::Render(picture),
            None => ImageSource::from(self.url),
        };
        img(source)
            .absolute()
            .inset_0()
            .size_full()
            .rounded_full()
            .object_fit(ObjectFit::Cover)
    }
}

pub(crate) fn render_avatar(
    chat_id: &str,
    chat_name: &str,
    avatar_field: &str,
    is_group: bool,
    size_px: f32,
    base_url: &str,
    theme: &ActiveTokens,
) -> AnyElement {
    let initial = chat_name.chars().next().unwrap_or('?').to_uppercase().to_string();
    let avatar_url = resolve_avatar_url(avatar_field, chat_id, base_url);
    let color = avatar_color_for(chat_id);

    SharpAvatar {
        avatar_url,
        initial,
        color,
        is_group,
        size_px,
        theme: *theme,
    }
    .into_any_element()
}

/// What to show in a reply quote when the original has no text of its own.
pub(crate) fn quote_media_label(msg: &Message) -> String {
    let name = msg.content.trim();
    match msg.message_type.as_str() {
        "image" => "📷 Photo".to_string(),
        "video" => "🎥 Video".to_string(),
        "gif" => "GIF".to_string(),
        "sticker" => "Sticker".to_string(),
        "audio" | "ptt" | "voice" => "🎤 Voice message".to_string(),
        "document" if !name.is_empty() && !name.starts_with('[') => format!("📄 {name}"),
        "document" => "📄 Document".to_string(),
        "location" => "📍 Location".to_string(),
        "contact" => "👤 Contact".to_string(),
        "poll" => "📊 Poll".to_string(),
        "album" => "🖼️ Album".to_string(),
        "interactive" => "✨ Interactive".to_string(),
        _ => "Message".to_string(),
    }
}

/// Whether a message is a picture. Its type decides; only a message without a
/// media type (old rows, optimistic placeholders) falls back to guessing from
/// a media URL plus an `[Image]` or empty text. A video sent without a caption
/// also has empty text, and must not be drawn as a picture.
pub(crate) fn is_image_message(message: &Message) -> bool {
    match message.message_type.as_str() {
        "image" => true,
        "" | "text" => {
            message.media_url.is_some() && (message.content == "[Image]" || message.content.is_empty())
        }
        _ => false,
    }
}

#[cfg(test)]
mod image_message_tests {
    use super::*;
    use core::prelude::v1::test;

    fn message(message_type: &str, content: &str, media: bool) -> Message {
        Message {
            message_type: message_type.to_string(),
            content: content.to_string(),
            media_url: media.then(|| "/media/x".to_string()),
            ..Message::default()
        }
    }

    #[test]
    fn a_video_without_a_caption_is_not_a_picture() {
        assert!(!is_image_message(&message("video", "", true)));
    }

    #[test]
    fn a_typed_picture_is_a_picture_with_or_without_a_caption() {
        assert!(is_image_message(&message("image", "", true)));
        assert!(is_image_message(&message("image", "look", true)));
    }

    #[test]
    fn an_untyped_message_with_media_and_no_text_is_still_a_picture() {
        assert!(is_image_message(&message("", "", true)));
        assert!(is_image_message(&message("text", "[Image]", true)));
        assert!(!is_image_message(&message("text", "", false)));
    }
}

/// Filled triangle for the play button on video previews.
const PLAY_TRIANGLE_SVG: &[u8] = br#"<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><path d="M8 5.5v13a1 1 0 0 0 1.5.86l10.5-6.5a1 1 0 0 0 0-1.72L9.5 4.64A1 1 0 0 0 8 5.5z" fill="currentColor"/></svg>"#;

/// Centered circular loading indicator overlaid on media bubbles while uploading.
pub(crate) fn media_uploading_overlay() -> Div {
    div()
        .absolute()
        .inset_0()
        .bg(rgba(0x00000040))
        .flex()
        .items_center()
        .justify_center()
        .child(
            div()
                .size(px(46.0))
                .rounded_full()
                .bg(rgba(0x00000080))
                .flex()
                .items_center()
                .justify_center()
                .child(Spinner::new().color(gpui::white())),
        )
}

/// A video's preview: its thumbnail (or a dark tile while there is none) with
/// WhatsApp's round play button in the middle.
pub(crate) fn video_preview(id: impl Into<SharedString>, thumbnail: Option<String>, width: f32, height: f32) -> Div {
    video_preview_with_loading(id, thumbnail, width, height, false)
}

/// Video preview that swaps the play triangle for a loading spinner while the
/// outgoing video is still uploading.
pub(crate) fn video_preview_with_loading(
    id: impl Into<SharedString>,
    thumbnail: Option<String>,
    width: f32,
    height: f32,
    is_uploading: bool,
) -> Div {
    let id: SharedString = id.into();
    let center_badge = if is_uploading {
        Spinner::new().color(gpui::white()).into_any_element()
    } else {
        svg()
            .data(PLAY_TRIANGLE_SVG)
            .size(px(22.0))
            .text_color(rgb(0xffffff))
            .into_any_element()
    };
    div()
        .w(px(width))
        .h(px(height))
        .rounded_xl()
        .overflow_hidden()
        .relative()
        .bg(rgb(0x111b21))
        .children(thumbnail.map(|url| {
            img(url)
                .id(SharedString::from(format!("{id}-thumb")))
                .w(px(width))
                .h(px(height))
                .object_fit(ObjectFit::Cover)
        }))
        .child(
            div()
                .absolute()
                .inset_0()
                .flex()
                .items_center()
                .justify_center()
                .child(
                    div()
                        .size(px(46.0))
                        .rounded_full()
                        .bg(rgba(0x00000080))
                        .flex()
                        .items_center()
                        .justify_center()
                        .child(center_badge),
                ),
        )
}
