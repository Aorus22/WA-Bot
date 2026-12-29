use crate::*;
use wabot_core::theme::surface::SurfaceExt;

impl ChatView {
    pub(crate) fn render_mention_popup(
        &mut self,
        window: &mut Window,
        cx: &mut Context<Self>,
    ) -> Option<AnyElement> {
        let members = self.mention_candidates();
        if members.is_empty() {
            return None;
        }
        let theme = *cx.app_theme();
        let surface = cx.surface();
        let border_color = theme.border;
        let primary_color = theme.primary;
        let text_color = theme.foreground;
        let muted_text = theme.muted_foreground;
        let base_url = Self::compose_base_url(cx);
        let selected = self.mention_index.min(members.len().saturating_sub(1));
        Some(
            wabot_ui::components::overlay::floating_surface(
                v_flex()
                    .id("mention-list")
                    .mx_3()
                    .mb_2()
                    .max_h(px(240.0))
                    .overflow_y_scroll()
                    .track_scroll(&self.mention_scroll)
                    .p_1()
                    .rounded_xl()
                    .bg(surface.popover)
                    .border_1()
                    .border_color(border_color)
                    .shadow_xl(),
            )
            .children(members.into_iter().enumerate().map(|(index, (jid, name, is_admin, bot))| {
                let key = SharedString::from(format!("mention-{jid}"));
                with_hover_fade(
                    h_flex().id(key.clone()).w_full().cursor_pointer().items_center().gap_3().px_3().py_2().rounded_lg(),
                    key,
                    theme.foreground.opacity(0.12),
                    px(8.0),
                    window,
                    cx,
                )
                    .when(index == selected, |row| row.bg(primary_color.opacity(0.18)))
                    .child(render_avatar(&jid, &name, "", false, 32.0, &base_url, &theme))
                    .child(
                        v_flex()
                            .flex_1()
                            .child(div().text_sm().text_color(text_color).child(name))
                            .child(div().text_xs().text_color(muted_text).child(jid.clone())),
                    )
                    .children(bot.map(|_| div().text_xs().font_weight(FontWeight::MEDIUM).text_color(primary_color).child("AI")))
                    .children(if is_admin { Some(div().text_xs().text_color(primary_color).child("admin")) } else { None })
                    .on_mouse_down(MouseButton::Left, cx.listener({
                        let target_jid = jid.clone();
                        move |this, _, window, cx| {
                            cx.stop_propagation();
                            this.insert_group_mention(&target_jid, window, cx);
                        }
                    }))
                    .into_any_element()
            }))
            .with_animation(
                "mention-list-in",
                wabot_ui::components::motion::enter(wabot_ui::components::motion::FAST_MS),
                |el, d| el.opacity(d),
            )
            .into_any_element(),
        )
    }

