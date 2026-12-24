use crate::views::chat::*;
use crate::theme::surface::SurfaceExt;

impl ChatView {
    /// Title row, new/join group actions, search box and filter chips.
    pub(crate) fn render_sidebar_header(
        &mut self,
        cx: &mut Context<Self>,
        pages: bool,
        _has_selection: bool,
    ) -> AnyElement {
        let theme = *cx.app_theme();
        let radius_button = px(cx.shape().radius_button);
        let surface = cx.surface();
        let text_color = theme.foreground;
        let muted_text = theme.muted_foreground;
        // The chat list page fills the window, so the window controls sit over
        // the right end of its header.
        let controls_room = if pages { crate::components::titlebar::controls_room(cx) } else { 0.0 };
        if self.chat_select_mode {
            return self.render_chat_selection_bar(cx, pages);
        }
        if self.archived_mode {
            return v_flex()
                .px_4()
                .pb_2()
                .gap_3()
                .child(
                    h_flex()
                        .h(px(cx.shape().header_height))
                        .pr(px(controls_room))
                        .items_center()
                        .gap_4()
                        .child(
                            div()
                                .id("btn-back-archived")
                                .flex()
                                .items_center()
                                .justify_center()
                                .w(px(32.0))
                                .h(px(32.0))
                                .rounded(radius_button)
                                .cursor_pointer()
                                .hover(|s| s.bg(theme.muted.opacity(0.65)))
                                .tooltip(move |window, cx| Tooltip::new("Back").build(window, cx))
                                .child(svg().data(ARROW_LEFT_SVG).size(px(20.0)).text_color(text_color))
                                .on_mouse_down(MouseButton::Left, cx.listener(|this, _, _, cx| {
                                    this.archived_mode = false;
                                    cx.notify();
                                })),
                        )
                        .child(
                            div()
                                .text_base()
                                .font_weight(FontWeight::MEDIUM)
                                .text_color(text_color)
                                .child("Archived"),
                        ),
                )
                .child(
                    div()
                        .text_sm()
                        .line_height(relative(1.4))
                        .text_color(muted_text)
                        .child(
                            "These chats stay archived when new messages are received. To change this experience, go to Settings > Chats on your phone.",
                        ),
                )
                .child(div().h(px(1.0)).w_full().bg(text_color.opacity(0.85)))
                .into_any_element();
        }
        v_flex()
            .px_4()
            .pb_3()
            .gap_3()
            .when(cx.design_system().chrome.compact_sidebar_header, |header| header.px(px(12.)).gap(px(4.)).pb(px(6.)))
            // Top Row: Title + Action Icons
            .child(
                h_flex()
                    .h(px(cx.shape().header_height))
                    .pr(px(controls_room))
                    .justify_between()
                    .items_center()
                    .child(
                        h_flex()
                            .items_center()
                            .gap_2()
                            .child(
                                div()
                                    .text_2xl()
                                    .when(cx.design_system().chrome.compact_sidebar_header, |label| label.text_size(px(21.)))
                                    .font_weight(FontWeight::BOLD)
                                    .text_color(text_color)
                                    .child("Messages"),
                            ),
                    )
                    // Free space: drag the window from here.
                    .child(crate::components::titlebar::drag_area())
                    // Action buttons: New Group, Join Group (matching Web)
                    .child(
                        h_flex()
                            .items_center()
                            .gap_1()
                            // New Group Button
                            .child(
                                div()
                                    .id("btn-new-group")
                                    .cursor_pointer()
                                    .p_2()
                                    .rounded(radius_button)
                                    .hover(|s| s.bg(theme.muted.opacity(0.65)))
                                    .tooltip(move |window, cx| {
                                        Tooltip::new("New Group").build(window, cx)
                                    })
                                    .child(svg().data(USERS_SVG).size(px(18.0)).text_color(muted_text))
                                    .on_mouse_down(MouseButton::Left, cx.listener(|this, _, window, cx| {
                                        this.open_new_group(None, window, cx);
                                    })),
                            )
                            // New Community Button
                            .child(
                                div()
                                    .id("btn-new-community")
                                    .cursor_pointer()
                                    .p_2()
                                    .rounded(radius_button)
                                    .hover(|s| s.bg(theme.muted.opacity(0.65)))
                                    .tooltip(move |window, cx| Tooltip::new("New community").build(window, cx))
                                    .child(svg().data(NETWORK_SVG).size(px(18.0)).text_color(muted_text))
                                    .on_mouse_down(MouseButton::Left, cx.listener(|this, _, window, cx| {
                                        this.open_new_community(window, cx);
                                    })),
                            )
                            // Three-dot menu: starred, join via link, mark all read, log out
                            .child(
                                div()
                                    .id("btn-sidebar-menu")
                                    .cursor_pointer()
                                    .p_2()
                                    .rounded(radius_button)
                                    .hover(|s| s.bg(theme.muted.opacity(0.65)))
                                    .tooltip(move |window, cx| Tooltip::new("Menu").build(window, cx))
                                    .child(svg().data(MORE_VERTICAL_SVG).size(px(18.0)).text_color(muted_text))
                                    .on_mouse_down(MouseButton::Left, cx.listener(|this, ev: &MouseDownEvent, _, cx| {
                                        cx.stop_propagation();
                                        this.open_header_menu(HeaderMenuKind::Sidebar, ev.position, cx);
                                    })),
                            )
                    ),
            )
            // Search Box
            .children(
                self.search_field
                    .as_ref()
                    .map(|field| {
                        field.element(&theme, cx.shape(), Some(SEARCH_SVG))
                            .when(cx.design_system().chrome.glass_search_field, |search| {
                                search.rounded(px(18.)).border_1().border_color(surface.control_stroke)
                                    .bg(surface.glass(surface.control_fill))
                                    .shadow(vec![surface.sidebar_rim()])
                            })
                    }),
            )
            .into_any_element()
    }
}
