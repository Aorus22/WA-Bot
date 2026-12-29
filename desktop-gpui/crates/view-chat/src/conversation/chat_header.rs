use crate::*;
use wabot_core::theme::surface::SurfaceExt;

impl ChatView {
    /// Conversation header: back/collapse, avatar + title (opens the info sheet), call/search/more actions.
    pub(crate) fn render_chat_header(
        &mut self,
        window: &Window,
        cx: &mut Context<Self>,
        pages: bool,
        active_chat: &Chat,
    ) -> impl IntoElement {
        let theme = *cx.app_theme();
        let shape = cx.shape();
        let surface = cx.surface();
        let radius_button = px(shape.radius_button);
        let border_color = surface.border;
        let icon_hover = surface.chat_header_hover;
        let text_color = theme.foreground;
        let muted_text = theme.muted_foreground;
        let header_background = if window.is_window_active() {
            surface.chat_header
        } else {
            surface.chat_header_backdrop
        };
        let base_url = if cx.has_global::<AuthState>() {
            AuthState::global(cx).base_url.clone()
        } else {
            "http://127.0.0.1:3000/api".to_string()
        };
        let collapsed = self.sidebar_collapsed;
        let chat_name = chat_title(active_chat).to_string();
        let chat_jid = active_chat.id.clone();
        let disappearing_secs = active_chat.disappearing_secs;
        let controls_room = if self.controls_over_conversation() { wabot_ui::components::titlebar::controls_room(cx) } else { 12.0 };
        h_flex()
            .h(px(cx.shape().header_height))
            .flex_shrink_0()
            .pl_5()
            .pr(px(controls_room))
            .when(!cx.design_system().chrome.floating_panels, |bar| bar.border_b_1())
            .when(cx.design_system().chrome.floating_panels, |bar| {
                bar.mt(px(8.)).mr(px(8.)).mb(px(6.))
                    .h(px(46.)).pl(px(10.)).pr(px(controls_room + 4.))
                    .rounded(px(20.)).border_1()
                    .shadow(vec![surface.sidebar_rim()])
            })
            .border_color(border_color)
            .bg(header_background)
            .when(cx.design_system().chrome.floating_panels, |bar| bar.bg(surface.glass(surface.control_fill)))
            .items_center()
            .justify_between()
            .gap_1()
            // Pages: back to the chat list. Sidebar: collapse / expand it.
            .child(
                div()
                    .id("btn-header-nav")
                    .flex()
                    .items_center()
                    .justify_center()
                    .flex_shrink_0()
                    .w(px(34.0))
                    .h(px(34.0))
                    .rounded(radius_button)
                    .cursor_pointer()
                    .hover(|s| s.bg(icon_hover))
                    .tooltip(move |window, cx| {
                        Tooltip::new(if pages {
                            "Back to chats"
                        } else if collapsed {
                            "Show chats"
                        } else {
                            "Hide chats"
                        })
                        .build(window, cx)
                    })
                    .child(
                        svg()
                            .data(if pages { CHEVRON_LEFT_SVG } else { SIDEBAR_SVG })
                            .size(px(18.0))
                            .text_color(muted_text),
                    )
                    .on_mouse_down(MouseButton::Left, cx.listener(move |this, _, _, cx| {
                        if pages {
                            this.back_to_list(cx);
                        } else {
                            this.toggle_sidebar_collapsed(cx);
                        }
                    })),
            )
            // Left Profile Area (Clicking opens Info Sheet)
            .child(
                h_flex()
                    .id("chat-header-profile")
                    .flex_shrink(1.0)
                    .min_w(px(0.0))
                    .overflow_hidden()
                    .items_center()
                    .gap_3()
                    .cursor_pointer()
                    .px_2()
                    .py_0p5()
                    .rounded_xl()
                    .hover(|s| s.bg(theme.muted.opacity(0.6)))
                    .tooltip(move |window, cx| {
                        Tooltip::new("Click for contact info").build(window, cx)
                    })
                    // Press and release opens the info; press and drag moves the window,
                    // so a narrow window with no empty header space can still be moved.
                    .on_mouse_down(MouseButton::Left, cx.listener(|this, ev: &MouseDownEvent, _, _| {
                        this.header_press = Some(ev.position);
                    }))
                    .on_mouse_move(cx.listener(|this, ev: &MouseMoveEvent, window, cx| {
                        let Some(start) = this.header_press else { return };
                        if ev.pressed_button != Some(MouseButton::Left) {
                            this.header_press = None;
                            return;
                        }
                        let (dx, dy) = (f32::from(ev.position.x - start.x), f32::from(ev.position.y - start.y));
                        if dx * dx + dy * dy > 36.0 {
                            this.header_press = None;
                            gpui_base::GlobalState::suppress_text_selection(cx);
                            window.defer(cx, |window, cx| gpui_base::TextSelection::clear(window, cx));
                            window.start_window_move();
                        }
                    }))
                    .on_mouse_up(MouseButton::Left, cx.listener(|this, _, _, cx| {
                        if this.header_press.take().is_some() {
                            this.toggle_info_sheet(cx);
                        }
                    }))
                    .on_mouse_up_out(MouseButton::Left, cx.listener(|this, _, _, _| {
                        this.header_press = None;
                    }))
                    .child(div().flex_shrink_0().child(crate::helpers::render_chat_avatar(&active_chat, 40.0, &base_url, &theme)))
                    .child(
                        v_flex()
                            .flex_1()
                            .min_w_0()
                            .overflow_hidden()
                            .child(
                                h_flex()
                                    .min_w_0()
                                    .overflow_hidden()
                                    .items_center()
                                    .gap_1p5()
                                    .child(
                                        div()
                                            .min_w_0()
                                            .truncate()
                                            .text_base()
                                            .font_weight(FontWeight::BOLD)
                                            .text_color(text_color)
                                            .child(chat_name),
                                    )
                                    // Disappearing messages are on in this chat.
                                    .when(disappearing_secs > 0, |row| {
                                        let tip = SharedString::from(format!(
                                            "Disappearing messages: {}",
                                            messages::disappearing::disappearing_label(disappearing_secs)
                                        ));
                                        row.child(
                                            div()
                                                .id("chat-header-disappearing")
                                                .flex()
                                                .flex_shrink_0()
                                                .items_center()
                                                .tooltip(move |window, cx| Tooltip::new(tip.clone()).build(window, cx))
                                                .child(svg().data(HOURGLASS_SVG).size(px(14.0)).text_color(muted_text)),
                                        )
                                    }),
                            )
                            .child({
                                let status_info = cx
                                    .has_global::<ChatStore>()
                                    .then(|| ChatStore::global(cx).header_status(&active_chat.id, active_chat.is_group))
                                    .flatten();
                                let is_bot_status = matches!(status_info, Some((_, true)));
                                let is_typing = matches!(status_info, Some((_, false)));
                                let subtitle = status_info
                                    .map(|(text, _)| text)
                                    .unwrap_or_else(|| {
                                        if active_chat.community_name.is_empty() {
                                            chat_jid.clone()
                                        } else {
                                            active_chat.community_name.clone()
                                        }
                                    });
                                let subtitle_color = if is_bot_status {
                                    Hsla::from(if theme.background.l < 0.5 { rgb(0x25d366) } else { rgb(0x008069) })
                                } else if is_typing && !active_chat.is_group {
                                    theme.primary
                                } else {
                                    muted_text
                                };
                                div()
                                    .min_w_0()
                                    .truncate()
                                    .text_xs()
                                    .text_color(subtitle_color)
                                    .when(is_bot_status || is_typing, |d| d.font_weight(FontWeight::MEDIUM))
                                    .child(subtitle)
                            }),
                    ),
            )
            // Free space: drag the window from here.
            .child(wabot_ui::components::titlebar::drag_area())
            // Header Action Icons matching Web: Phone, Video, Search, More
            .child({
                let is_group_chat = active_chat.is_group;
                let is_bot = active_chat.bot.is_some();
                h_flex()
                    .flex_shrink_0()
                    .items_center()
                    .gap_1()
                    .when(!is_bot, |row| {
                        row.child(
                            h_flex()
                                .id("btn-header-video")
                                .cursor_pointer()
                                .items_center()
                                .gap_0p5()
                                .px_2()
                                .py_2()
                                .rounded(radius_button)
                                .hover(|s| s.bg(icon_hover))
                                .tooltip(move |window, cx| {
                                    Tooltip::new(if is_group_chat { "Group call" } else { "Call" }).build(window, cx)
                                })
                                .child(svg().data(VIDEO_SVG).size(px(18.0)).text_color(muted_text))
                                .child(svg().data(CHEVRON_RIGHT_SVG).size(px(11.0)).text_color(muted_text))
                                .on_mouse_down(MouseButton::Left, cx.listener(|this, ev: &MouseDownEvent, _, cx| {
                                    cx.stop_propagation();
                                    this.open_header_menu(HeaderMenuKind::Call, ev.position, cx);
                                })),
                        )
                    })
                    .child(
                        div()
                            .id("btn-header-search")
                            .cursor_pointer()
                            .p_2()
                            .rounded(radius_button)
                            .hover(|s| s.bg(icon_hover))
                            .tooltip(move |window, cx| {
                                Tooltip::new("Search in conversation").build(window, cx)
                            })
                            .child(svg().data(SEARCH_SVG).size(px(18.0)).text_color(muted_text))
                            .on_mouse_down(MouseButton::Left, cx.listener(|this, _, window, cx| {
                                this.toggle_search_sheet(window, cx);
                            })),
                    )
                    .child(
                        div()
                            .id("btn-header-more")
                            .cursor_pointer()
                            .p_2()
                            .rounded(radius_button)
                            .hover(|s| s.bg(icon_hover))
                            .tooltip(move |window, cx| {
                                Tooltip::new("Menu").build(window, cx)
                            })
                            .child(svg().data(MORE_VERTICAL_SVG).size(px(18.0)).text_color(muted_text))
                            .on_mouse_down(MouseButton::Left, cx.listener(|this, ev: &MouseDownEvent, _, cx| {
                                cx.stop_propagation();
                                this.open_header_menu(HeaderMenuKind::Chat, ev.position, cx);
                            })),
                    )
            })
    }
}
