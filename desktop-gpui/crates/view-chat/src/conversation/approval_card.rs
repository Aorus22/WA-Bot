use crate::*;
use wabot_backend_client::dto::{
    is_allow_kind, is_deny_kind, ApprovalDecisionRequest, BotApproval, DENY_ONLY_NOTE,
    NO_OPTIONS_NOTE,
};
use wabot_core::theme::color::{blend_over, ensure_min_contrast};
use wabot_core::theme::surface::SurfaceExt;

/// Contrast-checked label and icon colors for the approval card.
/// Colors that already meet the target ratio are returned unchanged.
#[derive(Debug, Clone, Copy)]
pub(crate) struct ApprovalColors {
    pub(crate) status_danger: Hsla,
    pub(crate) attention_fg: Hsla,
    pub(crate) allow_fg: Hsla,
    pub(crate) deny_fg: Hsla,
    pub(crate) neutral_fg: Hsla,
    pub(crate) icon_fg: Hsla,
    pub(crate) muted_fg: Hsla,
}

pub(crate) fn neutral_button_fill(theme: ActiveTokens, buttons_active: bool) -> (Hsla, f32) {
    let base_alpha = (theme.muted.a * 0.65).max(0.08);
    let alpha = if buttons_active { base_alpha } else { base_alpha * 0.55 };
    (theme.muted.opacity(alpha), alpha)
}

pub(crate) fn approval_colors(theme: ActiveTokens, card_bg: Hsla) -> ApprovalColors {
    let bg = Hsla { a: 1.0, ..card_bg };
    let ensure_tinted = |fg: Hsla, a_rest: f32, a_hover: f32| {
        let c = ensure_min_contrast(fg, blend_over(fg, bg, a_rest), 4.5);
        ensure_min_contrast(c, blend_over(fg, bg, a_hover), 4.5)
    };
    let (_, neutral_alpha) = neutral_button_fill(theme, true);
    ApprovalColors {
        status_danger: ensure_min_contrast(theme.destructive, bg, 4.5),
        attention_fg: ensure_min_contrast(
            theme.destructive,
            blend_over(theme.destructive, bg, 0.12),
            4.5,
        ),
        allow_fg: ensure_tinted(theme.primary, 0.14, 0.22),
        deny_fg: ensure_tinted(theme.destructive, 0.14, 0.22),
        neutral_fg: ensure_min_contrast(
            theme.foreground,
            blend_over(theme.muted, bg, neutral_alpha),
            4.5,
        ),
        icon_fg: ensure_min_contrast(theme.primary, bg, 3.0),
        muted_fg: ensure_min_contrast(theme.muted_foreground, bg, 4.5),
    }
}

/// Accidental-click guard duration after an approval card swaps or updates.
pub(crate) const APPROVAL_GUARD_MS: u64 = 500;

const SHIELD_SVG: &[u8] = br#"<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M20 13c0 5-3.5 7.5-7.66 8.95a1 1 0 0 1-.67-.01C7.5 20.5 4 18 4 13V6a1 1 0 0 1 1-1c2 0 4.5-1.2 6.24-2.72a1.17 1.17 0 0 1 1.52 0C14.51 3.81 17 5 19 5a1 1 0 0 1 1 1z"/></svg>"#;
const PLUG_SVG: &[u8] = br#"<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 22v-5"/><path d="M9 8V2"/><path d="M15 8V2"/><path d="M18 8v5a4 4 0 0 1-4 4h-4a4 4 0 0 1-4-4V8Z"/></svg>"#;
const SMARTPHONE_SVG: &[u8] = br#"<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect width="14" height="20" x="5" y="2" rx="2" ry="2"/><path d="M12 18h.01"/></svg>"#;
const BROWSER_SVG: &[u8] = br#"<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect width="20" height="16" x="2" y="4" rx="2"/><path d="M2 8h20"/><path d="M6 6h.01"/><path d="M10 6h.01"/></svg>"#;
const ALERT_SVG: &[u8] = br#"<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m21.73 18-8-14a2 2 0 0 0-3.48 0l-8 14A2 2 0 0 0 4 21h16a2 2 0 0 0 1.73-3Z"/><path d="M12 9v4"/><path d="M12 17h.01"/></svg>"#;

