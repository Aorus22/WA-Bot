use crate::*;
use wabot_core::theme::surface::SurfaceExt;

/// Full floating Muse header height (from WhatsApp Web).
pub(crate) const MUSE_HEADER_FULL_HEIGHT: f32 = 176.0;
/// Compact floating Muse header height used in very short windows.
pub(crate) const MUSE_HEADER_COMPACT_HEIGHT: f32 = 64.0;
/// Sticky date pill top offset beneath the full Muse header (142 + 12 px).
pub(crate) const MUSE_STICKY_DATE_FULL_TOP: f32 = 154.0;
/// Sticky date pill top offset beneath the compact Muse header (64 + 12 px).
pub(crate) const MUSE_STICKY_DATE_COMPACT_TOP: f32 = 76.0;
/// Message list top inset in compact Muse header mode.
pub(crate) const MUSE_LIST_INSET_COMPACT: f32 = 68.0;
/// Viewport height below which the Muse header switches to compact mode.
pub(crate) const MUSE_COMPACT_HEIGHT_THRESHOLD: f32 = 420.0;

pub(crate) const MUSE_LEFT_PILL_WIDTH: f32 = 36.0;
pub(crate) const MUSE_RIGHT_PILL_WIDTH: f32 = 72.0;
pub(crate) const MUSE_PILL_HEIGHT: f32 = 36.0;
pub(crate) const MUSE_CONTROLS_GAP: f32 = 10.0;
/// Matches `NavigationSidebar::SIDEBAR_WIDTH` in `app/src/components/shell/navigation_sidebar.rs`.
pub(crate) const MUSE_NAV_RAIL_WIDTH: f32 = 68.0;
/// Minimum space reserved for the centered name pill in the full Muse header.
pub(crate) const MUSE_MIN_FULL_NAME_WIDTH: f32 = 120.0;
/// Horizontal gap on each side of the centered profile pill in compact mode.
pub(crate) const MUSE_COMPACT_GAP: f32 = 8.0;
/// Fixed width of the compact profile pill chrome (32 px photo + padding/border/gap).
pub(crate) const MUSE_COMPACT_PHOTO_CHROME: f32 = 58.0;
/// Minimum width for the name inside the compact profile pill before hiding text.
pub(crate) const MUSE_COMPACT_MIN_NAME_WIDTH: f32 = 36.0;

#[derive(Debug, Clone, Copy, PartialEq)]
pub(crate) struct MuseHeaderLayout {
    pub floating: bool,
    pub compact: bool,
    pub compact_show_name: bool,
    pub compact_profile_max_w: f32,
    pub header_height: f32,
    pub list_top_inset: f32,
    pub sticky_date_top: f32,
}

/// Real visible conversation pane width (window minus nav rail, visible chat
/// list, and docked right-hand drawer).
pub(crate) fn conversation_pane_width(
    window_width: f32,
    sidebar_width: f32,
    drawer_width: f32,
) -> f32 {
    (window_width - MUSE_NAV_RAIL_WIDTH - sidebar_width - drawer_width).max(0.0)
}

#[derive(Debug, Clone, Copy, PartialEq)]
pub(crate) enum MuseHeaderBackdrop {
    /// Fade scrolled messages beneath the floating header into this opaque color.
    Gradient(Hsla),
    /// No opaque matching color (e.g. see-through window): keep messages
    /// clipped strictly below the header instead of floating behind it.
    ClipBelowHeader,
}

#[derive(Debug, Clone, Copy, PartialEq)]
pub(crate) struct MuseHeaderMetrics {
    pub top_margin: f32,
    pub controls_top: f32,
    pub left_inset: f32,
    pub right_inset: f32,
    pub side_guard: f32,
    pub photo_top: f32,
}

/// Choose the Muse header backdrop from the real visible surface behind the
/// messages. In Tahoe `page_background` is transparent while `window_fill` is
/// opaque, so we fall back to `window_fill`. If `window_fill` itself is
/// see-through, messages must clip strictly below the header.
pub(crate) fn muse_header_backdrop(pane_bg: Hsla, window_fill: Hsla) -> MuseHeaderBackdrop {
    if window_fill.a < 0.99 {
        return MuseHeaderBackdrop::ClipBelowHeader;
    }
    if pane_bg.a >= 0.99 {
        return MuseHeaderBackdrop::Gradient(pane_bg);
    }
    MuseHeaderBackdrop::Gradient(window_fill)
}

