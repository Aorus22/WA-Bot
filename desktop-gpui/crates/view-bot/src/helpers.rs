//! Shared helpers for Triggers, Cron Jobs, Webhooks, and Script Editor views.

use chrono::{DateTime, Local, Utc};
use gpui::*;
use wabot_ui::components::ui::h_flex;
use wabot_core::icons::*;
use wabot_state::auth::AuthState;
use wabot_core::theme::manager::AppThemeExt;
use wabot_core::theme::shape::ShapeExt;

pub fn api_base_url(cx: &App) -> String {
    if cx.has_global::<AuthState>() {
        AuthState::global(cx).base_url.clone()
    } else {
        "http://127.0.0.1:3000/api".to_string()
    }
}

pub fn webhook_origin(cx: &App) -> String {
    let base = api_base_url(cx);
    base.trim_end_matches('/').trim_end_matches("/api").to_string()
}

/// Relative time string matching web `relativeTime` / `formatTimeAgo`.
pub fn relative_time(date_str: Option<&str>) -> String {
    let Some(raw) = date_str else {
        return "—".to_string();
    };
    let Ok(parsed) = DateTime::parse_from_rfc3339(raw) else {
        return "—".to_string();
    };
    let now = Utc::now();
    let diff_secs = (now - parsed.with_timezone(&Utc)).num_seconds().max(0);
    if diff_secs < 5 {
        return "just now".to_string();
    }
    if diff_secs < 60 {
        return format!("{}s ago", diff_secs);
    }
    let mins = diff_secs / 60;
    if mins < 60 {
        return format!("{}m ago", mins);
    }
    let hours = mins / 60;
    if hours < 24 {
        return format!("{}h ago", hours);
    }
    let days = hours / 24;
    if days < 7 {
        return format!("{}d ago", days);
    }
    if days < 30 {
        return format!("{}w ago", days / 7);
    }
    if days < 365 {
        return format!("{}mo ago", days / 30);
    }
    format!("{}y ago", days / 365)
}

/// Editor "Edited X ago" helper matching `ScriptEditorWorkspace.formatTimeAgo`.
pub fn edited_time_ago(date_str: Option<&str>) -> Option<String> {
    let raw = date_str?;
    let parsed = DateTime::parse_from_rfc3339(raw).ok()?;
    let now = Utc::now();
    let diff_secs = (now - parsed.with_timezone(&Utc)).num_seconds().max(0);
    let label = if diff_secs < 60 {
        "just now".to_string()
    } else if diff_secs < 3600 {
        format!("{}m ago", diff_secs / 60)
    } else if diff_secs < 86400 {
        format!("{}h ago", diff_secs / 3600)
    } else if diff_secs < 7 * 86400 {
        format!("{}d ago", diff_secs / 86400)
    } else if diff_secs < 35 * 86400 {
        format!("{}w ago", diff_secs / (7 * 86400))
    } else {
        format!("{}mo ago", diff_secs / (30 * 86400))
    };
    Some(format!("Edited {label}"))
}

pub fn format_hms_now() -> String {
    Local::now().format("%H:%M:%S").to_string()
}

pub fn format_hm_now() -> String {
    Local::now().format("%H:%M").to_string()
}

pub fn format_unix_local(unix_secs: i64) -> String {
    DateTime::<Utc>::from_timestamp(unix_secs, 0)
        .map(|dt| dt.with_timezone(&Local).format("%Y-%m-%d %H:%M:%S").to_string())
        .unwrap_or_else(|| unix_secs.to_string())
}

pub fn truncate_description(desc: Option<&str>) -> String {
    let Some(s) = desc else {
        return String::new();
    };
    let mut chars = s.chars();
    let head: String = chars.by_ref().take(80).collect();
    if chars.next().is_some() {
        format!("{head}…")
    } else {
        head
    }
}

pub fn format_json_pretty(raw: &str) -> String {
    serde_json::from_str::<serde_json::Value>(raw)
        .and_then(|v| serde_json::to_string_pretty(&v))
        .unwrap_or_else(|_| raw.to_string())
}

/// Extract the first ```lua ... ``` fenced block from an AI response.
pub fn extract_lua_code(content: &str) -> Option<String> {
    let marker = "```lua\n";
    let start = content.find(marker)? + marker.len();
    let rest = &content[start..];
    let end = rest.find("```")?;
    let code = rest[..end].trim();
    if code.is_empty() {
        None
    } else {
        Some(code.to_string())
    }
}

