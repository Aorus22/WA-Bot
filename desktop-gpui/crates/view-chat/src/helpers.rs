use crate::*;
use wabot_core::theme::shape::ShapeExt;
use wabot_core::theme::surface::SurfaceExt;
use std::sync::Arc;

pub(crate) fn prepare_mention_text(text: &str, group: Option<&GroupCache>) -> (String, Vec<String>) {
    let Some(group) = group else { return (text.to_string(), Vec::new()) };
    let mut content = text.to_string();
    let mut mentions = Vec::new();
    let mut candidates: Vec<(String, String)> = group
        .participants
        .iter()
        .map(|participant| {
            let label = participant
                .name
                .as_deref()
                .filter(|name| !name.trim().is_empty())
                .unwrap_or_else(|| participant.jid.split('@').next().unwrap_or(&participant.jid))
                .to_string();
            (participant.jid.clone(), label)
        })
        .chain(group.mention_bots.iter().map(|bot| {
            let label = if bot.name.trim().is_empty() {
                bot.jid.split('@').next().unwrap_or(&bot.jid).to_string()
            } else {
                bot.name.clone()
            };
            (bot.jid.clone(), label)
        }))
        .collect();
    candidates.sort_by_key(|(_, label)| std::cmp::Reverse(label.len()));
    for (jid, label) in candidates {
        let token = format!("@{label}");
        if content.contains(&token) {
            content = content.replace(&token, &format!("@{}", jid.split('@').next().unwrap_or(&jid)));
            if !mentions.contains(&jid) {
                mentions.push(jid);
            }
        }
    }
    (content, mentions)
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
        .when(menu_tokens.surface_elevation == wabot_core::theme::design_system::SurfaceElevation::Stock, |menu| menu.shadow_xl())
        .when(menu_tokens.surface_elevation == wabot_core::theme::design_system::SurfaceElevation::Soft, |menu| menu.shadow_sm())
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
                    wabot_ui::components::motion::enter(wabot_ui::components::motion::FAST_MS),
                    move |el, d| el.bg(wabot_ui::components::motion::lerp_color(from, to, d)),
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

#[cfg(test)]
mod avatar_url_tests {
    use super::*;

    #[test]
    fn muse_direct_avatar_resolves_under_api_media() {
        assert_eq!(
            resolve_avatar_url("/media/muse_custom_abc.png?v=2", "muse@bot", "http://127.0.0.1:3000/api"),
            "http://127.0.0.1:3000/api/media/muse_custom_abc.png?v=2"
        );
        assert_eq!(
            resolve_avatar_url("/api/media/muse_custom_abc.png?v=2", "muse@bot", "http://127.0.0.1:3000/api"),
            "http://127.0.0.1:3000/api/media/muse_custom_abc.png?v=2"
        );
    }
}

/// Animated Muse avatars are served as `/media/muse_custom_anim_*.webp|.gif`.
/// Skip the static Lanczos3 thumbnail cache and attach a stable element ID so
/// GPUI advances animation frames smoothly.
pub(crate) fn is_animated_avatar_url(url: &str) -> bool {
    url.contains("/media/muse_custom_anim_")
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
        if !is_animated_avatar_url(&self.avatar_url) {
            if let Some(picture) =
                crate::media::thumbnail::avatar_picture(&self.avatar_url, self.size_px, window, cx)
            {
                return img(ImageSource::Render(picture))
                    .w(px(self.size_px))
                    .h(px(self.size_px))
                    .rounded_full()
                    .flex_shrink_0()
                    .object_fit(ObjectFit::Cover)
                    .into_any_element();
            }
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

        let is_anim = is_animated_avatar_url(&self.avatar_url);
        let base_id = SharedString::from(format!("avatar-anim-{}-{}", self.size_px as u32, self.avatar_url));
        let el = img(self.avatar_url)
            .w(px(self.size_px))
            .h(px(self.size_px))
            .rounded_full()
            .flex_shrink_0()
            .object_fit(ObjectFit::Cover)
            .with_fallback(make_fallback)
            .with_loading(make_loading);
        if is_anim {
            el.id(base_id).into_any_element()
        } else {
            el.into_any_element()
        }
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
        let is_anim = is_animated_avatar_url(&self.url);
        let id = SharedString::from(format!("avatar-ov-anim-{}-{}", self.size_px as u32, self.url));
        let source = if is_anim {
            ImageSource::from(self.url)
        } else {
            match crate::media::thumbnail::avatar_picture(&self.url, self.size_px, window, cx) {
                Some(picture) => ImageSource::Render(picture),
                None => ImageSource::from(self.url),
            }
        };
        let el = img(source)
            .absolute()
            .inset_0()
            .size_full()
            .rounded_full()
            .object_fit(ObjectFit::Cover);
        if is_anim {
            el.id(id).into_any_element()
        } else {
            el.into_any_element()
        }
    }
}

/// Neutral glyph used when Muse (or another assistant shortcut) has no photo.
pub(crate) const BOT_GLYPH_SVG: &[u8] = br#"<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M9.937 15.5A2 2 0 0 0 8.5 14.063l-6.135-1.582a.5.5 0 0 1 0-.962L8.5 9.936A2 2 0 0 0 9.937 8.5l1.582-6.135a.5.5 0 0 1 .963 0L14.063 8.5A2 2 0 0 0 15.5 9.937l6.135 1.581a.5.5 0 0 1 0 .964L15.5 14.063a2 2 0 0 0-1.437 1.437l-1.582 6.135a.5.5 0 0 1-.963 0z"/><path d="M20 3v4"/><path d="M22 5h-4"/></svg>"#;

/// Renders a circular neutral glyph avatar (used for Muse when no photo exists).
pub(crate) fn render_bot_glyph_circle(size_px: f32, theme: &ActiveTokens) -> AnyElement {
    div()
        .w(px(size_px))
        .h(px(size_px))
        .rounded_full()
        .bg(theme.primary.opacity(0.14))
        .flex()
        .items_center()
        .justify_center()
        .flex_shrink_0()
        .child(svg().data(BOT_GLYPH_SVG).size(px(size_px * 0.48)).text_color(theme.primary))
        .into_any_element()
}

/// Renders a chat avatar, drawing the neutral glyph directly for Muse when it
/// has no photo so clients never trigger a 404 request to `/api/avatar/{jid}`.
pub(crate) fn render_chat_avatar(
    chat: &Chat,
    size_px: f32,
    base_url: &str,
    theme: &ActiveTokens,
) -> AnyElement {
    if chat.bot.as_deref() == Some("muse") && chat.avatar.trim().is_empty() {
        return render_bot_glyph_circle(size_px, theme);
    }
    render_avatar(&chat.id, &chat.name, &chat.avatar, chat.is_group, size_px, base_url, theme)
}

pub fn render_avatar(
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
    fn detects_animated_muse_avatar_url() {
        assert!(is_animated_avatar_url("http://127.0.0.1:3000/media/muse_custom_anim_1a2b3c.webp?v=5"));
        assert!(is_animated_avatar_url("/media/muse_custom_anim_abcdef.gif"));
        assert!(!is_animated_avatar_url("/media/muse_custom_b82361710cd7.webp?v=4"));
        assert!(!is_animated_avatar_url("/media/muse_default_9ddffc4f50e9.png?v=4"));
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

#[cfg(test)]
mod mention_bot_tests {
    use super::*;

    #[test]
    fn prepare_mention_text_resolves_backend_mention_bots() {
        let group: GroupCache = serde_json::from_value(serde_json::json!({
            "jid": "120363000@g.us",
            "name": "Test",
            "participants": [{"jid": "628111@s.whatsapp.net", "name": "Alice", "isAdmin": false}],
            "mentionBots": [{"jid": "999000111@bot", "name": "Helper AI", "bot": "meta_ai"}]
        }))
        .unwrap();
        let (text, mentions) = prepare_mention_text("hi @Helper AI and @Alice", Some(&group));
        assert_eq!(text, "hi @999000111 and @628111");
        assert_eq!(mentions, vec!["999000111@bot".to_string(), "628111@s.whatsapp.net".to_string()]);
    }
}