/// Compute exact side-pill and photo coordinates matching the active window
/// control style (plain, circular/Tahoe, WinUI), pinned-banner and drawer states.
pub(crate) fn muse_header_metrics(
    floating_panels: bool,
    header_height: f32,
    controls_overlay_inset: Option<(f32, f32, f32)>,
    controls_room: f32,
    controls_over_conversation: bool,
    banner_above: bool,
) -> MuseHeaderMetrics {
    let top_margin = if floating_panels { 8.0 } else { 0.0 };
    let left_inset = 14.0;
    let (controls_top, overlay_right) = if banner_above {
        (if floating_panels { 12.0 } else { 10.0 }, 0.0)
    } else if let Some((top, right, h)) = controls_overlay_inset {
        (top + (h - MUSE_PILL_HEIGHT) * 0.5, right)
    } else {
        ((header_height - MUSE_PILL_HEIGHT) * 0.5, 0.0)
    };
    let right_inset = if !banner_above && controls_over_conversation && controls_room > 0.0 {
        overlay_right + controls_room + MUSE_CONTROLS_GAP
    } else {
        14.0
    };
    let left_occupied = left_inset + MUSE_LEFT_PILL_WIDTH;
    let right_occupied = right_inset + MUSE_RIGHT_PILL_WIDTH;
    let side_guard = left_occupied.max(right_occupied) + 12.0;
    MuseHeaderMetrics {
        top_margin,
        controls_top,
        left_inset,
        right_inset,
        side_guard,
        photo_top: 16.0 + top_margin,
    }
}

/// Same left-button semantics as `chat_header.rs`: back in page mode, otherwise
/// collapse or expand the chat sidebar. Returns `(tooltip, is_back)`.
pub(crate) fn muse_nav_button(pages: bool, sidebar_collapsed: bool) -> (&'static str, bool) {
    if pages {
        ("Back to chats", true)
    } else if sidebar_collapsed {
        ("Show chats", false)
    } else {
        ("Hide chats", false)
    }
}

/// Only Muse gets the floating profile header and dedicated info screen.
/// Meta AI, normal chats, and groups keep the standard layout.
pub(crate) fn is_muse_chat(chat: &Chat) -> bool {
    chat.bot.as_deref() == Some("muse")
}

pub(crate) fn muse_header_layout(
    is_muse: bool,
    pane_width: f32,
    viewport_height: f32,
    metrics: MuseHeaderMetrics,
    clip_below_header: bool,
    floating_panels: bool,
) -> MuseHeaderLayout {
    if !is_muse {
        return MuseHeaderLayout {
            floating: false,
            compact: false,
            compact_show_name: false,
            compact_profile_max_w: 0.0,
            header_height: 0.0,
            list_top_inset: 0.0,
            sticky_date_top: 8.0,
        };
    }
    let top_margin = if floating_panels { 8.0 } else { 0.0 };
    let short_window = viewport_height > 0.0 && viewport_height < MUSE_COMPACT_HEIGHT_THRESHOLD;
    let narrow_pane =
        pane_width > 0.0 && pane_width < 2.0 * metrics.side_guard + MUSE_MIN_FULL_NAME_WIDTH;
    if short_window || narrow_pane {
        let available = (pane_width
            - metrics.left_inset
            - MUSE_LEFT_PILL_WIDTH
            - metrics.right_inset
            - MUSE_RIGHT_PILL_WIDTH
            - 2.0 * MUSE_COMPACT_GAP)
            .max(0.0);
        let compact_show_name =
            pane_width <= 0.0 || available >= MUSE_COMPACT_PHOTO_CHROME + MUSE_COMPACT_MIN_NAME_WIDTH;
        let compact_profile_max_w = if pane_width <= 0.0 {
            340.0
        } else if compact_show_name {
            available.min(340.0)
        } else {
            available.min(38.0)
        };
        MuseHeaderLayout {
            floating: true,
            compact: true,
            compact_show_name,
            compact_profile_max_w,
            header_height: MUSE_HEADER_COMPACT_HEIGHT,
            list_top_inset: if clip_below_header { 0.0 } else { MUSE_LIST_INSET_COMPACT },
            sticky_date_top: if clip_below_header { 8.0 } else { MUSE_STICKY_DATE_COMPACT_TOP },
        }
    } else {
        MuseHeaderLayout {
            floating: true,
            compact: false,
            compact_show_name: true,
            compact_profile_max_w: 340.0,
            header_height: MUSE_HEADER_FULL_HEIGHT + top_margin,
            list_top_inset: if clip_below_header { 0.0 } else { MUSE_HEADER_FULL_HEIGHT + top_margin },
            sticky_date_top: if clip_below_header { 8.0 } else { MUSE_STICKY_DATE_FULL_TOP + top_margin },
        }
    }
}