/// Split an AI markdown response into plain text and fenced code blocks so we can
/// render dark `#181818` code cards with "Apply diff" buttons just like the web UI.
#[derive(Clone, Debug)]
pub enum AiContentPart {
    Text(String),
    Code { lang: String, code: String },
}

pub fn split_ai_markdown(content: &str) -> Vec<AiContentPart> {
    let mut parts = Vec::new();
    let mut text_buf = String::new();
    let mut in_code = false;
    let mut code_lang = String::new();
    let mut code_buf = String::new();

    for line in content.lines() {
        let trimmed = line.trim();
        if !in_code && trimmed.starts_with("```") {
            if !text_buf.trim().is_empty() {
                parts.push(AiContentPart::Text(text_buf.trim().to_string()));
            }
            text_buf.clear();
            in_code = true;
            code_lang = trimmed.trim_start_matches("```").trim().to_string();
            if code_lang.is_empty() {
                code_lang = "text".to_string();
            }
            code_buf.clear();
        } else if in_code && trimmed == "```" {
            parts.push(AiContentPart::Code {
                lang: code_lang.clone(),
                code: code_buf.trim_end_matches('\n').to_string(),
            });
            in_code = false;
            code_buf.clear();
        } else if in_code {
            if !code_buf.is_empty() {
                code_buf.push('\n');
            }
            code_buf.push_str(line);
        } else {
            if !text_buf.is_empty() {
                text_buf.push('\n');
            }
            text_buf.push_str(line);
        }
    }

    if in_code && !code_buf.is_empty() {
        parts.push(AiContentPart::Code {
            lang: code_lang,
            code: code_buf.trim_end_matches('\n').to_string(),
        });
    } else if !text_buf.trim().is_empty() {
        parts.push(AiContentPart::Text(text_buf.trim().to_string()));
    }

    parts
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub enum DiffLineKind {
    Context,
    Removed,
    Added,
}

#[derive(Clone, Debug)]
pub struct DiffLine {
    pub kind: DiffLineKind,
    pub old_num: Option<usize>,
    pub new_num: Option<usize>,
    pub text: String,
}

/// Simple LCS line diff for inline diff preview in the script editor.
pub fn compute_line_diff(original: &str, modified: &str) -> Vec<DiffLine> {
    let old_lines: Vec<&str> = original.lines().collect();
    let new_lines: Vec<&str> = modified.lines().collect();
    let n = old_lines.len();
    let m = new_lines.len();

    // Guard against huge files causing O(n*m) slowdown.
    if n * m > 250_000 {
        let mut out = Vec::with_capacity(n + m);
        for (i, line) in old_lines.iter().enumerate() {
            out.push(DiffLine {
                kind: DiffLineKind::Removed,
                old_num: Some(i + 1),
                new_num: None,
                text: (*line).to_string(),
            });
        }
        for (j, line) in new_lines.iter().enumerate() {
            out.push(DiffLine {
                kind: DiffLineKind::Added,
                old_num: None,
                new_num: Some(j + 1),
                text: (*line).to_string(),
            });
        }
        return out;
    }

    let mut dp = vec![vec![0u32; m + 1]; n + 1];
    for i in (0..n).rev() {
        for j in (0..m).rev() {
            if old_lines[i] == new_lines[j] {
                dp[i][j] = dp[i + 1][j + 1] + 1;
            } else {
                dp[i][j] = dp[i + 1][j].max(dp[i][j + 1]);
            }
        }
    }

    let mut result = Vec::with_capacity(n + m);
    let (mut i, mut j) = (0, 0);
    while i < n && j < m {
        if old_lines[i] == new_lines[j] {
            result.push(DiffLine {
                kind: DiffLineKind::Context,
                old_num: Some(i + 1),
                new_num: Some(j + 1),
                text: old_lines[i].to_string(),
            });
            i += 1;
            j += 1;
        } else if dp[i + 1][j] >= dp[i][j + 1] {
            result.push(DiffLine {
                kind: DiffLineKind::Removed,
                old_num: Some(i + 1),
                new_num: None,
                text: old_lines[i].to_string(),
            });
            i += 1;
        } else {
            result.push(DiffLine {
                kind: DiffLineKind::Added,
                old_num: None,
                new_num: Some(j + 1),
                text: new_lines[j].to_string(),
            });
            j += 1;
        }
    }
    while i < n {
        result.push(DiffLine {
            kind: DiffLineKind::Removed,
            old_num: Some(i + 1),
            new_num: None,
            text: old_lines[i].to_string(),
        });
        i += 1;
    }
    while j < m {
        result.push(DiffLine {
            kind: DiffLineKind::Added,
            old_num: None,
            new_num: Some(j + 1),
            text: new_lines[j].to_string(),
        });
        j += 1;
    }
    result
}

/// Reusable confirmation modal rendered through `GlobalOverlayHost` via `overlay::modal_layer`.
pub fn render_confirm_modal(
    id: &'static str,
    title: impl Into<SharedString>,
    description: impl Into<SharedString>,
    confirm_label: impl Into<SharedString>,
    window: &Window,
    cx: &App,
    on_cancel: impl Fn(&mut Window, &mut App) + 'static,
    on_confirm: impl Fn(&mut Window, &mut App) + 'static,
) -> AnyElement {
    let theme = *cx.app_theme();
    let shape = cx.shape();
    let danger: Hsla = rgb(0xef4444).into();
    let on_cancel_rc = std::rc::Rc::new(on_cancel);
    let cancel_bg = on_cancel_rc.clone();
    let cancel_x = on_cancel_rc.clone();
    let cancel_btn = on_cancel_rc;

    let card = wabot_ui::components::overlay::modal_surface(cx)
        .w(px(420.0))
        .max_w(px((f32::from(window.bounds().size.width) - 32.0).max(280.0)))
        .p_5()
        .gap_4()
        .child(
            h_flex()
                .w_full()
                .justify_between()
                .items_center()
                .child(
                    div()
                        .text_base()
                        .font_weight(FontWeight::SEMIBOLD)
                        .text_color(theme.foreground)
                        .child(title.into()),
                )
                .child(
                    div()
                        .id(SharedString::from(format!("{id}-close")))
                        .cursor_pointer()
                        .p_1()
                        .rounded(px(shape.radius_button))
                        .hover(|el| el.bg(theme.muted.opacity(0.5)))
                        .child(svg().data(X_SVG).size(px(15.0)).text_color(theme.muted_foreground))
                        .on_mouse_down(MouseButton::Left, move |_, window, cx| {
                            cx.stop_propagation();
                            cancel_x(window, cx);
                        }),
                ),
        )
        .child(
            div()
                .text_sm()
                .text_color(theme.muted_foreground)
                .child(description.into()),
        )
        .child(
            h_flex()
                .w_full()
                .justify_end()
                .gap_2()
                .child(
                    div()
                        .id(SharedString::from(format!("{id}-cancel")))
                        .cursor_pointer()
                        .px_3()
                        .py_1p5()
                        .rounded(px(shape.radius_button))
                        .border_1()
                        .border_color(theme.border.opacity(0.6))
                        .text_xs()
                        .font_weight(FontWeight::MEDIUM)
                        .text_color(theme.foreground)
                        .hover(|el| el.bg(theme.muted.opacity(0.5)))
                        .child("Cancel")
                        .on_mouse_down(MouseButton::Left, move |_, window, cx| {
                            cx.stop_propagation();
                            cancel_btn(window, cx);
                        }),
                )
                .child(
                    div()
                        .id(SharedString::from(format!("{id}-confirm")))
                        .cursor_pointer()
                        .px_3()
                        .py_1p5()
                        .rounded(px(shape.radius_button))
                        .bg(danger)
                        .text_xs()
                        .font_weight(FontWeight::MEDIUM)
                        .text_color(gpui::white())
                        .hover(|el| el.bg(danger.opacity(0.88)))
                        .child(confirm_label.into())
                        .on_mouse_down(MouseButton::Left, move |_, window, cx| {
                            cx.stop_propagation();
                            on_confirm(window, cx);
                        }),
                ),
        );

    wabot_ui::components::overlay::Modal::new(id)
        .on_dismiss(move |window, cx| cancel_bg(window, cx))
        .render(cx, card)
}