fn icon_for_payload_type(payload_type: &str) -> &'static [u8] {
    match payload_type {
        "connector" => PLUG_SVG,
        "network" => GLOBE_SVG,
        "device" => SMARTPHONE_SVG,
        "browser_action" | "browser_task_confirmation" => BROWSER_SVG,
        "outgoing_media" => IMAGE_SVG,
        _ => SHIELD_SVG,
    }
}

fn format_expiry(expires_at_ms: i64) -> Option<String> {
    if expires_at_ms <= 0 {
        return None;
    }
    let dt = chrono::DateTime::from_timestamp_millis(expires_at_ms)?.with_timezone(&chrono::Local);
    Some(format!("Expires {}", dt.format("%H:%M")))
}

fn format_size(bytes: i64) -> String {
    if bytes <= 0 {
        return String::new();
    }
    if bytes < 1024 {
        format!("{bytes} B")
    } else if bytes < 1024 * 1024 {
        format!("{:.1} KB", bytes as f64 / 1024.0)
    } else {
        format!("{:.1} MB", bytes as f64 / (1024.0 * 1024.0))
    }
}

/// Re-arms the 500 ms guard and returns a new timer generation whenever the
/// shown card or its content changes, even if an earlier timer is still running.
pub(crate) fn arm_guard_on_change(
    new_key: String,
    cur_key: &mut String,
    cur_since: &mut Option<wabot_core::runtime::Instant>,
    cur_gen: &mut u64,
    now: wabot_core::runtime::Instant,
) -> Option<u64> {
    if *cur_key == new_key {
        return None;
    }
    *cur_key = new_key;
    *cur_since = Some(now);
    *cur_gen = cur_gen.wrapping_add(1);
    Some(*cur_gen)
}
/// Checks whether a click is still within the 500 ms accidental-click guard.
pub(crate) fn is_click_guarded(
    since: Option<wabot_core::runtime::Instant>,
    now: wabot_core::runtime::Instant,
) -> bool {
    since.is_some_and(|t| now.saturating_duration_since(t) < std::time::Duration::from_millis(APPROVAL_GUARD_MS))
}

