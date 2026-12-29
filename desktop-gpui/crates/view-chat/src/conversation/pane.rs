use crate::*;
use wabot_core::theme::surface::SurfaceExt;

impl ChatView {
    /// Right pane: the open conversation (header, messages, composer) or the empty state.
    pub(crate) fn render_conversation_pane(
        &mut self,
        window: &mut Window,
        cx: &mut Context<Self>,
        selected_chat: &Option<Chat>,
        pages: bool,
        show_right: bool,
    ) -> impl IntoElement {
        let surface = cx.surface();
        let theme = *cx.app_theme();
        let framed = !wabot_ui::popover::is_popover(cx)
            && window_material::is_framed_window(window);
        v_flex()
            .flex_1()
            .min_w(px(0.0))
            .h_full()
            .overflow_hidden()
            .when(!show_right, |el| el.hidden())
            .bg(if cx.design_system().chat.pane_uses_page_bg { surface.page_background } else { surface.conversation_background })
            .when(framed, |s| {
                s.rounded_tr(px(window_material::corner_radius(cx)))
                    .rounded_br(px(window_material::corner_radius(cx)))
            })
            .children(if let Some(ref active_chat) = selected_chat {
                let chat_jid = active_chat.id.clone();
                let chat_name = if chat_title(active_chat).trim().is_empty() {
                    active_chat.id.clone()
                } else {
                    chat_title(active_chat).to_string()
                };

                let is_muse = crate::conversation::muse_header::is_muse_chat(active_chat);
                let pane_bg = if cx.design_system().chat.pane_uses_page_bg {
                    surface.page_background
                } else {
                    surface.conversation_background
                };
                let backdrop_mode =
                    crate::conversation::muse_header::muse_header_backdrop(pane_bg, surface.window_fill);
                let clip_below = matches!(
                    backdrop_mode,
                    crate::conversation::muse_header::MuseHeaderBackdrop::ClipBelowHeader
                );
                let chrome = cx.design_system().chrome;
                let pinned_banner = self.render_pinned_banner(cx);
                let has_pinned_banner = pinned_banner.is_some();
                let shape = cx.shape();
                let controls_room = wabot_ui::components::titlebar::controls_room(cx);
                let controls_over = self.controls_over_conversation();
                let muse_metrics = crate::conversation::muse_header::muse_header_metrics(
                    chrome.floating_panels,
                    shape.header_height,
                    chrome.controls_overlay_inset,
                    controls_room,
                    controls_over,
                    has_pinned_banner,
                );
                let visible_sidebar_w = if !pages && !self.sidebar_collapsed {
                    self.sidebar_width
                } else {
                    0.0
                };
                let visible_drawer_w = if !pages && !controls_over {
                    SHEET_WIDTH
                } else {
                    0.0
                };
                let pane_width = crate::conversation::muse_header::conversation_pane_width(
                    f32::from(window.viewport_size().width),
                    visible_sidebar_w,
                    visible_drawer_w,
                );
                let muse_layout = crate::conversation::muse_header::muse_header_layout(
                    is_muse && !self.select_mode,
                    pane_width,
                    f32::from(window.viewport_size().height),
                    muse_metrics,
                    clip_below,
                    chrome.floating_panels,
                );

                let body_area = if muse_layout.floating {
                    let banner_right_pad = if controls_over {
                        let overlay_right = chrome.controls_overlay_inset.map(|(_, r, _)| r).unwrap_or(0.0);
                        overlay_right
                            + controls_room
                            + crate::conversation::muse_header::MUSE_CONTROLS_GAP
                    } else {
                        0.0
                    };
                    let banner_row = pinned_banner.map(|banner| {
                        h_flex()
                            .w_full()
                            .flex_shrink_0()
                            .bg(surface.pinned_banner)
                            .child(div().flex_1().min_w_0().child(banner))
                            .when(banner_right_pad > 0.0, |el| {
                                el.child(
                                    div()
                                        .w(px(banner_right_pad))
                                        .self_stretch()
                                        .flex()
                                        .cursor_default()
                                        .block_mouse_except_scroll()
                                        .child(wabot_ui::components::titlebar::drag_area()),
                                )
                            })
                    });
                    let header_el = self.render_muse_header(
                        window,
                        cx,
                        pages,
                        active_chat,
                        muse_layout,
                        muse_metrics,
                        backdrop_mode,
                    );
                    let list_area = if clip_below {
                        v_flex()
                            .flex_1()
                            .min_h_0()
                            .child(header_el)
                            .child(self.render_message_list(cx, muse_layout, pane_width))
                            .into_any_element()
                    } else {
                        div()
                            .relative()
                            .flex_1()
                            .min_h_0()
                            .flex()
                            .flex_col()
                            .child(self.render_message_list(cx, muse_layout, pane_width))
                            .child(header_el)
                            .into_any_element()
                    };
                    v_flex()
                        .flex_1()
                        .min_h_0()
                        .children(banner_row)
                        .child(list_area)
                        .into_any_element()
                } else {
                    v_flex()
                        .flex_1()
                        .min_h_0()
                        .children(pinned_banner)
                        .child(self.render_message_list(cx, muse_layout, pane_width))
                        .into_any_element()
                };

                Some(
                    v_flex()
                        .relative()
                        .size_full()
                        .on_drop(cx.listener(
                            |this, paths: &ExternalPaths, _, cx| {
                                this.handle_dropped_files(paths, cx);
                            },
                        ))
                        // Chat Header (selection bar replaces header; Muse floats inside body_area)
                        .children(if self.select_mode {
                            Some(self.render_selection_bar(cx))
                        } else if muse_layout.floating {
                            None
                        } else {
                            Some(self.render_chat_header(window, cx, pages, active_chat).into_any_element())
                        })
                        .child(body_area)
                        .children(self.render_typing_indicator(cx))
                        .children(self.render_approval_card(active_chat, cx))
                        // Bottom Compose Container (Banner + Input Field + Integrated Send Icon)
                        .child(self.render_composer(window, cx))
                        // Attachment review covers only the conversation area, like WhatsApp.
                        .children(self.render_attachment_preview(window, active_chat, cx))
                        // Show an explicit target state while an OS file drag is over this chat.
                        .child(
                            div()
                                .id("chat-file-drop-overlay")
                                .absolute()
                                .inset_0()
                                .flex()
                                .items_center()
                                .justify_center()
                                .bg(surface.conversation_background.opacity(0.82))
                                .opacity(0.0)
                                .drag_over::<ExternalPaths>(|style, _, _, _| style.opacity(1.0))
                                .on_drop(cx.listener(|this, paths: &ExternalPaths, _, cx| {
                                    this.handle_dropped_files(paths, cx);
                                }))
                                .child(
                                    v_flex()
                                        .items_center()
                                        .gap_3()
                                        .px_8()
                                        .py_7()
                                        .rounded_2xl()
                                        .border_2()
                                        .border_color(theme.primary.opacity(0.65))
                                        .bg(surface.headerbar)
                                        .child(
                                            svg()
                                                .data(PAPERCLIP_SVG)
                                                .size(px(32.0))
                                                .text_color(theme.primary),
                                        )
                                        .child(
                                            div()
                                                .text_lg()
                                                .font_weight(FontWeight::SEMIBOLD)
                                                .text_color(theme.foreground)
                                                .child("Drop files to attach"),
                                        )
                                        .child(
                                            div()
                                                .text_sm()
                                                .text_color(theme.muted_foreground)
                                                .child(format!("Send to {chat_name}")),
                                        ),
                                ),
                        )
                        // Opening a conversation slides it in (a push, in pages
                        // layout) while fading; keyed by chat so reselecting the
                        // same one doesn't replay it.
                        .with_animation(
                            SharedString::from(format!("chat-pane-{chat_jid}")),
                            wabot_ui::components::motion::enter(260),
                            move |el, d| {
                                let travel = if pages { 32.0 } else { 14.0 };
                                el.opacity(d).left(px(travel * (1.0 - d)))
                            },
                        )
                        .into_any_element(),
                )
            } else {
                // Empty state when no chat selected
                Some(
                    self.render_empty_state(cx)
                )
            })
    }
}
