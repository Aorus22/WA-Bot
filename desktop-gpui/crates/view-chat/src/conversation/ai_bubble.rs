use crate::*;
use wabot_backend_client::dto::{is_safe_http_url, AIBlock, AIImage, AIResponseMeta, AISource, AITableRow};
use wabot_core::theme::surface::SurfaceExt;

/// A streamed message older than this without a final update stops showing an
/// active spinner so dropped streams settle cleanly.
const ACTIVE_STREAM_WINDOW_MS: i64 = 120_000;
/// Delay between revealed words while an AI response is streaming.
pub(crate) const REVEAL_STEP_MS: u64 = 50;

/// Per-message word-by-word reveal progress for a streaming AI answer.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) struct StreamRevealState {
    pub(crate) shown_chars: usize,
    pub(crate) last_full_chars: usize,
    pub(crate) last_delta_chars: usize,
    pub(crate) finished: bool,
}

/// Counts total revealable characters across ordered AI blocks.
pub(crate) fn total_reveal_chars(blocks: &[AIBlock]) -> usize {
    blocks
        .iter()
        .map(|b| match b.block_type.as_str() {
            "markdown" => b.text.as_deref().map(|s| s.chars().count()).unwrap_or(0),
            "code" => b.code.as_deref().map(|s| s.chars().count()).unwrap_or(0),
            "latex" => b.latex.as_deref().map(|s| s.chars().count()).unwrap_or(0),
            _ => 0,
        })
        .sum()
}

/// Updates reveal state when a message renders or receives a new edit.
/// Guarantees:
/// - finished / non-streaming / reduced-motion messages show immediately;
/// - `shown_chars` never decreases (never replays text already shown);
/// - lag never grows much beyond roughly one edit chunk.
pub(crate) fn update_stream_reveal(
    prev: Option<StreamRevealState>,
    full_chars: usize,
    actively_streaming: bool,
    reduce_motion: bool,
) -> StreamRevealState {
    if !actively_streaming || reduce_motion {
        return StreamRevealState {
            shown_chars: full_chars,
            last_full_chars: full_chars,
            last_delta_chars: 0,
            finished: true,
        };
    }
    let Some(p) = prev else {
        return StreamRevealState {
            shown_chars: 0,
            last_full_chars: full_chars,
            last_delta_chars: full_chars,
            finished: false,
        };
    };
    if p.finished {
        // Stay finished once a stream has flushed, even if metadata repeats.
        return StreamRevealState {
            shown_chars: full_chars,
            last_full_chars: full_chars,
            last_delta_chars: 0,
            finished: true,
        };
    }
    if full_chars < p.shown_chars {
        return StreamRevealState {
            shown_chars: full_chars,
            last_full_chars: full_chars,
            last_delta_chars: 0,
            finished: false,
        };
    }
    let mut last_delta = p.last_delta_chars;
    let mut shown = p.shown_chars;
    if full_chars > p.last_full_chars {
        let delta = full_chars - p.last_full_chars;
        let max_lag = if last_delta > 0 { last_delta } else { delta };
        let min_shown = full_chars.saturating_sub(max_lag);
        shown = shown.max(min_shown).min(full_chars);
        last_delta = delta;
    }
    StreamRevealState {
        shown_chars: shown,
        last_full_chars: full_chars,
        last_delta_chars: last_delta,
        finished: false,
    }
}

/// Advances `shown_chars` by one word boundary across concatenated reveal text.
pub(crate) fn step_reveal_word(blocks: &[AIBlock], shown_chars: usize) -> usize {
    let mut combined = String::new();
    for b in blocks {
        match b.block_type.as_str() {
            "markdown" => {
                if let Some(t) = b.text.as_deref() {
                    combined.push_str(t);
                }
            }
            "code" => {
                if let Some(c) = b.code.as_deref() {
                    combined.push_str(c);
                }
            }
            "latex" => {
                if let Some(l) = b.latex.as_deref() {
                    combined.push_str(l);
                }
            }
            _ => {}
        }
    }
    let chars: Vec<char> = combined.chars().collect();
    if shown_chars >= chars.len() {
        return chars.len();
    }
    let mut i = shown_chars;
    while i < chars.len() && chars[i].is_whitespace() {
        i += 1;
    }
    while i < chars.len() && !chars[i].is_whitespace() {
        i += 1;
    }
    i
}

fn prefix_chars(s: &str, count: usize) -> &str {
    if count == 0 {
        return "";
    }
    match s.char_indices().nth(count) {
        Some((idx, _)) => &s[..idx],
        None => s,
    }
}

/// Applies `update_stream_reveal` to `cache`, retaining an entry only while the
/// message is actively streaming and motion is enabled so `ai_reveal` stays
/// bounded without replaying finished answers.
pub(crate) fn update_reveal_cache(
    cache: &mut std::collections::HashMap<String, StreamRevealState>,
    msg_id: &str,
    full_chars: usize,
    actively_streaming: bool,
    reduce_motion: bool,
) -> StreamRevealState {
    let reveal = update_stream_reveal(
        cache.get(msg_id).copied(),
        full_chars,
        actively_streaming,
        reduce_motion,
    );
    if actively_streaming && !reduce_motion {
        cache.insert(msg_id.to_string(), reveal);
    } else {
        cache.remove(msg_id);
    }
    reveal
}