impl ChatView {
    /// Pinned approval card directly above the composer when the open Muse chat
    /// has active HITL approval requests.
    pub(crate) fn render_approval_card(
        &mut self,
        active_chat: &Chat,
        cx: &mut Context<Self>,
    ) -> Option<AnyElement> {
        if !cx.has_global::<ChatStore>() {
            return None;
        }
        let approvals: Vec<BotApproval> = ChatStore::global(cx)
            .approvals_for_chat(&active_chat.id)
            .into_iter()
            .cloned()
            .collect();
        if approvals.is_empty() {
            self.approval_index = 0;
            self.approval_guard_key.clear();
            self.approval_guard_since = None;
            return None;
        }

        let total = approvals.len();
        if self.approval_index >= total {
            self.approval_index = total - 1;
        }
        let approval = &approvals[self.approval_index];
        let assistant_name = if active_chat.name.trim().is_empty() {
            "Muse".to_string()
        } else {
            active_chat.name.clone()
        };

        // Re-arm the 500 ms accidental-click guard whenever the shown card or content changes,
        // even if a previous guard timer is still running.
        let key = approval.guard_key();
        let now = wabot_core::runtime::Instant::now();
        if let Some(gen) = arm_guard_on_change(
            key,
            &mut self.approval_guard_key,
            &mut self.approval_guard_since,
            &mut self.approval_guard_gen,
            now,
        ) {
            cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
                let cx = cx.clone();
                async move {
                    cx.background_executor()
                        .timer(std::time::Duration::from_millis(APPROVAL_GUARD_MS + 20))
                        .await;
                    let _ = cx.update(|cx: &mut App| {
                        if let Some(view) = this.upgrade() {
                            view.update(cx, |this, cx| {
                                if this.approval_guard_gen == gen {
                                    cx.notify();
                                }
                            });
                        }
                    });
                }
            })
            .detach();
        }
        let guarded = is_click_guarded(self.approval_guard_since, now);
        let buttons_active = approval.buttons_enabled() && !guarded;

        let theme = *cx.app_theme();
        let surface = cx.surface();
        let shape = cx.shape();
        let text_color = theme.foreground;
        let danger = theme.destructive;
        let primary = theme.primary;
        let border = surface.border;
        let card_bg = surface.popover;
        let colors = approval_colors(theme, card_bg);
        let muted = colors.muted_fg;

        let title = approval.display_title(&assistant_name);
        let secondary_question = approval.secondary_question(&assistant_name);
        let status_note = approval.status_note();
        let expiry_text = format_expiry(approval.expires_at_ms);

        let mut details = v_flex().gap_1p5();
        if let Some(q) = secondary_question {
            details = details.child(
                div()
                    .text_xs()
                    .font_weight(FontWeight::MEDIUM)
                    .text_color(text_color)
                    .child(q),
            );
        }
        if !approval.attention_label.is_empty() {
            details = details.child(
                h_flex()
                    .items_center()
                    .gap_1p5()
                    .px_2p5()
                    .py_1()
                    .rounded(px(shape.radius_button.min(8.0)))
                    .bg(danger.opacity(0.12))
                    .child(svg().data(ALERT_SVG).size(px(14.0)).text_color(colors.attention_fg).flex_shrink_0())
                    .child(div().text_xs().font_weight(FontWeight::MEDIUM).text_color(colors.attention_fg).child(approval.attention_label.clone())),
            );
        }
        for line in [
            &approval.summary_title,
            &approval.purpose_summary,
            &approval.scope_summary,
            &approval.review_text,
            &approval.rich_explanation,
            &approval.permission_caption,
        ] {
            if !line.trim().is_empty() {
                details = details.child(
                    div()
                        .text_xs()
                        .text_color(text_color.opacity(0.88))
                        .child(wabot_backend_client::dto::replace_assistant(line, &assistant_name)),
                );
            }
        }
        if !approval.host.is_empty() || !approval.method.is_empty() || !approval.policy_subject.is_empty() {
            let mut host_line = String::new();
            if !approval.method.is_empty() {
                host_line.push_str(&approval.method);
                host_line.push(' ');
            }
            if !approval.host.is_empty() {
                host_line.push_str(&approval.host);
            }
            if !host_line.trim().is_empty() {
                details = details.child(
                    div()
                        .text_xs()
                        .font_family(wabot_core::theme::manager::MONO_FONT_FAMILY)
                        .text_color(text_color)
                        .child(host_line.trim().to_string()),
                );
            }
            if !approval.policy_subject.is_empty() {
                details = details.child(div().text_xs().text_color(muted).child(approval.policy_subject.clone()));
            }
        }
        if !approval.payload_preview.is_empty() {
            details = details.child(
                div()
                    .w_full()
                    .px_2p5()
                    .py_1p5()
                    .rounded(px(6.0))
                    .bg(theme.muted.opacity(0.5))
                    .font_family(wabot_core::theme::manager::MONO_FONT_FAMILY)
                    .text_xs()
                    .text_color(text_color)
                    .child(approval.payload_preview.clone()),
            );
        }
        for row in &approval.detail_rows {
            details = details.child(
                h_flex()
                    .items_start()
                    .gap_2()
                    .text_xs()
                    .child(div().w(px(110.0)).flex_shrink_0().text_color(muted).child(row.label.clone()))
                    .child(div().flex_1().min_w_0().text_color(text_color).child(row.value.clone())),
            );
        }
        for blk in &approval.preview_blocks {
            let mut bcol = v_flex()
                .w_full()
                .gap_1()
                .px_2p5()
                .py_1p5()
                .rounded(px(6.0))
                .bg(theme.muted.opacity(0.35));
            if !blk.label.is_empty() {
                bcol = bcol.child(div().text_size(px(10.5)).font_weight(FontWeight::BOLD).text_color(muted).child(blk.label.clone()));
            }
            match blk.block_type.as_str() {
                "text" if !blk.text.is_empty() => {
                    bcol = bcol.child(div().text_xs().text_color(text_color).child(blk.text.clone()));
                }
                "fields" => {
                    for row in &blk.rows {
                        bcol = bcol.child(
                            h_flex()
                                .gap_2()
                                .text_xs()
                                .child(div().w(px(100.0)).flex_shrink_0().text_color(muted).child(row.label.clone()))
                                .child(div().flex_1().min_w_0().text_color(text_color).child(row.value.clone())),
                        );
                    }
                }
                "list" => {
                    for item in &blk.items {
                        bcol = bcol.child(div().text_xs().text_color(text_color).child(format!("• {item}")));
                    }
                }
                "links" => {
                    for link in &blk.links {
                        let line = if link.label.is_empty() {
                            link.url.clone()
                        } else {
                            format!("{}: {}", link.label, link.url)
                        };
                        bcol = bcol.child(div().text_xs().text_color(text_color).child(line));
                    }
                }
                "attachments" => {
                    for att in &blk.attachments {
                        let sz = format_size(att.size_bytes);
                        let line = if sz.is_empty() {
                            format!("{} ({})", att.file_name, att.kind)
                        } else {
                            format!("{} ({}, {})", att.file_name, att.kind, sz)
                        };
                        bcol = bcol.child(div().text_xs().text_color(text_color).child(line));
                    }
                }
                _ => {}
            }
            details = details.child(bcol);
        }
        if approval.deny_only {
            details = details.child(
                div()
                    .w_full()
                    .px_2p5()
                    .py_1p5()
                    .rounded(px(6.0))
                    .bg(danger.opacity(0.08))
                    .text_xs()
                    .text_color(text_color)
                    .child(DENY_ONLY_NOTE),
            );
        } else if approval.options.is_empty() && approval.state == "pending" {
            details = details.child(
                div()
                    .w_full()
                    .px_2p5()
                    .py_1p5()
                    .rounded(px(6.0))
                    .bg(theme.muted.opacity(0.45))
                    .text_xs()
                    .text_color(text_color)
                    .child(NO_OPTIONS_NOTE),
            );
        }
        if !approval.footer.is_empty() {
            details = details.child(div().text_size(px(11.0)).text_color(muted).child(approval.footer.clone()));
        }
        if let Some(exp) = expiry_text {
            details = details.child(div().text_size(px(11.0)).text_color(muted).child(exp));
        }

        let ordered_opts = approval.sorted_options();
        let approval_id = approval.approval_id.clone();
        let editable = approval.editable_message_available;
        let revision = approval.message_revision;

        let header = h_flex()
            .items_center()
            .justify_between()
            .gap_2()
            .child(
                h_flex()
                    .items_center()
                    .gap_2()
                    .flex_1()
                    .min_w_0()
                    .child(
                        svg()
                            .data(icon_for_payload_type(&approval.payload_type))
                            .size(px(16.0))
                            .text_color(colors.icon_fg)
                            .flex_shrink_0(),
                    )
                    .child(
                        div()
                            .flex_1()
                            .min_w_0()
                            .text_sm()
                            .font_weight(FontWeight::BOLD)
                            .text_color(text_color)
                            .child(title),
                    ),
            )
            .children((total > 1).then(|| {
                let idx = self.approval_index;
                h_flex()
                    .items_center()
                    .gap_1()
                    .flex_shrink_0()
                    .child(
                        div()
                            .id("approval-prev")
                            .px_1p5()
                            .py_0p5()
                            .rounded(px(6.0))
                            .cursor_pointer()
                            .hover(|s| s.bg(theme.muted))
                            .text_xs()
                            .text_color(if idx > 0 { text_color } else { muted.opacity(0.4) })
                            .child("‹")
                            .on_mouse_down(MouseButton::Left, cx.listener(move |this, _, _, cx| {
                                cx.stop_propagation();
                                if this.approval_index > 0 {
                                    this.approval_index -= 1;
                                    cx.notify();
                                }
                            })),
                    )
                    .child(
                        div()
                            .text_xs()
                            .text_color(muted)
                            .child(format!("{} of {total}", idx + 1)),
                    )
                    .child(
                        div()
                            .id("approval-next")
                            .px_1p5()
                            .py_0p5()
                            .rounded(px(6.0))
                            .cursor_pointer()
                            .hover(|s| s.bg(theme.muted))
                            .text_xs()
                            .text_color(if idx + 1 < total { text_color } else { muted.opacity(0.4) })
                            .child("›")
                            .on_mouse_down(MouseButton::Left, cx.listener(move |this, _, _, cx| {
                                cx.stop_propagation();
                                if this.approval_index + 1 < total {
                                    this.approval_index += 1;
                                    cx.notify();
                                }
                            })),
                    )
            }));

        let buttons = h_flex()
            .flex_wrap()
            .items_center()
            .gap_2()
            .children(ordered_opts.into_iter().enumerate().map(|(oi, opt)| {
                let deny = is_deny_kind(&opt.kind);
                let allow = is_allow_kind(&opt.kind);
                let id_for_click = approval_id.clone();
                let kind_for_click = opt.kind.clone();
                let scope_for_click = opt.always_scope.clone();
                let (bg, fg, border_c, hover_bg) = if deny {
                    (
                        danger.opacity(if buttons_active { 0.14 } else { 0.06 }),
                        colors.deny_fg,
                        colors.deny_fg.opacity(if buttons_active { 0.4 } else { 0.18 }),
                        danger.opacity(0.22),
                    )
                } else if allow {
                    (
                        primary.opacity(if buttons_active { 0.14 } else { 0.06 }),
                        colors.allow_fg,
                        colors.allow_fg.opacity(if buttons_active { 0.4 } else { 0.18 }),
                        primary.opacity(0.22),
                    )
                } else {
                    let (nbg, na) = neutral_button_fill(theme, buttons_active);
                    (
                        nbg,
                        colors.neutral_fg,
                        border.opacity(if buttons_active { 0.9 } else { 0.45 }),
                        theme.muted.opacity((na + 0.08).min(0.85)),
                    )
                };
                div()
                    .id(SharedString::from(format!("approval-btn-{approval_id}-{oi}")))
                    .px_3()
                    .py_1p5()
                    .rounded(px(shape.radius_button.min(8.0)))
                    .border_1()
                    .border_color(border_c)
                    .bg(bg)
                    .text_xs()
                    .font_weight(FontWeight::SEMIBOLD)
                    .text_color(fg.opacity(if buttons_active { 1.0 } else { 0.5 }))
                    .when(buttons_active, |el| el.cursor_pointer().hover(move |s| s.bg(hover_bg)))
                    .on_mouse_down(MouseButton::Left, cx.listener(move |this, _, _, cx| {
                        cx.stop_propagation();
                        if !buttons_active {
                            return;
                        }
                        if is_click_guarded(this.approval_guard_since, wabot_core::runtime::Instant::now()) {
                            return;
                        }
                        let req = ApprovalDecisionRequest {
                            decision: kind_for_click.clone(),
                            always_scope: scope_for_click.clone(),
                            message_revision: if editable && allow { Some(revision) } else { None },
                        };
                        this.submit_approval_decision(id_for_click.clone(), req, cx);
                    }))
                    .child(opt.label_text.clone())
            }));

        let max_scroll_y = self.approval_scroll.max_offset().y.max(Pixels::ZERO);
        let has_more_below =
            max_scroll_y > px(2.0) && -self.approval_scroll.offset().y < max_scroll_y - px(2.0);
        let scroll_handle = self.approval_scroll.clone();

        Some(
            v_flex()
                .mx_3()
                .mb_2()
                .p_3()
                .gap_2()
                .rounded(px(shape.radius_card.min(12.0)))
                .border_1()
                .border_color(border)
                .bg(card_bg)
                .shadow_sm()
                .child(header)
                .children(status_note.map(|note| {
                    div()
                        .text_xs()
                        .font_weight(FontWeight::MEDIUM)
                        .text_color(if approval.state == "expired" || !approval.error.is_empty() {
                            colors.status_danger
                        } else {
                            muted
                        })
                        .child(note)
                }))
                .child(
                    div()
                        .relative()
                        .child(
                            div()
                                .id(SharedString::from(format!("approval-scroll-{approval_id}")))
                                .track_scroll(&scroll_handle)
                                .max_h(px(220.0))
                                .overflow_y_scroll()
                                .on_scroll(cx.listener(|_, _, _, cx| cx.notify()))
                                .child(details),
                        )
                        .children(has_more_below.then(|| {
                            div()
                                .absolute()
                                .left_0()
                                .right_0()
                                .bottom_0()
                                .h(px(28.0))
                                .bg(gpui::linear_gradient(
                                    180.0,
                                    gpui::linear_color_stop(card_bg.opacity(0.0), 0.0),
                                    gpui::linear_color_stop(card_bg, 1.0),
                                ))
                        })),
                )
                .children(has_more_below.then(|| {
                    div()
                        .text_size(px(11.0))
                        .font_weight(FontWeight::MEDIUM)
                        .text_color(muted)
                        .child("Scroll to read more")
                }))
                .when(!approval.options.is_empty(), |el| el.child(buttons))
                .into_any_element(),
        )
    }

    pub(crate) fn submit_approval_decision(
        &mut self,
        approval_id: String,
        req: ApprovalDecisionRequest,
        cx: &mut Context<Self>,
    ) {
        let base_url = Self::compose_base_url(cx);
        cx.spawn(move |this: WeakEntity<Self>, cx: &mut AsyncApp| {
            let cx = cx.clone();
            async move {
                let client = HttpClient::new(&base_url);
                let id_copy = approval_id.clone();
                let res = wabot_core::runtime::spawn(async move {
                    client.decide_approval(&id_copy, &req).await
                })
                .await;
                let _ = cx.update(|cx: &mut App| {
                    if let Some(view) = this.upgrade() {
                        view.update(cx, |_, cx| {
                            match res {
                                Ok(Ok(())) => {
                                    // Let bot_approval WS events drive state transitions so a late
                                    // HTTP response can never overwrite "sent"/"settled" or revive a removed card.
                                }
                                Ok(Err(err)) => {
                                    toast::error(err.to_string(), cx);
                                }
                                Err(err) => {
                                    toast::error(format!("Failed to decide approval: {err}"), cx);
                                }
                            }
                            cx.notify();
                        });
                    }
                });
            }
        })
        .detach();
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn click_guard_blocks_within_500ms_and_allows_after() {
        let start = wabot_core::runtime::Instant::now();
        assert!(is_click_guarded(Some(start), start));
        assert!(is_click_guarded(Some(start), start + std::time::Duration::from_millis(499)));
        assert!(!is_click_guarded(Some(start), start + std::time::Duration::from_millis(500)));
        assert!(!is_click_guarded(None, start));
    }

    #[test]
    fn guard_rearms_generation_when_card_changes_mid_timer() {
        let t0 = wabot_core::runtime::Instant::now();
        let mut key = String::new();
        let mut since = None;
        let mut gen = 0u64;
        assert_eq!(arm_guard_on_change("k1".into(), &mut key, &mut since, &mut gen, t0), Some(1));
        assert_eq!(arm_guard_on_change("k1".into(), &mut key, &mut since, &mut gen, t0), None);
        let t1 = t0 + std::time::Duration::from_millis(250);
        assert_eq!(arm_guard_on_change("k2".into(), &mut key, &mut since, &mut gen, t1), Some(2));
        assert_eq!(gen, 2);
        assert_eq!(since, Some(t1));
        // Still guarded 250ms after the swap even though 500ms elapsed since t0.
        assert!(is_click_guarded(since, t0 + std::time::Duration::from_millis(500)));
        assert!(!is_click_guarded(since, t1 + std::time::Duration::from_millis(500)));
    }

    #[test]
    fn approval_colors_meet_contrast_across_all_bundled_presets() {
        use wabot_core::theme::color::contrast_ratio;
        use wabot_core::theme::preset::all_presets;
        use wabot_core::theme::shape::AppearanceStyle;
        use wabot_core::theme::surface::SurfaceTokens;

        // A color that already passes must be returned unchanged.
        let bright_red = Hsla::from(rgb(0xf87171));
        let dark_bg = Hsla::from(rgb(0x0f172a));
        assert_eq!(ensure_min_contrast(bright_red, dark_bg, 4.5), bright_red);

        for preset in all_presets() {
            let palette = ActiveTokens::from_preset(preset);
            let is_dark = preset.is_dark();
            for style in [
                AppearanceStyle::Default,
                AppearanceStyle::Adwaita,
                AppearanceStyle::WinUi,
                AppearanceStyle::Tahoe,
            ] {
                let surface = SurfaceTokens::for_style(&palette, is_dark, None, style, 0);
                let tokens = ActiveTokens {
                    background: surface.view,
                    foreground: if style == AppearanceStyle::WinUi {
                        surface.text_primary
                    } else {
                        palette.foreground
                    },
                    primary: if style == AppearanceStyle::WinUi {
                        surface.accent_fill
                    } else {
                        palette.primary
                    },
                    muted: surface.secondary_sidebar,
                    muted_foreground: surface.fg_muted,
                    ..palette
                };
                let card_bg = surface.popover;
                let c = approval_colors(tokens, card_bg);
                assert!(contrast_ratio(c.status_danger, card_bg) >= 4.5, "{} {style:?} status_danger", preset.name);
                assert!(
                    contrast_ratio(c.attention_fg, blend_over(tokens.destructive, card_bg, 0.12)) >= 4.5,
                    "{} {style:?} attention_fg",
                    preset.name
                );
                assert!(
                    contrast_ratio(c.deny_fg, blend_over(tokens.destructive, card_bg, 0.14)) >= 4.5
                        && contrast_ratio(c.deny_fg, blend_over(tokens.destructive, card_bg, 0.22)) >= 4.5,
                    "{} {style:?} deny_fg",
                    preset.name
                );
                assert!(
                    contrast_ratio(c.allow_fg, blend_over(tokens.primary, card_bg, 0.14)) >= 4.5
                        && contrast_ratio(c.allow_fg, blend_over(tokens.primary, card_bg, 0.22)) >= 4.5,
                    "{} {style:?} allow_fg",
                    preset.name
                );
                assert!(
                    contrast_ratio(c.neutral_fg, blend_over(tokens.muted, card_bg, neutral_button_fill(tokens, true).1)) >= 4.5,
                    "{} {style:?} neutral_fg",
                    preset.name
                );
                assert!(contrast_ratio(c.muted_fg, card_bg) >= 4.5, "{} {style:?} muted_fg", preset.name);
                assert!(contrast_ratio(c.icon_fg, card_bg) >= 3.0, "{} {style:?} icon_fg", preset.name);

                // Chat list "Approval needed" (unselected + selected) and Muse button dot.
                let sidebar_base = blend_over(
                    surface.chat_sidebar_background,
                    Hsla { a: 1.0, ..surface.window_fill },
                    surface.chat_sidebar_background.a,
                );
                let sel = if style == AppearanceStyle::Tahoe {
                    surface.sidebar_selection().0
                } else {
                    surface.chat_list_selected
                };
                let selected_bg = blend_over(sel, sidebar_base, sel.a);
                let row_fg_u = ensure_min_contrast(tokens.destructive, sidebar_base, 4.5);
                let row_fg_s = ensure_min_contrast(tokens.destructive, selected_bg, 4.5);
                assert!(contrast_ratio(row_fg_u, sidebar_base) >= 4.5, "{} {style:?} chat row unselected", preset.name);
                assert!(contrast_ratio(row_fg_s, selected_bg) >= 4.5, "{} {style:?} chat row selected", preset.name);

                let dot = ensure_min_contrast(
                    ensure_min_contrast(tokens.destructive, surface.popover, 3.0),
                    sidebar_base,
                    3.0,
                );
                assert!(
                    contrast_ratio(dot, surface.popover) >= 3.0
                        && contrast_ratio(dot, sidebar_base) >= 3.0,
                    "{} {style:?} dot",
                    preset.name
                );
            }
        }
    }
}