/// Accessible label for the Muse header profile trigger.
pub(crate) fn muse_profile_label(name: &str, status: Option<&str>) -> String {
    let display = if name.trim().is_empty() { "Muse" } else { name.trim() };
    match status.map(str::trim).filter(|s| !s.is_empty()) {
        Some(st) => format!("{display}, profile, {st}"),
        None => format!("{display}, profile"),
    }
}

/// Modular sections shown in the Muse info screen so additional groups
/// can be appended later without restructuring the screen.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum MuseInfoSection {
    Identity,
    Library,
    Actions,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub(crate) enum MuseInfoAction {
    Search,
    Starred,
    Mute,
    Pin,
    Archive,
}

pub(crate) const MUSE_INFO_SECTIONS: [MuseInfoSection; 3] = [
    MuseInfoSection::Identity,
    MuseInfoSection::Library,
    MuseInfoSection::Actions,
];

pub(crate) const MUSE_INFO_ACTIONS: [MuseInfoAction; 5] = [
    MuseInfoAction::Search,
    MuseInfoAction::Starred,
    MuseInfoAction::Mute,
    MuseInfoAction::Pin,
    MuseInfoAction::Archive,
];

/// Returns the ordered row IDs rendered for the chat's info screen.
/// Used by unit tests to enforce Muse vs normal chat row parity.
#[cfg_attr(not(test), allow(dead_code))]
pub(crate) fn info_row_ids(chat: &Chat) -> Vec<&'static str> {
    if is_muse_chat(chat) {
        vec![
            "muse_custom_identity",
            "muse_animate_avatar",
            "library",
            "search",
            "starred",
            "mute",
            "pin",
            "archive",
        ]
    } else if chat.bot.is_some() {
        vec!["search", "media_links_docs", "starred", "mute", "encryption"]
    } else {
        let mut rows = vec![
            "voice_call",
            "video_call",
            "search",
            "media_links_docs",
            "starred",
            "mute",
            "disappearing",
            "encryption",
        ];
        if chat.is_group {
            rows.push("members");
            if !chat.is_announcement {
                rows.push("exit_group");
            }
        }
        rows
    }
}

/// Normalized live status string for Muse; `None` when blank or absent.
pub(crate) fn muse_live_status(chat_id: &str, cx: &App) -> Option<String> {
    cx.has_global::<ChatStore>()
        .then(|| ChatStore::global(cx).bot_status_label(chat_id))
        .flatten()
        .map(|s| s.trim().to_string())
        .filter(|s| !s.is_empty())
}

/// Height of the solid (non-fading) portion of the Muse header.
/// That band acts as the window titlebar drag area on desktop: messages are
/// never visible there, so it blocks hover/click/selection/right-click while
/// letting mouse-wheel scrolling reach the message list beneath.
pub(crate) fn muse_header_solid_height(
    layout: MuseHeaderLayout,
    metrics: MuseHeaderMetrics,
    clip_below_header: bool,
) -> f32 {
    if clip_below_header || layout.compact {
        layout.header_height
    } else {
        (124.0 + metrics.top_margin).min(layout.header_height)
    }
}

