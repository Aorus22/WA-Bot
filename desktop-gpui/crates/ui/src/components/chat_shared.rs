//! GPUI chat presentation shared by the native app and the browser prototype.
#[cfg(target_family = "wasm")]
use wabot_backend_client::dto::chat::Chat;
use gpui::{
    div, prelude::FluentBuilder as _, px, BoxShadow, Div, FontWeight, Hsla, InteractiveElement,
    ParentElement, Pixels, SharedString, Stateful, Styled,
};
#[cfg(not(target_family = "wasm"))]
use wabot_backend_client::dto::Chat;

pub fn unread_badge(count: u32, size: f32, background: Hsla, foreground: Hsla) -> Div {
    div()
        .px_1()
        .h(px(size))
        .min_w(px(size))
        .rounded_full()
        .bg(background)
        .text_xs()
        .font_weight(FontWeight::BOLD)
        .text_color(foreground)
        .flex()
        .items_center()
        .justify_center()
        .child(count.to_string())
}

pub fn sort_chats(chats: &mut [Chat]) {
    chats.sort_by(|a, b| match (a.pinned_at, b.pinned_at) {
        (Some(pa), Some(pb)) => pb.cmp(&pa),
        (Some(_), None) => std::cmp::Ordering::Less,
        (None, Some(_)) => std::cmp::Ordering::Greater,
        (None, None) => b.last_time.cmp(&a.last_time),
    });
}

pub fn decode_content(content: &str) -> String {
    let t = content.trim();
    if t.starts_with("{{md:") && t.ends_with("}}") {
        let inner = &t[5..t.len() - 2];
        // Simple base64 decoding helper
        if let Ok(decoded) = simple_base64_decode(inner) {
            if let Ok(s) = String::from_utf8(decoded) {
                return s;
            }
        }
        inner.to_string()
    } else {
        content.to_string()
    }
}

fn simple_base64_decode(input: &str) -> Result<Vec<u8>, ()> {
    const B64_TABLE: &[u8; 64] =
        b"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
    let mut buf: u32 = 0;
    let mut bits: u32 = 0;
    let mut out = Vec::new();

    for &b in input.as_bytes() {
        if b == b'=' {
            break;
        }
        let val = match B64_TABLE.iter().position(|&c| c == b) {
            Some(p) => p as u32,
            None => continue,
        };
        buf = (buf << 6) | val;
        bits += 6;
        if bits >= 8 {
            bits -= 8;
            out.push(((buf >> bits) & 0xFF) as u8);
        }
    }
    Ok(out)
}

/// Platform-neutral container. The caller supplies avatar, preview, event
/// handlers and any platform-specific decorations.
pub struct ChatRowStyle {
    pub radius: Pixels,
    pub selected: Hsla,
    pub hover: Hsla,
    pub selected_hover: Hsla,
    pub rim: Option<(Hsla, BoxShadow)>,
}

pub fn chat_row(id: &str, active: bool, style: ChatRowStyle) -> Stateful<Div> {
    div()
        .id(SharedString::from(id.to_owned()))
        .flex()
        .flex_row()
        .w_full()
        .h(px(72.))
        .overflow_hidden()
        .px_3()
        .py_2p5()
        .rounded(style.radius)
        .gap_3()
        .items_center()
        .cursor_pointer()
        .relative()
        .bg(if active {
            style.selected
        } else {
            gpui::transparent_black()
        })
        .when_some(style.rim, |row, (stroke, shadow)| {
            row.border_1()
                .border_color(if active {
                    stroke
                } else {
                    gpui::transparent_black()
                })
                .when(active, |row| row.shadow(vec![shadow]))
        })
        .hover(|row| {
            row.bg(if active {
                style.selected_hover
            } else {
                style.hover
            })
        })
}