    /// Bottom compose area: reply/edit banner, attach/emoji panels and the input row.
    pub(crate) fn render_composer(
        &mut self,
        window: &mut Window,
        cx: &mut Context<Self>,
    ) -> impl IntoElement {
        let theme = *cx.app_theme();
        let shape = cx.shape();
        let surface = cx.surface();
        let radius_button = px(shape.radius_button);
        let radius_input = px(shape.radius_input);
        let border_color = theme.border;
        let card_bg = theme.card;
        let primary_color = theme.primary;
        let text_color = theme.foreground;
        let muted_text = theme.muted_foreground;
        let framed = !wabot_ui::popover::is_popover(cx)
            && window_material::is_framed_window(window);
        let notice = self.composer_notice(cx);
        let read_only = self.read_only_chat(cx).is_some();
        // No bar behind the pill: it floats over the chat, as in WhatsApp Web.
        v_flex()
            .relative()
            .bg(surface.composer_background)
            .when(framed, |s| {
                s.rounded_br(px(shape.radius_window))
            })
            // Reply Preview Banner
            .children(if let Some(ref r_msg) = self.reply_to {
                let r_sender = if r_msg.from == "me" { "You" } else { r_msg.sender_name.as_deref().unwrap_or("Sender") };
                let r_content = MessageBubbleHelper::decode_content(&r_msg.content);
                let r_first = r_content.lines().find(|l| !l.trim().is_empty()).unwrap_or("").trim();
                let (r_first, r_spans) = render_message_mentions_with_spans(r_first, r_msg, self.group_info.as_ref());
                Some(
                    h_flex()
                        .mx_3()
                        .mt_2p5()
                        .px_3()
                        .py_2()
                        .bg(theme.muted.opacity(0.4))
                        .border_l_4()
                        .border_color(primary_color)
                        .rounded_r_xl()
                        .items_center()
                        .justify_between()
                        .child(
                            v_flex()
                                .flex_1()
                                .min_w(px(0.0))
                                .overflow_hidden()
                                .child(
                                    div()
                                        .text_xs()
                                        .font_weight(FontWeight::BOLD)
                                        .text_color(primary_color)
                                        .child(format!("Replying to {}", r_sender)),
                                )
                                .child(
                                    div()
                                        .text_xs()
                                        .text_color(muted_text)
                                        .overflow_hidden()
                                        .child(StyledText::new(r_first).with_highlights(r_spans.into_iter().map(|span| {
                                            (span.range, HighlightStyle {
                                                color: Some(if theme.background.l < 0.5 { rgb(0x06cf9c).into() } else { rgb(0x008069).into() }),
                                                font_weight: Some(FontWeight::MEDIUM),
                                                ..Default::default()
                                            })
                                        }))),
                                ),
                        )
                        .child(
                            div()
                                .cursor_pointer()
                                .p_1()
                                .rounded(radius_button)
                                .hover(|s| s.bg(theme.muted.opacity(0.6)))
                                .child(svg().data(X_SVG).size(px(14.0)).text_color(muted_text))
                                .on_mouse_down(MouseButton::Left, cx.listener(|this, _, window, cx| {
                                    this.cancel_reply(window, cx);
                                })),
                        ),
                )
            } else if let Some(ref e_msg) = self.editing_message {
                let e_content = MessageBubbleHelper::decode_content(&e_msg.content);
                let e_first = e_content.lines().find(|l| !l.trim().is_empty()).unwrap_or("").trim();
                Some(
                    h_flex()
                        .mx_3()
                        .mt_2p5()
                        .px_3()
                        .py_2()
                        .bg(theme.muted.opacity(0.4))
                        .border_l_4()
                        .border_color(rgb(0xf97316))
                        .rounded_r_xl()
                        .items_center()
                        .justify_between()
                        .child(
                            v_flex()
                                .flex_1()
                                .min_w(px(0.0))
                                .overflow_hidden()
                                .child(
                                    div()
                                        .text_xs()
                                        .font_weight(FontWeight::BOLD)
                                        .text_color(rgb(0xf97316))
                                        .child("Editing message"),
                                )
                                .child(
                                    div()
                                        .text_xs()
                                        .text_color(muted_text)
                                        .overflow_hidden()
                                        .child(e_first.to_string()),
                                ),
                        )
                        .child(
                            div()
                                .cursor_pointer()
                                .p_1()
                                .rounded(radius_button)
                                .hover(|s| s.bg(theme.muted.opacity(0.6)))
                                .child(svg().data(X_SVG).size(px(14.0)).text_color(muted_text))
                                .on_mouse_down(MouseButton::Left, cx.listener(|this, _, window, cx| {
                                    this.cancel_edit(window, cx);
                                })),
                        ),
                )
            } else {
                None
            })
            // The full attachment review is rendered above the composer.
            // Preview card for the link being typed
            .children(if notice.is_none() { self.render_compose_link_preview(cx) } else { None })
            // Attach (+) menu, emoji and sticker panels
            .children(if read_only {
                None
            } else {
                self.render_attach_panel(
                    theme,
                    border_color,
                    card_bg,
                    primary_color,
                    text_color,
                    muted_text,
                    window,
                    cx,
                )
            })
            .children(if self.pending_attachments.is_empty() {
                self.render_mention_popup(window, cx)
            } else {
                None
            })
            // Input row in WhatsApp Web's style: one pill holding the attach and
            // emoji buttons, the field, and mic (empty) or send (has text).
            .when(self.pending_attachments.is_empty(), |el| el.child(if let Some(bar) = self.render_voice_bar(cx) {
                // Recording a voice note: the bar takes the pill's place.
                bar
            } else if let Some(notice) = notice {
                div()
                    .px_4()
                    .py_5()
                    .text_center()
                    .text_sm()
                    .text_color(muted_text)
                    .child(notice)
            } else {
                let has_text = !self.compose_text.trim().is_empty();
                let emoji_open = matches!(self.attach_panel, AttachPanel::Emoji | AttachPanel::Sticker);
                let attach_open = self.attach_panel == AttachPanel::Menu;
                let icon_button_base = |id: &'static str| {
                    div()
                        .id(id)
                        .p_2()
                        .rounded(radius_button)
                        .flex()
                        .items_center()
                        .justify_center()
                        .flex_shrink_0()
                        .cursor_pointer()
                };
                let icon_button = |id: &'static str, active: bool| {
                    icon_button_base(id)
                        .bg(if active { surface.composer_action_active } else { rgba(0x00000000).into() })
                        .hover(|s| s.bg(surface.composer_action_hover))
                };
                h_flex()
                    .p_3()
                    .child(
                        h_flex()
                            .flex_1()
                            .min_w(px(0.0))
                            .px_2()
                            .py_1()
                            .rounded(radius_input)
                            .when(surface.composer_field_border.a > 0.0, |el| {
                                el.border_1().border_color(surface.composer_field_border)
                            })
                            .bg(surface.glass(surface.composer_field_fill))
                            .when(cx.design_system().chrome.composer_shadow, |el| el.shadow_sm())
                            .items_center()
                            .gap_1()
                            .cursor_text()
                            .on_mouse_down(MouseButton::Left, cx.listener(|this, _, window, cx| {
                                this.focus_composer(window, cx);
                            }))
                            .on_key_down(cx.listener(|this, ev: &KeyDownEvent, window, cx| {
                                if ev.keystroke.key.as_str() == "escape" {
                                    if this.reply_to.is_some() {
                                        cx.stop_propagation();
                                        this.cancel_reply(window, cx);
                                    } else if this.editing_message.is_some() {
                                        cx.stop_propagation();
                                        this.cancel_edit(window, cx);
                                    }
                                }
                            }))
                            // Attach: media, poll, location, contact...
                            .children((!read_only).then(|| {
                                icon_button("btn-attach", attach_open)
                                    .tooltip(move |window, cx| Tooltip::new("Attach").build(window, cx))
                                    .on_mouse_down(MouseButton::Left, cx.listener(|this, _, _, cx| {
                                        cx.stop_propagation();
                                        this.toggle_attach_panel(cx);
                                    }))
                                    .child(svg().data(PAPERCLIP_SVG).size(px(20.0)).text_color(
                                        if attach_open { primary_color } else { muted_text }
                                    ))
                            }))
                            // Emoji and stickers
                            .children((!read_only).then(|| {
                                icon_button("btn-emoji", emoji_open)
                                    .tooltip(move |window, cx| Tooltip::new("Emoji and stickers").build(window, cx))
                                    .on_mouse_down(MouseButton::Left, cx.listener(|this, _, _, cx| {
                                        cx.stop_propagation();
                                        if matches!(this.attach_panel, AttachPanel::Emoji | AttachPanel::Sticker) {
                                            this.close_attach_panel(cx);
                                        } else {
                                            this.open_emoji_panel(cx);
                                        }
                                    }))
                                    .child(svg().data(STICKER_SVG).size(px(20.0)).text_color(
                                        if emoji_open { primary_color } else { muted_text }
                                    ))
                            }))
                            .child({
                                let state = self.compose_textarea.as_ref().expect("composer textarea initialized");
                                let view = cx.entity();
                                div().flex_1().min_w(px(0.0)).px_1().child(
                                    Textarea::new(state)
                                        .token(move |context, _, _| {
                                            let chip = gpui_component::input::InputToken::new(context)
                                                .rounded(px(5.0))
                                                .px(px(5.0));
                                            if context.is_selected() {
                                                chip
                                            } else {
                                                chip.bg(primary_color.opacity(0.16))
                                                    .border_color(primary_color.opacity(0.36))
                                                    .text_color(text_color)
                                            }
                                        })
                                        .on_paste(move |item, _window, cx| {
                                            view.update(cx, |this, cx| this.stage_clipboard_image(item, cx))
                                        })
                                        .appearance(false)
                                        .bordered(false)
                                        .w_full()
                                        .min_h(px(COMPOSE_LINE_HEIGHT + COMPOSE_PADDING))
                                        .max_h(px(COMPOSE_MAX_ROWS as f32 * COMPOSE_LINE_HEIGHT + COMPOSE_PADDING))
                                        .text_sm()
                                        .text_color(text_color)
                                        .into_any_element(),
                                )
                            })
                            // Send once there is something to send, mic otherwise; comments are text only.
                            .child(if has_text || read_only {
                                icon_button_base("btn-send")
                                    .bg(primary_color)
                                    .hover(|h| h.opacity(0.85))
                                    .tooltip(move |window, cx| Tooltip::new("Send message").build(window, cx))
                                    .child(svg().data(SEND_SVG).size(px(18.0)).text_color(theme.primary_foreground))
                                    .on_mouse_down(MouseButton::Left, cx.listener(|this, _, window, cx| {
                                        cx.stop_propagation();
                                        this.send_current_message(window, cx);
                                    }))
                                    .into_any_element()
                            } else {
                                icon_button("btn-mic", false)
                                    .tooltip(move |window, cx| Tooltip::new("Voice message").build(window, cx))
                                    .on_mouse_down(MouseButton::Left, cx.listener(|this, _, _, cx| {
                                        cx.stop_propagation();
                                        this.start_voice_recording(cx);
                                    }))
                                    .child(svg().data(MIC_SVG).size(px(20.0)).text_color(muted_text))
                                    .into_any_element()
                            }),
                    )
            }))
    }
}