impl ChatView {
    /// Floating (or clipped-above when the window is see-through) Muse header.
    /// The solid band reuses `titlebar::drag_area()` so empty space moves the
    /// window and hides messages underneath from pointer events while still
    /// forwarding scroll-wheel events. Only the fading strip below passes
    /// clicks through to visible messages.
    pub(crate) fn render_muse_header(
        &mut self,
        window: &Window,
        cx: &mut Context<Self>,
        pages: bool,
        active_chat: &Chat,
        layout: MuseHeaderLayout,
        metrics: MuseHeaderMetrics,
        backdrop_mode: MuseHeaderBackdrop,
    ) -> AnyElement {
        let theme = *cx.app_theme();
        let surface = cx.surface();
        let text_color = theme.foreground;
        let muted_text = theme.muted_foreground;
        let border_color = surface.border;
        let pill_bg = surface.popover;
        let name_pill_bg = pill_bg;
        let icon_hover = surface.chat_header_hover;
        let base_url = Self::compose_base_url(cx);
        let chat_name = {
            let t = chat_title(active_chat).trim();
            if t.is_empty() { "Muse".to_string() } else { t.to_string() }
        };
        let live_status = muse_live_status(&active_chat.id, cx);
        let profile_tip = SharedString::from(muse_profile_label(&chat_name, live_status.as_deref()));

        let (nav_tip, is_back) = muse_nav_button(pages, self.sidebar_collapsed);
        let nav_pill = div()
            .id("btn-header-nav")
            .block_mouse_except_scroll()
            .flex()
            .items_center()
            .justify_center()
            .w(px(MUSE_LEFT_PILL_WIDTH))
            .h(px(MUSE_PILL_HEIGHT))
            .rounded_full()
            .bg(pill_bg)
            .border_1()
            .border_color(border_color)
            .shadow_sm()
            .cursor_pointer()
            .hover(move |s| s.bg(icon_hover))
            .tooltip(move |window, cx| Tooltip::new(nav_tip).build(window, cx))
            .child(
                svg()
                    .data(if is_back { CHEVRON_LEFT_SVG } else { SIDEBAR_SVG })
                    .size(px(18.0))
                    .text_color(muted_text),
            )
            .on_mouse_down(MouseButton::Left, cx.listener(move |this, _, _, cx| {
                cx.stop_propagation();
                if pages {
                    this.back_to_list(cx);
                } else {
                    this.toggle_sidebar_collapsed(cx);
                }
            }));

        let right_pill = h_flex()
            .block_mouse_except_scroll()
            .items_center()
            .gap_0p5()
            .px_1()
            .h(px(MUSE_PILL_HEIGHT))
            .rounded_full()
            .bg(pill_bg)
            .border_1()
            .border_color(border_color)
            .shadow_sm()
            .child(
                div()
                    .id("btn-header-search")
                    .flex()
                    .items_center()
                    .justify_center()
                    .w(px(30.0))
                    .h(px(30.0))
                    .rounded_full()
                    .cursor_pointer()
                    .hover(move |s| s.bg(icon_hover))
                    .tooltip(|window, cx| Tooltip::new("Search in conversation").build(window, cx))
                    .child(svg().data(SEARCH_SVG).size(px(17.0)).text_color(muted_text))
                    .on_mouse_down(MouseButton::Left, cx.listener(|this, _, window, cx| {
                        cx.stop_propagation();
                        this.toggle_search_sheet(window, cx);
                    })),
            )
            .child(
                div()
                    .id("btn-header-more")
                    .flex()
                    .items_center()
                    .justify_center()
                    .w(px(30.0))
                    .h(px(30.0))
                    .rounded_full()
                    .cursor_pointer()
                    .hover(move |s| s.bg(icon_hover))
                    .tooltip(|window, cx| Tooltip::new("Menu").build(window, cx))
                    .child(svg().data(MORE_VERTICAL_SVG).size(px(17.0)).text_color(muted_text))
                    .on_mouse_down(MouseButton::Left, cx.listener(|this, ev: &MouseDownEvent, _, cx| {
                        cx.stop_propagation();
                        this.open_header_menu(HeaderMenuKind::Chat, ev.position, cx);
                    })),
            );

        let is_clipped = matches!(backdrop_mode, MuseHeaderBackdrop::ClipBelowHeader);
        let solid_h = muse_header_solid_height(layout, metrics, is_clipped);
        // Gradient fade only when backed by an opaque surface color; in
        // ClipBelowHeader mode messages never enter this area.
        let backdrop = match backdrop_mode {
            MuseHeaderBackdrop::Gradient(fade_bg) => {
                let fade_h = (layout.header_height - solid_h).max(0.0);
                Some(
                    v_flex()
                        .absolute()
                        .inset_0()
                        .child(div().w_full().h(px(solid_h)).bg(fade_bg))
                        .when(fade_h > 0.0, |el| {
                            el.child(
                                div().w_full().h(px(fade_h)).bg(gpui::linear_gradient(
                                    180.0,
                                    gpui::linear_color_stop(fade_bg, 0.0),
                                    gpui::linear_color_stop(fade_bg.opacity(0.0), 1.0),
                                )),
                            )
                        }),
                )
            }
            MuseHeaderBackdrop::ClipBelowHeader => None,
        };
        let solid_drag = div()
            .absolute()
            .top_0()
            .left_0()
            .right_0()
            .h(px(solid_h))
            .flex()
            .cursor_default()
            .block_mouse_except_scroll()
            .child(wabot_ui::components::titlebar::drag_area());
        let profile_handlers = |el: Stateful<Div>| {
            el.block_mouse_except_scroll()
                .on_mouse_down(MouseButton::Left, cx.listener(|this, ev: &MouseDownEvent, _, cx| {
                    cx.stop_propagation();
                    this.header_press = Some(ev.position);
                }))
                .on_mouse_move(cx.listener(|this, ev: &MouseMoveEvent, window, cx| {
                    let Some(start) = this.header_press else { return };
                    if ev.pressed_button != Some(MouseButton::Left) {
                        this.header_press = None;
                        return;
                    }
                    let (dx, dy) = (
                        f32::from(ev.position.x - start.x),
                        f32::from(ev.position.y - start.y),
                    );
                    if dx * dx + dy * dy > 36.0 {
                        this.header_press = None;
                        gpui_base::GlobalState::suppress_text_selection(cx);
                        window.defer(cx, |window, cx| gpui_base::TextSelection::clear(window, cx));
                        window.start_window_move();
                    }
                }))
                .on_mouse_up(MouseButton::Left, cx.listener(|this, _, _, cx| {
                    cx.stop_propagation();
                    if this.header_press.take().is_some() {
                        this.toggle_info_sheet(cx);
                    }
                }))
                .on_mouse_up_out(MouseButton::Left, cx.listener(|this, _, _, _| {
                    this.header_press = None;
                }))
        };

        let wrapper = |el: Div| {
            if is_clipped {
                el.relative().w_full().flex_shrink_0().h(px(layout.header_height))
            } else {
                el.absolute().top_0().left_0().right_0().h(px(layout.header_height))
            }
        };

        if layout.compact {
            let show_name = layout.compact_show_name;
            let profile_pill = profile_handlers(
                h_flex()
                    .id("chat-header-profile")
                    .flex_shrink_1()
                    .min_w_0()
                    .overflow_hidden()
                    .max_w(px(layout.compact_profile_max_w))
                    .items_center()
                    .when(show_name, |el| el.gap_2().pl_1().pr_3().py_0p5())
                    .when(!show_name, |el| el.p_0p5())
                    .rounded_full()
                    .bg(name_pill_bg)
                    .border_1()
                    .border_color(border_color.opacity(0.6))
                    .shadow_sm()
                    .cursor_pointer()
                    .tooltip(move |window, cx| Tooltip::new(profile_tip.clone()).build(window, cx)),
            )
            .child(
                div()
                    .rounded_full()
                    .border_1()
                    .border_color(border_color)
                    .overflow_hidden()
                    .flex_shrink_0()
                    .child(crate::helpers::render_chat_avatar(active_chat, 32.0, &base_url, &theme)),
            )
            .children(show_name.then(|| {
                v_flex()
                    .flex_1()
                    .min_w_0()
                    .overflow_hidden()
                    .child(
                        div()
                            .truncate()
                            .text_sm()
                            .font_weight(FontWeight::BOLD)
                            .text_color(text_color)
                            .child(chat_name),
                    )
                    .children(live_status.map(|st| {
                        div()
                            .truncate()
                            .text_xs()
                            .text_color(muted_text)
                            .child(st)
                    }))
            }));

            return wrapper(div())
                .children(backdrop)
                .child(solid_drag)
                .child(
                    h_flex()
                        .absolute()
                        .top(px(metrics.controls_top))
                        .left(px(metrics.left_inset))
                        .right(px(metrics.right_inset))
                        .h(px(MUSE_PILL_HEIGHT))
                        .items_center()
                        .justify_between()
                        .gap(px(MUSE_COMPACT_GAP))
                        .child(div().flex_shrink_0().child(nav_pill))
                        .child(profile_pill)
                        .child(div().flex_shrink_0().child(right_pill)),
                )
                .into_any_element();
        }

        // Full floating Muse header (~176 px tall; +8 px top margin for floating_panels).
        wrapper(div())
            .children(backdrop)
            .child(solid_drag)
            // Centered 88 px photo + overlapping rounded name/status pill.
            .child(
                div()
                    .relative()
                    .w_full()
                    .pt(px(metrics.photo_top))
                    .px(px(metrics.side_guard))
                    .flex()
                    .justify_center()
                    .child(
                        profile_handlers(
                            v_flex()
                                .id("chat-header-profile")
                                .items_center()
                                .max_w_full()
                                .cursor_pointer()
                                .tooltip(move |window, cx| Tooltip::new(profile_tip.clone()).build(window, cx)),
                        )
                        .child(
                            div()
                                .rounded_full()
                                .border_1()
                                .border_color(border_color)
                                .overflow_hidden()
                                .flex_shrink_0()
                                .child(crate::helpers::render_chat_avatar(active_chat, 88.0, &base_url, &theme)),
                        )
                        .child(
                            v_flex()
                                .mt(px(-14.0))
                                .max_w_full()
                                .items_center()
                                .px_4()
                                .py_1()
                                .rounded_full()
                                .bg(name_pill_bg)
                                .border_1()
                                .border_color(border_color.opacity(0.6))
                                .shadow_sm()
                                .child(
                                    div()
                                        .max_w_full()
                                        .truncate()
                                        .text_sm()
                                        .font_weight(FontWeight::BOLD)
                                        .text_color(text_color)
                                        .child(chat_name),
                                )
                                .children(live_status.map(|st| {
                                    div()
                                        .max_w_full()
                                        .truncate()
                                        .text_xs()
                                        .text_color(muted_text)
                                        .child(st)
                                })),
                        ),
                    ),
            )
            // Side pills row aligned vertically with window controls.
            .child(
                h_flex()
                    .absolute()
                    .top(px(metrics.controls_top))
                    .left(px(metrics.left_inset))
                    .right(px(metrics.right_inset))
                    .h(px(MUSE_PILL_HEIGHT))
                    .items_center()
                    .justify_between()
                    .child(div().flex_shrink_0().child(nav_pill))
                    .child(div().flex_shrink_0().child(right_pill)),
            )
            .into_any_element()
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn sample_chat(bot: Option<&str>, is_group: bool) -> Chat {
        serde_json::from_value(serde_json::json!({
            "id": "chat-1",
            "name": "Chat",
            "bot": bot,
            "isGroup": is_group,
        }))
        .unwrap()
    }

    #[test]
    fn header_layout_switches_only_for_muse_and_short_windows() {
        let plain = muse_header_metrics(false, 48.0, None, 105.0, true, false);
        let tahoe = muse_header_metrics(true, 48.0, Some((8.0, 14.0, 46.0)), 105.0, true, false);

        let normal = muse_header_layout(is_muse_chat(&sample_chat(None, false)), 900.0, 800.0, plain, false, false);
        assert!(!normal.floating);
        assert_eq!(normal.list_top_inset, 0.0);
        assert_eq!(normal.sticky_date_top, 8.0);

        let meta_ai = muse_header_layout(is_muse_chat(&sample_chat(Some("meta_ai"), false)), 900.0, 800.0, plain, false, false);
        assert!(!meta_ai.floating);

        let muse_full = muse_header_layout(is_muse_chat(&sample_chat(Some("muse"), false)), 900.0, 800.0, plain, false, false);
        assert!(muse_full.floating && !muse_full.compact);
        assert_eq!(muse_full.header_height, 176.0);
        assert_eq!(muse_full.list_top_inset, 176.0);
        assert_eq!(muse_full.sticky_date_top, 154.0);

        let muse_tahoe = muse_header_layout(is_muse_chat(&sample_chat(Some("muse"), false)), 900.0, 800.0, tahoe, false, true);
        assert_eq!(muse_tahoe.header_height, 184.0);
        assert_eq!(muse_tahoe.list_top_inset, 184.0);
        assert_eq!(muse_tahoe.sticky_date_top, 162.0);

        let muse_clipped = muse_header_layout(is_muse_chat(&sample_chat(Some("muse"), false)), 900.0, 800.0, plain, true, false);
        assert_eq!(muse_clipped.list_top_inset, 0.0);
        assert_eq!(muse_clipped.sticky_date_top, 8.0);

        let muse_compact = muse_header_layout(is_muse_chat(&sample_chat(Some("muse"), false)), 900.0, 360.0, plain, false, false);
        assert!(muse_compact.floating && muse_compact.compact);
        assert_eq!(muse_compact.header_height, 64.0);
        assert_eq!(muse_compact.list_top_inset, 68.0);
        assert_eq!(muse_compact.sticky_date_top, 76.0);
    }

    #[test]
    fn narrow_pane_switches_to_compact_across_all_button_styles() {
        let plain = muse_header_metrics(false, 48.0, None, 105.0, true, false);
        let tahoe = muse_header_metrics(true, 48.0, Some((8.0, 14.0, 46.0)), 105.0, true, false);
        let winui = muse_header_metrics(false, 48.0, None, 138.0, true, false);

        // 480 px window in pages mode => 412 px pane width.
        assert_eq!(conversation_pane_width(480.0, 0.0, 0.0), 412.0);
        // 900 px window with 360 px sidebar open => 472 px pane width.
        assert_eq!(conversation_pane_width(900.0, 360.0, 0.0), 472.0);
        // With a 320 px drawer open => subtracts drawer too.
        assert_eq!(conversation_pane_width(1100.0, 360.0, 320.0), 352.0);

        // 412 px: compact with photo + name visible in every button style.
        for (name, m) in [("plain", plain), ("tahoe", tahoe), ("winui", winui)] {
            let l = muse_header_layout(true, 412.0, 800.0, m, false, m.top_margin > 0.0);
            assert!(l.compact, "{name} at 412 px must be compact");
            assert!(l.compact_show_name, "{name} at 412 px must keep name visible");
            assert!(l.compact_profile_max_w >= MUSE_COMPACT_PHOTO_CHROME + MUSE_COMPACT_MIN_NAME_WIDTH);
            assert_eq!(l.list_top_inset, MUSE_LIST_INSET_COMPACT);
            assert_eq!(l.sticky_date_top, MUSE_STICKY_DATE_COMPACT_TOP);
        }

        // 546 px: plain (threshold 518) and Tahoe (threshold 546) fit full; WinUI (threshold 584) stays compact.
        assert!(!muse_header_layout(true, 546.0, 800.0, plain, false, false).compact);
        assert!(!muse_header_layout(true, 546.0, 800.0, tahoe, false, true).compact);
        assert!(muse_header_layout(true, 546.0, 800.0, winui, false, false).compact);

        // 640 px: all three styles use full layout.
        assert!(!muse_header_layout(true, 640.0, 800.0, plain, false, false).compact);
        assert!(!muse_header_layout(true, 640.0, 800.0, tahoe, false, true).compact);
        assert!(!muse_header_layout(true, 640.0, 800.0, winui, false, false).compact);

        // Ultra-narrow pane drops the name and keeps the photo rather than overlapping.
        let tiny = muse_header_layout(true, 340.0, 800.0, winui, false, false);
        assert!(tiny.compact && !tiny.compact_show_name);
        assert!(tiny.compact_profile_max_w <= 38.0);
    }

    #[test]
    fn backdrop_falls_back_to_window_fill_and_clips_when_see_through() {
        let opaque_pane = Hsla::from(rgb(0x1f2c34));
        let opaque_win = Hsla::from(rgb(0x111b21));
        let clear = opaque_win.opacity(0.0);
        let semi = opaque_win.opacity(0.7);

        // Standard opaque pane uses its own background.
        assert_eq!(muse_header_backdrop(opaque_pane, opaque_win), MuseHeaderBackdrop::Gradient(opaque_pane));
        // Tahoe: transparent page_background, opaque window_fill -> fade into window_fill.
        assert_eq!(muse_header_backdrop(clear, opaque_win), MuseHeaderBackdrop::Gradient(opaque_win));
        // See-through window (window transparency > 0): clip messages strictly below header.
        assert_eq!(muse_header_backdrop(semi, semi), MuseHeaderBackdrop::ClipBelowHeader);
        assert_eq!(muse_header_backdrop(opaque_pane, semi), MuseHeaderBackdrop::ClipBelowHeader);
    }

    #[test]
    fn header_metrics_clear_all_window_button_styles_and_states() {
        // Plain (Default / Adwaita): controls 105 px flush at right=0, h=48.
        let plain = muse_header_metrics(false, 48.0, None, 105.0, true, false);
        assert_eq!(plain.right_inset, 115.0);
        assert_eq!(plain.controls_top + MUSE_PILL_HEIGHT * 0.5, 24.0);
        assert!(plain.side_guard > plain.right_inset + MUSE_RIGHT_PILL_WIDTH);

        // CircularOutlined (Tahoe): overlay inset (top=8, right=14, h=46), controls 105 px.
        let tahoe = muse_header_metrics(true, 48.0, Some((8.0, 14.0, 46.0)), 105.0, true, false);
        assert_eq!(tahoe.right_inset, 129.0);
        assert_eq!(tahoe.controls_top + MUSE_PILL_HEIGHT * 0.5, 31.0);
        assert_eq!(tahoe.top_margin, 8.0);
        assert_eq!(tahoe.photo_top, 24.0);
        assert!(tahoe.side_guard > tahoe.right_inset + MUSE_RIGHT_PILL_WIDTH);

        // WinUI: 46*3 = 138 px flush at right=0, h=48.
        let winui = muse_header_metrics(false, 48.0, None, 138.0, true, false);
        assert_eq!(winui.right_inset, 148.0);
        assert_eq!(winui.controls_top + MUSE_PILL_HEIGHT * 0.5, 24.0);
        assert!(winui.side_guard > winui.right_inset + MUSE_RIGHT_PILL_WIDTH);

        // Drawer open or pinned banner above: controls are no longer over this header.
        let drawer = muse_header_metrics(true, 48.0, Some((8.0, 14.0, 46.0)), 105.0, false, false);
        assert_eq!(drawer.right_inset, 14.0);
        let banner = muse_header_metrics(true, 48.0, Some((8.0, 14.0, 46.0)), 105.0, true, true);
        assert_eq!(banner.right_inset, 14.0);
        assert_eq!(banner.controls_top, 12.0);
    }

    #[test]
    fn left_nav_button_matches_normal_header_in_all_modes() {
        assert_eq!(muse_nav_button(true, false), ("Back to chats", true));
        assert_eq!(muse_nav_button(true, true), ("Back to chats", true));
        assert_eq!(muse_nav_button(false, false), ("Hide chats", false));
        assert_eq!(muse_nav_button(false, true), ("Show chats", false));
    }

    #[test]
    fn profile_label_omits_empty_status() {
        assert_eq!(muse_profile_label("Nova", None), "Nova, profile");
        assert_eq!(muse_profile_label("Nova", Some("   ")), "Nova, profile");
        assert_eq!(
            muse_profile_label("Nova", Some("Working")),
            "Nova, profile, Working"
        );
        assert_eq!(muse_profile_label("", None), "Muse, profile");
    }

    #[test]
    fn info_rows_differ_for_muse_vs_normal_chat() {
        let muse = info_row_ids(&sample_chat(Some("muse"), false));
        assert_eq!(
            muse,
            vec![
                "muse_custom_identity",
                "muse_animate_avatar",
                "library",
                "search",
                "starred",
                "mute",
                "pin",
                "archive"
            ]
        );
        let normal = info_row_ids(&sample_chat(None, false));
        assert!(normal.contains(&"voice_call"));
        assert!(normal.contains(&"encryption"));
        assert!(normal.contains(&"disappearing"));
        assert!(!muse.contains(&"voice_call"));
        assert!(!muse.contains(&"encryption"));
        assert!(!muse.contains(&"disappearing"));
        assert!(!muse.contains(&"phone"));
    }

    #[test]
    fn solid_height_covers_non_fading_header_band() {
        let plain = muse_header_metrics(false, 48.0, None, 105.0, true, false);
        let tahoe = muse_header_metrics(true, 48.0, Some((8.0, 14.0, 46.0)), 105.0, true, false);

        // Full floating header keeps the fading strip below 124 + top_margin.
        let full_plain = muse_header_layout(true, 900.0, 800.0, plain, false, false);
        assert_eq!(muse_header_solid_height(full_plain, plain, false), 124.0);
        let full_tahoe = muse_header_layout(true, 900.0, 800.0, tahoe, false, true);
        assert_eq!(muse_header_solid_height(full_tahoe, tahoe, false), 132.0);

        // Compact and ClipBelowHeader cover the entire header height.
        let compact = muse_header_layout(true, 412.0, 800.0, tahoe, false, true);
        assert!(compact.compact);
        assert_eq!(
            muse_header_solid_height(compact, tahoe, false),
            compact.header_height
        );
        let clipped = muse_header_layout(true, 900.0, 800.0, plain, true, false);
        assert_eq!(
            muse_header_solid_height(clipped, plain, true),
            clipped.header_height
        );
    }
}