/// Keeps partial streaming markdown valid by closing unclosed fenced code
/// blocks and trailing odd inline backticks or `**` emphasis markers.
pub(crate) fn close_unclosed_markdown(partial: &str) -> String {
    let mut out = partial.to_string();
    let mut open_fence: Option<&str> = None;
    for line in partial.split('\n') {
        let trimmed = line.trim_start();
        if let Some(fence) = open_fence {
            if trimmed.starts_with(fence) {
                open_fence = None;
            }
        } else if trimmed.starts_with("```") {
            open_fence = Some("```");
        } else if trimmed.starts_with("~~~") {
            open_fence = Some("~~~");
        }
    }
    if let Some(fence) = open_fence {
        if !out.ends_with('\n') {
            out.push('\n');
        }
        out.push_str(fence);
        return out;
    }
    if let Some(last_line) = partial.split('\n').next_back() {
        let ticks = last_line.chars().filter(|&c| c == '`').count();
        if ticks % 2 == 1 {
            out.push('`');
        } else {
            // Check balanced `**` outside inline backtick spans on the last line.
            let mut in_code = false;
            let mut bold_count = 0usize;
            let bytes = last_line.as_bytes();
            let mut i = 0;
            while i < bytes.len() {
                if bytes[i] == b'`' {
                    in_code = !in_code;
                    i += 1;
                } else if !in_code && bytes[i] == b'*' && i + 1 < bytes.len() && bytes[i + 1] == b'*' {
                    bold_count += 1;
                    i += 2;
                } else {
                    i += 1;
                }
            }
            if bold_count % 2 == 1 {
                out.push_str("**");
            }
        }
    }
    out
}

/// Slices ordered AI blocks to at most `budget_chars` of revealable text while
/// preserving active `"status"` rows.
pub(crate) fn slice_ai_blocks(blocks: &[AIBlock], budget_chars: usize) -> Vec<AIBlock> {
    let mut rem = budget_chars;
    let mut out = Vec::new();
    for block in blocks {
        match block.block_type.as_str() {
            "markdown" => {
                let text = block.text.as_deref().unwrap_or_default();
                let len = text.chars().count();
                if rem == 0 {
                    continue;
                }
                let shown = if rem >= len {
                    rem -= len;
                    text.to_string()
                } else {
                    let s = close_unclosed_markdown(prefix_chars(text, rem));
                    rem = 0;
                    s
                };
                let mut cloned = block.clone();
                cloned.text = Some(shown);
                out.push(cloned);
            }
            "code" => {
                let code = block.code.as_deref().unwrap_or_default();
                let len = code.chars().count();
                if rem == 0 {
                    continue;
                }
                let shown = if rem >= len {
                    rem -= len;
                    code.to_string()
                } else {
                    let s = prefix_chars(code, rem).to_string();
                    rem = 0;
                    s
                };
                let mut cloned = block.clone();
                cloned.code = Some(shown);
                out.push(cloned);
            }
            "latex" => {
                let latex = block.latex.as_deref().unwrap_or_default();
                let len = latex.chars().count();
                if rem == 0 {
                    continue;
                }
                let shown = if rem >= len {
                    rem -= len;
                    latex.to_string()
                } else {
                    let s = prefix_chars(latex, rem).to_string();
                    rem = 0;
                    s
                };
                let mut cloned = block.clone();
                cloned.latex = Some(shown);
                out.push(cloned);
            }
            "status" => out.push(block.clone()),
            _ => {
                if rem > 0 {
                    out.push(block.clone());
                }
            }
        }
    }
    out
}

/// Strips untrusted remote markdown image syntax (`![alt](url)`) and unsafe
/// non-http(s) link targets outside fenced code blocks so `TextView::markdown`
/// never auto-loads remote images or activates non-web schemes.
pub(crate) fn sanitize_ai_markdown(input: &str) -> String {
    let mut out = String::with_capacity(input.len());
    let mut in_fence = false;
    for (idx, line) in input.split('\n').enumerate() {
        if idx > 0 {
            out.push('\n');
        }
        let trimmed = line.trim_start();
        if trimmed.starts_with("```") || trimmed.starts_with("~~~") {
            in_fence = !in_fence;
            out.push_str(line);
            continue;
        }
        if in_fence {
            out.push_str(line);
            continue;
        }
        out.push_str(&sanitize_markdown_line(line));
    }
    out
}

fn sanitize_markdown_line(line: &str) -> String {
    let mut out = String::with_capacity(line.len());
    let bytes = line.as_bytes();
    let mut i = 0;
    while i < bytes.len() {
        // Rewrite `![alt](url)` so markdown never auto-fetches remote images.
        if bytes[i] == b'!' && i + 1 < bytes.len() && bytes[i + 1] == b'[' {
            if let Some((alt, end)) = parse_bracket_paren(&line[i + 1..]) {
                if alt.trim().is_empty() {
                    out.push_str("[Image omitted]");
                } else {
                    out.push_str("[Image: ");
                    out.push_str(alt.trim());
                    out.push(']');
                }
                i += 1 + end;
                continue;
            }
        }
        // Downgrade `[label](url)` when `url` is not http(s).
        if bytes[i] == b'[' {
            if let Some((label, end)) = parse_bracket_paren(&line[i..]) {
                let slice = &line[i..i + end];
                if let Some(open_paren) = slice.find("](") {
                    let url = &slice[open_paren + 2..slice.len() - 1];
                    if !is_safe_http_url(url) {
                        out.push_str(label);
                        i += end;
                        continue;
                    }
                }
            }
        }
        let ch = line[i..].chars().next().unwrap();
        out.push(ch);
        i += ch.len_utf8();
    }
    out
}

fn parse_bracket_paren(s: &str) -> Option<(&str, usize)> {
    if !s.starts_with('[') {
        return None;
    }
    let close_bracket = s[1..].find(']')? + 1;
    if !s[close_bracket..].starts_with("](") {
        return None;
    }
    let rest = &s[close_bracket + 2..];
    let mut depth = 1usize;
    let mut close_paren = None;
    for (idx, ch) in rest.char_indices() {
        match ch {
            '(' => depth += 1,
            ')' => {
                depth -= 1;
                if depth == 0 {
                    close_paren = Some(idx);
                    break;
                }
            }
            _ => {}
        }
    }
    let close_paren = close_paren?;
    Some((&s[1..close_bracket], close_bracket + 2 + close_paren + 1))
}

fn source_host(url: &str) -> String {
    let trimmed = url.trim();
    let without_scheme = trimmed
        .split_once("://")
        .map(|(_, rest)| rest)
        .unwrap_or(trimmed);
    without_scheme
        .split(['/', '?', '#'])
        .next()
        .unwrap_or(trimmed)
        .trim_start_matches("www.")
        .to_string()
}

/// Estimated character width and column bounds for aligned AI markdown tables.
const AI_TABLE_MIN_COL_W: f32 = 88.0;
const AI_TABLE_MAX_COL_W: f32 = 220.0;
const AI_TABLE_CHAR_W: f32 = 7.4;
const AI_TABLE_CELL_PAD_X: f32 = 20.0;

/// Compute one shared width per column across all rows so vertical borders
/// align, expanding proportionally to fill `table_max_w` when narrower while
/// letting wider tables scroll horizontally.
pub(crate) fn ai_table_column_widths(
    rows: &[AITableRow],
    table_max_w: f32,
    chat_scale: u8,
) -> Vec<f32> {
    let col_count = rows.iter().map(|r| r.cells.len()).max().unwrap_or(0);
    if col_count == 0 {
        return Vec::new();
    }
    let scale = (chat_scale as f32 / 100.0).max(0.5);
    let char_w = AI_TABLE_CHAR_W * scale;
    let mut widths = vec![AI_TABLE_MIN_COL_W; col_count];
    for row in rows {
        let weight = if row.is_header { 1.08 } else { 1.0 };
        for (ci, cell) in row.cells.iter().enumerate() {
            let max_line_chars = cell
                .split('\n')
                .map(|line| line.chars().count())
                .max()
                .unwrap_or(0) as f32;
            let est = (max_line_chars * char_w * weight + AI_TABLE_CELL_PAD_X)
                .clamp(AI_TABLE_MIN_COL_W, AI_TABLE_MAX_COL_W);
            if est > widths[ci] {
                widths[ci] = est;
            }
        }
    }
    let total: f32 = widths.iter().sum();
    // Leave room for the 1px border on each side so filling never triggers scroll.
    let target = (table_max_w - 2.0).max(0.0);
    if target > total && total > 0.0 {
        let extra = target - total;
        for w in &mut widths {
            *w += extra * (*w / total);
        }
    }
    widths
}

/// Renders monospace text preserving line breaks, blank lines, and leading
/// spaces without wrapping long lines so the enclosing scroll box scrolls them.
fn render_mono_lines(text: &str) -> Vec<Div> {
    text.split('\n')
        .map(|line| {
            let line = line.strip_suffix('\r').unwrap_or(line);
            div()
                .whitespace_nowrap()
                .child(if line.is_empty() {
                    " ".to_string()
                } else {
                    line.to_string()
                })
        })
        .collect()
}

fn now_ms() -> i64 {
    std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .map(|d| d.as_millis() as i64)
        .unwrap_or(0)
}

impl ChatView {
    fn schedule_ai_reveal_tick(timer_active: &mut bool, cx: &mut Context<Self>) {
        if *timer_active {
            return;
        }
        *timer_active = true;
        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx = cx.clone();
            async move {
                cx.background_executor()
                    .timer(std::time::Duration::from_millis(REVEAL_STEP_MS))
                    .await;
                let _ = cx.update(|cx: &mut App| {
                    if let Some(view) = this.upgrade() {
                        view.update(cx, |this, cx| {
                            this.ai_reveal_timer_active = false;
                            let mut more = false;
                            let mut active_ids = std::collections::HashSet::new();
                            for r_msg in &this.cached_render_messages {
                                let Some(ai) = r_msg.msg.extra.as_ref().and_then(|e| e.ai.as_ref()) else {
                                    continue;
                                };
                                let still_streaming = ai.streaming
                                    && !ai.final_chunk.unwrap_or(false)
                                    && (now_ms() - r_msg.msg.timestamp < ACTIVE_STREAM_WINDOW_MS);
                                if !still_streaming {
                                    this.ai_reveal.remove(&r_msg.msg.id);
                                    continue;
                                }
                                active_ids.insert(r_msg.msg.id.as_str());
                                if let Some(state) = this.ai_reveal.get_mut(&r_msg.msg.id) {
                                    if state.finished {
                                        continue;
                                    }
                                    let full = total_reveal_chars(&ai.blocks);
                                    if state.shown_chars < full {
                                        state.shown_chars = step_reveal_word(&ai.blocks, state.shown_chars);
                                        if state.shown_chars < full {
                                            more = true;
                                        }
                                    }
                                }
                            }
                            this.ai_reveal.retain(|id, _| active_ids.contains(id.as_str()));
                            if more {
                                Self::schedule_ai_reveal_tick(&mut this.ai_reveal_timer_active, cx);
                            }
                            cx.notify();
                        });
                    }
                });
            }
        })
        .detach();
    }

    /// Structured Meta AI / Muse response bubble rendering ordered blocks
    /// without remote image auto-loading or favicon fetches.
    #[allow(clippy::too_many_arguments)]
    pub(crate) fn render_ai_card(
        msg: &Message,
        ai: &AIResponseMeta,
        ai_reveal: &mut std::collections::HashMap<String, StreamRevealState>,
        ai_reveal_timer_active: &mut bool,
        base_url: &str,
        primary_color: Hsla,
        bubble_text: Rgba,
        chat_scale: u8,
        card_max_w: f32,
        cx: &mut Context<Self>,
    ) -> AnyElement {
        let theme = *cx.app_theme();
        let surface = cx.surface();
        let shape = cx.shape();
        let text_hsla: Hsla = bubble_text.into();
        let muted = text_hsla.opacity(0.68);
        let is_actively_streaming = ai.streaming && !ai.final_chunk.unwrap_or(false) && (now_ms() - msg.timestamp < ACTIVE_STREAM_WINDOW_MS);
        let has_active_status = ai.blocks.iter().any(|b| b.block_type == "status" && b.in_progress);
        let reduce_motion = cx.reduce_motion();

        let mut body = v_flex()
            .w_full()
            .min_w_0()
            .max_w(px(480.0_f32.min(card_max_w)))
            .gap_2p5();

        if ai.blocks.is_empty() {
            if is_actively_streaming {
                body = body.child(Self::render_ai_status_row("Thinking...", true, primary_color, muted, chat_scale));
            } else {
                body = body.child(
                    div()
                        .chat_text(0.875, 1.25, chat_scale)
                        .italic()
                        .text_color(muted)
                        .child(if msg.content.trim().is_empty() {
                            "[AI response]".to_string()
                        } else {
                            msg.content.clone()
                        }),
                );
            }
            return body.into_any_element();
        }

        let full_chars = total_reveal_chars(&ai.blocks);
        let reveal = update_reveal_cache(
            ai_reveal,
            &msg.id,
            full_chars,
            is_actively_streaming,
            reduce_motion,
        );
        if is_actively_streaming && !reduce_motion && !reveal.finished && reveal.shown_chars < full_chars {
            Self::schedule_ai_reveal_tick(ai_reveal_timer_active, cx);
        }
        let owned_blocks;
        let blocks_to_render: &[AIBlock] = if reveal.finished || reveal.shown_chars >= full_chars {
            &ai.blocks
        } else {
            owned_blocks = slice_ai_blocks(&ai.blocks, reveal.shown_chars);
            &owned_blocks
        };

        for (block_idx, block) in blocks_to_render.iter().enumerate() {
            body = body.child(Self::render_ai_block(
                msg,
                block_idx,
                block,
                base_url,
                primary_color,
                bubble_text,
                muted,
                is_actively_streaming,
                chat_scale,
                card_max_w,
                &theme,
                &surface,
                &shape,
                cx,
            ));
        }

        if is_actively_streaming && !has_active_status {
            body = body.child(Self::render_ai_status_row("Writing...", true, primary_color, muted, chat_scale));
        }

        body.into_any_element()
    }

    #[allow(clippy::too_many_arguments)]
    fn render_ai_block(
        msg: &Message,
        block_idx: usize,
        block: &AIBlock,
        base_url: &str,
        primary_color: Hsla,
        bubble_text: Rgba,
        muted: Hsla,
        is_actively_streaming: bool,
        chat_scale: u8,
        card_max_w: f32,
        theme: &ActiveTokens,
        surface: &wabot_core::theme::surface::SurfaceTokens,
        shape: &wabot_core::theme::shape::ShapeTokens,
        cx: &mut Context<Self>,
    ) -> AnyElement {
        match block.block_type.as_str() {
            "markdown" => {
                let safe = sanitize_ai_markdown(block.text.as_deref().unwrap_or_default());
                div()
                    .w_full()
                    .min_w_0()
                    .chat_text(0.875, 1.35, chat_scale)
                    .text_color(bubble_text)
                    .child(
                        gpui_component::text::TextView::markdown(
                            SharedString::from(format!("ai-md-{}-{}", msg.id, block_idx)),
                            safe,
                        )
                        .selectable(true)
                        .on_link_click(|url, _, _, cx| {
                            if is_safe_http_url(url.as_str()) {
                                cx.open_url(url.as_str());
                            }
                        }),
                    )
                    .into_any_element()
            }
            "code" => {
                let lang = block
                    .language
                    .as_deref()
                    .filter(|s| !s.trim().is_empty())
                    .unwrap_or("code")
                    .to_uppercase();
                let code = block.code.clone().unwrap_or_default();
                let code_for_copy = code.clone();
                v_flex()
                    .w_full()
                    .min_w_0()
                    .rounded(px(shape.radius_card.min(10.0)))
                    .border_1()
                    .border_color(surface.border.opacity(0.6))
                    .bg(theme.muted.opacity(0.45))
                    .overflow_hidden()
                    .child(
                        h_flex()
                            .items_center()
                            .justify_between()
                            .px_3()
                            .py_1()
                            .border_b_1()
                            .border_color(surface.border.opacity(0.45))
                            .bg(theme.muted.opacity(0.7))
                            .child(
                                div()
                                    .text_size(px(10.0))
                                    .font_weight(FontWeight::BOLD)
                                    .text_color(muted)
                                    .child(lang),
                            )
                            .child(
                                div()
                                    .id(SharedString::from(format!("ai-copy-{}-{}", msg.id, block_idx)))
                                    .cursor_pointer()
                                    .text_size(px(10.0))
                                    .text_color(muted)
                                    .hover(move |s| s.text_color(primary_color))
                                    .child("Copy")
                                    .on_mouse_down(MouseButton::Left, cx.listener(move |_, _, _, cx| {
                                        cx.stop_propagation();
                                        cx.write_to_clipboard(ClipboardItem::new_string(code_for_copy.clone()));
                                        toast::success("Copied to clipboard", cx);
                                    })),
                            ),
                    )
                    .child(
                        div()
                            .id(SharedString::from(format!("ai-code-{}-{}", msg.id, block_idx)))
                            .w_full()
                            .min_w_0()
                            .overflow_x_scroll()
                            .px_3()
                            .py_2()
                            .child(
                                v_flex()
                                    .font_family(wabot_core::theme::manager::MONO_FONT_FAMILY)
                                    .chat_text(0.75, 1.2, chat_scale)
                                    .text_color(bubble_text)
                                    .children(render_mono_lines(&code)),
                            ),
                    )
                    .into_any_element()
            }
            "table" => Self::render_ai_table(
                &msg.id,
                block_idx,
                &block.rows,
                surface,
                shape,
                theme,
                bubble_text,
                chat_scale,
                480.0_f32.min(card_max_w),
            ),
            "latex" => div()
                .id(SharedString::from(format!("ai-latex-{}-{}", msg.id, block_idx)))
                .w_full()
                .min_w_0()
                .overflow_x_scroll()
                .px_3()
                .py_2()
                .rounded(px(shape.radius_card.min(10.0)))
                .border_1()
                .border_color(surface.border.opacity(0.5))
                .bg(theme.muted.opacity(0.35))
                .child(
                    v_flex()
                        .font_family(wabot_core::theme::manager::MONO_FONT_FAMILY)
                        .chat_text(0.75, 1.2, chat_scale)
                        .text_color(bubble_text)
                        .children(render_mono_lines(block.latex.as_deref().unwrap_or_default())),
                )
                .into_any_element(),
            "images" => Self::render_ai_images(msg, &block.images, base_url, primary_color, muted, shape, theme, card_max_w, cx),
            "sources" => Self::render_ai_sources(&msg.id, block_idx, &block.sources, primary_color, bubble_text, muted, surface, shape, theme, chat_scale, cx),
            "status" => Self::render_ai_status_row(
                block.title.as_deref().unwrap_or("Thinking..."),
                block.in_progress && is_actively_streaming,
                primary_color,
                muted,
                chat_scale,
            ),
            "divider" => div()
                .w_full()
                .h(px(1.0))
                .bg(surface.border.opacity(0.5))
                .into_any_element(),
            _ => div().into_any_element(),
        }
    }

    #[allow(clippy::too_many_arguments)]
    fn render_ai_table(
        msg_id: &str,
        block_idx: usize,
        rows: &[AITableRow],
        surface: &wabot_core::theme::surface::SurfaceTokens,
        shape: &wabot_core::theme::shape::ShapeTokens,
        theme: &ActiveTokens,
        bubble_text: Rgba,
        chat_scale: u8,
        table_max_w: f32,
    ) -> AnyElement {
        let col_widths = ai_table_column_widths(rows, table_max_w, chat_scale);
        if col_widths.is_empty() {
            return div().into_any_element();
        }
        let total_w: f32 = col_widths.iter().sum();
        div()
            .id(SharedString::from(format!("ai-table-{msg_id}-{block_idx}")))
            .w_full()
            .min_w_0()
            .overflow_x_scroll()
            .rounded(px(shape.radius_card.min(10.0)))
            .border_1()
            .border_color(surface.border.opacity(0.6))
            .child(
                v_flex().w(px(total_w)).children(rows.iter().enumerate().map(|(ri, row)| {
                    h_flex()
                        .w(px(total_w))
                        .items_stretch()
                        .when(ri > 0, |el| el.border_t_1().border_color(surface.border.opacity(0.4)))
                        .when(row.is_header, |el| el.bg(theme.muted.opacity(0.55)))
                        .children(col_widths.iter().enumerate().map(|(ci, &col_w)| {
                            let cell = row.cells.get(ci).map(String::as_str).unwrap_or("");
                            div()
                                .w(px(col_w))
                                .min_w(px(col_w))
                                .max_w(px(col_w))
                                .flex_shrink_0()
                                .px_2p5()
                                .py_1p5()
                                .when(ci > 0, |el| el.border_l_1().border_color(surface.border.opacity(0.35)))
                                .chat_text(0.78, 1.25, chat_scale)
                                .when(row.is_header, |el| el.font_weight(FontWeight::BOLD))
                                .text_color(bubble_text)
                                .child(cell.to_string())
                        }))
                })),
            )
            .into_any_element()
    }

    #[allow(clippy::too_many_arguments)]
    fn render_ai_images(
        msg: &Message,
        images: &[AIImage],
        base_url: &str,
        primary_color: Hsla,
        muted: Hsla,
        shape: &wabot_core::theme::shape::ShapeTokens,
        theme: &ActiveTokens,
        card_max_w: f32,
        cx: &mut Context<Self>,
    ) -> AnyElement {
        let single = images.len() == 1;
        let base_w: f32 = if single { 280.0 } else { 180.0 };
        let base_h: f32 = if single { 210.0 } else { 140.0 };
        let tile_w = base_w.min(card_max_w);
        let tile_h = base_h * (tile_w / base_w);
        let mut row = h_flex().w_full().min_w_0().flex_wrap().gap_2();
        for (idx, image) in images.iter().enumerate() {
            let local_url = image
                .url
                .as_deref()
                .filter(|u| u.starts_with("/media/") || u.starts_with("/api/media/"))
                .map(|u| resolve_media_url(u, base_url));
            if let Some(full_url) = local_url {
                let click_url = full_url.clone();
                let open_msg = msg.clone();
                let open_chat = msg.chat_id.clone();
                row = row.child(
                    div()
                        .id(SharedString::from(format!("ai-img-{}-{}", msg.id, idx)))
                        .w(px(tile_w))
                        .h(px(tile_h))
                        .rounded(px(shape.radius_card.min(10.0)))
                        .overflow_hidden()
                        .cursor_pointer()
                        .bg(theme.muted.opacity(0.35))
                        .on_mouse_down(MouseButton::Left, cx.listener(move |this, _, _, cx| {
                            cx.stop_propagation();
                            this.open_preview(click_url.clone(), Some((open_chat.clone(), open_msg.clone())), cx);
                        }))
                        .child(
                            img(full_url)
                                .id(SharedString::from(format!("ai-img-el-{}-{}", msg.id, idx)))
                                .w(px(tile_w))
                                .h(px(tile_h))
                                .object_fit(ObjectFit::Cover),
                        ),
                );
            } else {
                let is_generating = image.status.as_deref() == Some("GENERATING");
                let label = if is_generating {
                    image
                        .status_text
                        .as_deref()
                        .filter(|s| !s.trim().is_empty())
                        .unwrap_or("Generating image...")
                } else {
                    "Image unavailable"
                };
                row = row.child(
                    h_flex()
                        .w(px(tile_w))
                        .h(px(72.0))
                        .px_3()
                        .gap_2()
                        .items_center()
                        .justify_center()
                        .rounded(px(shape.radius_card.min(10.0)))
                        .bg(theme.muted.opacity(0.4))
                        .when(is_generating, |el| el.child(Spinner::new().color(primary_color)))
                        .child(div().text_xs().italic().text_color(muted).child(label.to_string())),
                );
            }
        }
        row.into_any_element()
    }

    #[allow(clippy::too_many_arguments)]
    fn render_ai_sources(
        msg_id: &str,
        block_idx: usize,
        sources: &[AISource],
        primary_color: Hsla,
        bubble_text: Rgba,
        muted: Hsla,
        surface: &wabot_core::theme::surface::SurfaceTokens,
        shape: &wabot_core::theme::shape::ShapeTokens,
        theme: &ActiveTokens,
        chat_scale: u8,
        cx: &mut Context<Self>,
    ) -> AnyElement {
        let valid: Vec<&AISource> = sources.iter().filter(|s| is_safe_http_url(&s.url)).collect();
        if valid.is_empty() {
            return div().into_any_element();
        }
        let hover_bg = theme.muted.opacity(0.75);
        v_flex()
            .w_full()
            .min_w_0()
            .gap_1p5()
            .pt_1()
            .child(
                div()
                    .text_size(px(11.0))
                    .font_weight(FontWeight::BOLD)
                    .text_color(muted)
                    .child("Sources"),
            )
            .children(valid.into_iter().enumerate().map(|(si, src)| {
                let url = src.url.clone();
                let label = src
                    .name
                    .as_deref()
                    .filter(|s| !s.trim().is_empty())
                    .map(str::to_string)
                    .unwrap_or_else(|| source_host(&src.url));
                let host = source_host(&src.url);
                h_flex()
                    .id(SharedString::from(format!("ai-src-{msg_id}-{block_idx}-{si}")))
                    .w_full()
                    .min_w_0()
                    .items_center()
                    .gap_2()
                    .px_2p5()
                    .py_1p5()
                    .rounded(px(shape.radius_button.min(8.0)))
                    .border_1()
                    .border_color(surface.border.opacity(0.45))
                    .bg(theme.muted.opacity(0.35))
                    .cursor_pointer()
                    .hover(move |s| s.bg(hover_bg))
                    .on_mouse_down(MouseButton::Left, cx.listener(move |_, _, _, cx| {
                        cx.stop_propagation();
                        if is_safe_http_url(&url) {
                            cx.open_url(&url);
                        }
                    }))
                    .child(svg().data(GLOBE_SVG).size(px(14.0)).flex_shrink_0().text_color(primary_color))
                    .child(
                        v_flex()
                            .flex_1()
                            .min_w_0()
                            .child(
                                div()
                                    .chat_text(0.78, 1.2, chat_scale)
                                    .font_weight(FontWeight::MEDIUM)
                                    .text_color(bubble_text)
                                    .overflow_hidden()
                                    .text_ellipsis()
                                    .whitespace_nowrap()
                                    .child(label),
                            )
                            .child(
                                div()
                                    .text_size(px(10.5))
                                    .text_color(muted)
                                    .overflow_hidden()
                                    .text_ellipsis()
                                    .whitespace_nowrap()
                                    .child(
                                        src.subtitle
                                            .as_deref()
                                            .filter(|s| !s.trim().is_empty())
                                            .map(str::to_string)
                                            .unwrap_or(host),
                                    ),
                            ),
                    )
            }))
            .into_any_element()
    }

    fn render_ai_status_row(
        title: &str,
        spinning: bool,
        primary_color: Hsla,
        muted: Hsla,
        chat_scale: u8,
    ) -> AnyElement {
        h_flex()
            .items_center()
            .gap_2()
            .py_0p5()
            .when(spinning, |el| el.child(Spinner::new().color(primary_color)))
            .child(
                div()
                    .chat_text(0.78, 1.2, chat_scale)
                    .italic()
                    .text_color(muted)
                    .child(title.to_string()),
            )
            .into_any_element()
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn sanitize_ai_markdown_blocks_remote_images_and_unsafe_links() {
        let input = "Look ![cat](https://evil.example/a.png) and ![](https://evil.example/b.png)\n\
                     Click [bad](javascript:alert(1)) or [ok](https://example.com)\n\
                     Keep [plain] text before [also-bad](data:text/html,hi)\n\
                     ```md\n![keep](https://example.com/in-code.png)\n```";
        let got = sanitize_ai_markdown(input);
        assert!(got.contains("[Image: cat]"));
        assert!(got.contains("[Image omitted]"));
        assert!(!got.contains("evil.example"));
        assert!(got.contains("Click bad or [ok](https://example.com)"), "got: {got}");
        assert!(got.contains("Keep [plain] text before also-bad"), "got: {got}");
        assert!(!got.contains("javascript:"));
        assert!(!got.contains("data:text/html"));
        assert!(got.contains("![keep](https://example.com/in-code.png)"));
    }

    fn md_block(text: &str) -> AIBlock {
        AIBlock {
            block_type: "markdown".into(),
            text: Some(text.into()),
            ..Default::default()
        }
    }

    #[test]
    fn stream_reveal_advances_utf8_words_without_replaying_and_caps_lag() {
        let blocks = vec![md_block("Halo dunia — test")];
        let s0 = update_stream_reveal(None, 17, true, false);
        assert_eq!(s0.shown_chars, 0);
        let s1 = step_reveal_word(&blocks, s0.shown_chars);
        assert_eq!(s1, 4); // "Halo"
        let s2 = step_reveal_word(&blocks, s1);
        assert_eq!(s2, 10); // "Halo dunia"

        // Next edit grows from 17 to 60 (delta=43): max lag is previous delta (17),
        // so shown jumps forward to 60 - 17 = 43 and never falls backwards.
        let grown = update_stream_reveal(
            Some(StreamRevealState { shown_chars: s2, last_full_chars: 17, last_delta_chars: 17, finished: false }),
            60,
            true,
            false,
        );
        assert_eq!(grown.shown_chars, 43);

        // Finished or reduced motion immediately shows all text and stays finished.
        let done = update_stream_reveal(Some(grown), 60, false, false);
        assert!(done.finished);
        assert_eq!(done.shown_chars, 60);
        let reduced = update_stream_reveal(None, 60, true, true);
        assert!(reduced.finished);
        assert_eq!(reduced.shown_chars, 60);
    }

    #[test]
    fn close_unclosed_markdown_keeps_partial_stream_valid() {
        assert_eq!(close_unclosed_markdown("```rs\nfn main()"), "```rs\nfn main()\n```");
        assert_eq!(close_unclosed_markdown("~~~\nhello\n"), "~~~\nhello\n~~~");
        assert_eq!(close_unclosed_markdown("Use `code"), "Use `code`");
        assert_eq!(close_unclosed_markdown("This is **bold"), "This is **bold**");
        assert_eq!(close_unclosed_markdown("* bullet item"), "* bullet item");
        assert_eq!(close_unclosed_markdown("`ok` and **done**"), "`ok` and **done**");
    }

    #[test]
    fn slice_ai_blocks_respects_budget_and_keeps_status() {
        let blocks = vec![
            md_block("Hello world"),
            AIBlock { block_type: "code".into(), code: Some("let x = 1;".into()), ..Default::default() },
            AIBlock { block_type: "status".into(), title: Some("Writing...".into()), in_progress: true, ..Default::default() },
        ];
        let sliced = slice_ai_blocks(&blocks, 5);
        assert_eq!(sliced.len(), 2);
        assert_eq!(sliced[0].text.as_deref(), Some("Hello"));
        assert_eq!(sliced[1].block_type, "status");
    }

    #[test]
    fn reveal_cache_prunes_finished_answers_and_never_replays() {
        let mut cache = std::collections::HashMap::new();
        let active = update_reveal_cache(&mut cache, "m1", 20, true, false);
        assert!(!active.finished);
        assert!(cache.contains_key("m1"));

        // Once finished, the entry is pruned and renders full text immediately.
        let done = update_reveal_cache(&mut cache, "m1", 20, false, false);
        assert!(done.finished);
        assert_eq!(done.shown_chars, 20);
        assert!(!cache.contains_key("m1"));

        // Rendering a finished history message or under reduced motion never inserts.
        let hist = update_reveal_cache(&mut cache, "hist", 50, false, false);
        assert_eq!(hist.shown_chars, 50);
        let rm = update_reveal_cache(&mut cache, "rm", 50, true, true);
        assert_eq!(rm.shown_chars, 50);
        assert!(cache.is_empty());
    }

    #[test]
    fn table_column_widths_align_fill_cap_and_handle_ragged_rows() {
        assert!(ai_table_column_widths(&[], 400.0, 100).is_empty());

        // Narrow 2-column table expands proportionally to fill the card width minus 2px border.
        let narrow = vec![
            AITableRow { is_header: true, cells: vec!["A".into(), "B".into()] },
            AITableRow { is_header: false, cells: vec!["1".into(), "2".into()] },
        ];
        let narrow_w = ai_table_column_widths(&narrow, 400.0, 100);
        assert_eq!(narrow_w.len(), 2);
        let narrow_sum: f32 = narrow_w.iter().sum();
        assert!((narrow_sum - 398.0).abs() < 0.01);
        assert!(narrow_w[0] >= AI_TABLE_MIN_COL_W && narrow_w[1] >= AI_TABLE_MIN_COL_W);

        // Ragged rows + very long cell: column count follows max row length, long cell caps at 220px,
        // and total width exceeds a narrow card so horizontal scrolling engages.
        let ragged = vec![
            AITableRow { is_header: true, cells: vec!["Nama kolom satu".into(), "Nama kolom dua".into()] },
            AITableRow {
                is_header: false,
                cells: vec![
                    "Isi contoh A".into(),
                    "Isi contoh B".into(),
                    "Isi contoh C yang sangat panjang sekali sehingga harus dibungkus".into(),
                ],
            },
        ];
        let ragged_w = ai_table_column_widths(&ragged, 320.0, 100);
        assert_eq!(ragged_w.len(), 3);
        assert_eq!(ragged_w[2], AI_TABLE_MAX_COL_W);
        assert!(ragged_w.iter().sum::<f32>() > 320.0);
        assert!(ragged_w[0] > AI_TABLE_MIN_COL_W);
        assert!(ragged_w[1] > AI_TABLE_MIN_COL_W);
    }
}
