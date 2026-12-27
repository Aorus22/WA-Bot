//! Shared GNOME Adwaita list chrome for Cron Jobs, Triggers, and Webhooks:
//! - Integrated HeaderBar (`AdwHeaderBar`) with CSD drag areas & window control room
//! - Collapsible Search Bar (`AdwSearchBar`)
//! - Centered Clamp + Grouped Boxed List (`AdwClamp` + `ACTIVE` / `PAUSED` groups)
//! - Borderless Empty State (`AdwStatusPage`)
//! - Header Overflow Menu (`GlobalOverlayHost` + `overlay::positioned_overlay_layer`)

use std::rc::Rc;

use gpui::prelude::FluentBuilder as _;
use gpui::*;
use gpui_component::input::{Input, InputState};

use wabot_ui::components::overlay;
use wabot_ui::components::titlebar::{controls_room, drag_area};
use wabot_ui::components::ui::{h_flex, v_flex, Scrollbar, Switch};
use wabot_core::icons::*;
use wabot_core::theme::design_system::DesignSystemExt;
use wabot_core::theme::manager::AppThemeExt;
use wabot_core::theme::shape::ShapeExt;
use wabot_core::theme::surface::SurfaceExt;

/// Data for a single row inside an Adwaita boxed-list group.
pub struct AdwListRow {
    pub id: String,
    pub name: String,
    pub badge: String,
    pub subtitle: String,
    pub is_active: bool,
    pub icon: &'static [u8],
}

/// Configuration for the integrated Adwaita HeaderBar.
pub struct AdwHeaderProps {
    pub id_prefix: &'static str,
    pub title: &'static str,
    pub new_label: &'static str,
    pub total_count: usize,
    pub search_open: bool,
    pub menu_open: bool,
}

/// Render an integrated Adwaita HeaderBar directly in the CSD titlebar area.
pub fn render_adw_header_bar(
    props: AdwHeaderProps,
    cx: &App,
    on_new: impl Fn(&mut Window, &mut App) + 'static,
    on_toggle_search: impl Fn(&mut Window, &mut App) + 'static,
    on_toggle_menu: impl Fn(Point<Pixels>, &mut Window, &mut App) + 'static,
) -> AnyElement {
    let theme = *cx.app_theme();
    let surface = cx.surface();
    let shape = cx.shape();
    let chrome = cx.design_system().chrome;
    let right_room = controls_room(cx);

    let new_btn_id = SharedString::from(format!("{}-adw-new", props.id_prefix));
    let search_btn_id = SharedString::from(format!("{}-adw-search-toggle", props.id_prefix));
    let menu_btn_id = SharedString::from(format!("{}-adw-overflow-btn", props.id_prefix));

    let bar = h_flex()
        .h(px(shape.header_height))
        .w_full()
        .flex_shrink_0()
        .pl_3()
        .pr(px(right_room + 10.0))
        .when(!chrome.floating_panels, |bar| {
            bar.border_b_1()
                .border_color(surface.titlebar_border)
                .bg(surface.titlebar_background)
        })
        .when(chrome.floating_panels, |bar| {
            bar.h(px(46.))
                .pl(px(10.))
                .pr(px(right_room + 4.))
                .rounded(px(chrome.rail_radius))
                .border_1()
                .border_color(surface.border)
                .bg(surface.glass(surface.control_fill))
                .shadow(vec![surface.sidebar_rim()])
        })
        .items_center()
        .gap_2()
        // Left: Primary "+ New ..." button
        .child(
            div()
                .id(new_btn_id)
                .cursor_pointer()
                .flex_shrink_0()
                .h(px(30.0))
                .px_3()
                .rounded(px(shape.radius_button))
                .bg(theme.primary)
                .flex()
                .items_center()
                .gap_1p5()
                .text_xs()
                .font_weight(FontWeight::SEMIBOLD)
                .text_color(theme.primary_foreground)
                .hover(|s| s.bg(theme.primary.opacity(0.9)))
                .child(
                    svg()
                        .data(PLUS_SVG)
                        .size(px(13.5))
                        .text_color(theme.primary_foreground),
                )
                .child(props.new_label)
                .on_mouse_down(MouseButton::Left, |_, _, cx| cx.stop_propagation())
                .on_click(move |_, window, cx| {
                    cx.stop_propagation();
                    on_new(window, cx);
                }),
        )
        // Left drag area
        .child(drag_area())
        // Center: Title + count pill (hidden when empty)
        .child(
            h_flex()
                .flex_shrink_0()
                .h_full()
                .items_center()
                .gap_2()
                .window_control_area(WindowControlArea::Drag)
                .child(
                    div()
                        .text_sm()
                        .font_weight(FontWeight::SEMIBOLD)
                        .text_color(theme.foreground)
                        .child(props.title),
                )
                .when(props.total_count > 0, |el| {
                    el.child(
                        div()
                            .px_1p5()
                            .py_0p5()
                            .rounded_full()
                            .bg(theme.muted.opacity(0.65))
                            .text_size(px(11.0))
                            .font_weight(FontWeight::MEDIUM)
                            .text_color(theme.muted_foreground)
                            .child(props.total_count.to_string()),
                    )
                }),
        )
        // Right drag area
        .child(drag_area())
        // Right: Search toggle + Overflow menu button
        .child(
            h_flex()
                .flex_shrink_0()
                .items_center()
                .gap_1()
                .child(
                    div()
                        .id(search_btn_id)
                        .cursor_pointer()
                        .h(px(30.0))
                        .w(px(30.0))
                        .rounded(px(shape.radius_button))
                        .flex()
                        .items_center()
                        .justify_center()
                        .when(props.search_open, |s| s.bg(surface.active_toggle_bg))
                        .hover(|s| s.bg(surface.control_hover))
                        .child(
                            svg()
                                .data(SEARCH_SVG)
                                .size(px(15.0))
                                .text_color(if props.search_open {
                                    theme.foreground
                                } else {
                                    theme.muted_foreground
                                }),
                        )
                        .on_mouse_down(MouseButton::Left, |_, _, cx| cx.stop_propagation())
                        .on_click(move |_, window, cx| {
                            cx.stop_propagation();
                            on_toggle_search(window, cx);
                        }),
                )
                .child(
                    div()
                        .id(menu_btn_id)
                        .cursor_pointer()
                        .h(px(30.0))
                        .w(px(30.0))
                        .rounded(px(shape.radius_button))
                        .flex()
                        .items_center()
                        .justify_center()
                        .when(props.menu_open, |s| s.bg(surface.active_toggle_bg))
                        .hover(|s| s.bg(surface.control_hover))
                        .child(
                            svg()
                                .data(MORE_HORIZONTAL_SVG)
                                .size(px(15.5))
                                .text_color(if props.menu_open {
                                    theme.foreground
                                } else {
                                    theme.muted_foreground
                                }),
                        )
                        .on_mouse_down(MouseButton::Left, move |ev: &MouseDownEvent, window, cx| {
                            cx.stop_propagation();
                            on_toggle_menu(ev.position, window, cx);
                        }),
                ),
        );

    if chrome.floating_panels {
        div()
            .w_full()
            .flex_shrink_0()
            .pt(px(8.))
            .px(px(8.))
            .pb(px(4.))
            .child(bar)
            .into_any_element()
    } else {
        bar.into_any_element()
    }
}

/// Render the collapsible Adwaita Search Bar below the HeaderBar.
pub fn render_adw_search_bar(
    id_prefix: &'static str,
    search_state: &Entity<InputState>,
    has_query: bool,
    cx: &App,
    on_clear: impl Fn(&mut Window, &mut App) + 'static,
    on_close: impl Fn(&mut Window, &mut App) + 'static,
) -> AnyElement {
    let theme = *cx.app_theme();
    let surface = cx.surface();
    let shape = cx.shape();
    let chrome = cx.design_system().chrome;

    let clear_id = SharedString::from(format!("{}-adw-search-clear", id_prefix));
    let close_id = SharedString::from(format!("{}-adw-search-close", id_prefix));

    div()
        .w_full()
        .flex_shrink_0()
        .when(!chrome.floating_panels, |bar| {
            bar.border_b_1()
                .border_color(surface.border.opacity(0.8))
                .bg(surface.headerbar)
        })
        .child(
            h_flex()
                .w_full()
                .max_w(px(700.0))
                .mx_auto()
                .px_6()
                .py_2()
                .items_center()
                .gap_2()
                .child(
                    h_flex()
                        .flex_1()
                        .min_w_0()
                        .h(px(34.0))
                        .px_2p5()
                        .gap_2()
                        .items_center()
                        .rounded(px(shape.radius_field))
                        .border_1()
                        .border_color(if chrome.glass_search_field { surface.control_stroke } else { surface.border })
                        .bg(if chrome.glass_search_field {
                            surface.glass(surface.control_fill)
                        } else {
                            surface.card.into()
                        })
                        .when(chrome.glass_search_field, |el| el.shadow(vec![surface.sidebar_rim()]))
                        .child(
                            svg()
                                .data(SEARCH_SVG)
                                .size(px(14.0))
                                .text_color(theme.muted_foreground),
                        )
                        .child(
                            div()
                                .flex_1()
                                .min_w_0()
                                .child(Input::new(search_state).appearance(false)),
                        )
                        .when(has_query, |el| {
                            el.child(
                                div()
                                    .id(clear_id)
                                    .cursor_pointer()
                                    .h(px(22.0))
                                    .w(px(22.0))
                                    .rounded_full()
                                    .flex()
                                    .items_center()
                                    .justify_center()
                                    .hover(|s| s.bg(surface.control_hover))
                                    .child(
                                        svg()
                                            .data(X_SVG)
                                            .size(px(12.0))
                                            .text_color(theme.muted_foreground),
                                    )
                                    .on_click(move |_, window, cx| {
                                        cx.stop_propagation();
                                        on_clear(window, cx);
                                    }),
                            )
                        }),
                )
                .child(
                    div()
                        .id(close_id)
                        .cursor_pointer()
                        .h(px(30.0))
                        .px_2p5()
                        .rounded(px(shape.radius_button))
                        .flex()
                        .items_center()
                        .justify_center()
                        .text_xs()
                        .font_weight(FontWeight::MEDIUM)
                        .text_color(theme.muted_foreground)
                        .hover(|s| s.bg(surface.control_hover).text_color(theme.foreground))
                        .child("Close")
                        .on_click(move |_, window, cx| {
                            cx.stop_propagation();
                            on_close(window, cx);
                        }),
                ),
        )
        .into_any_element()
}

/// Render a borderless Adwaita StatusPage empty state centered in the canvas.
pub fn render_adw_empty_state(
    id_prefix: &'static str,
    icon: &'static [u8],
    title: impl Into<SharedString>,
    description: impl Into<SharedString>,
    action_label: impl Into<SharedString>,
    show_plus_icon: bool,
    cx: &App,
    on_action: impl Fn(&mut Window, &mut App) + 'static,
) -> AnyElement {
    let theme = *cx.app_theme();
    let btn_id = SharedString::from(format!("{}-adw-empty-action", id_prefix));

    v_flex()
        .flex_1()
        .min_h_0()
        .w_full()
        .items_center()
        .justify_center()
        .px_6()
        .py_12()
        .gap_3p5()
        .child(
            div()
                .h(px(64.0))
                .w(px(64.0))
                .rounded_full()
                .bg(theme.muted.opacity(0.5))
                .flex()
                .items_center()
                .justify_center()
                .child(
                    svg()
                        .data(icon)
                        .size(px(28.0))
                        .text_color(theme.muted_foreground),
                ),
        )
        .child(
            v_flex()
                .items_center()
                .gap_1()
                .child(
                    div()
                        .text_base()
                        .font_weight(FontWeight::SEMIBOLD)
                        .text_color(theme.foreground)
                        .child(title.into()),
                )
                .child(
                    div()
                        .max_w(px(360.0))
                        .text_center()
                        .text_sm()
                        .text_color(theme.muted_foreground)
                        .child(description.into()),
                ),
        )
        .child(
            div()
                .id(btn_id)
                .mt_1()
                .cursor_pointer()
                .h(px(36.0))
                .px_5()
                .rounded_full()
                .bg(theme.primary)
                .flex()
                .items_center()
                .gap_1p5()
                .text_xs()
                .font_weight(FontWeight::SEMIBOLD)
                .text_color(theme.primary_foreground)
                .hover(|s| s.bg(theme.primary.opacity(0.9)))
                .when(show_plus_icon, |el| {
                    el.child(
                        svg()
                            .data(PLUS_SVG)
                            .size(px(14.0))
                            .text_color(theme.primary_foreground),
                    )
                })
                .child(action_label.into())
                .on_click(move |_, window, cx| {
                    cx.stop_propagation();
                    on_action(window, cx);
                }),
        )
        .into_any_element()
}

/// Render a centered loading indicator with no scroll container.
pub fn render_adw_loading(label: &'static str, cx: &App) -> AnyElement {
    let theme = *cx.app_theme();
    v_flex()
        .flex_1()
        .min_h_0()
        .w_full()
        .items_center()
        .justify_center()
        .text_sm()
        .text_color(theme.muted_foreground)
        .child(label)
        .into_any_element()
}

/// Render the centered clamp + ACTIVE / PAUSED boxed-list groups inside a clean scroll area.
pub fn render_adw_grouped_list(
    id_prefix: &'static str,
    scroll_handle: &ScrollHandle,
    rows: Vec<AdwListRow>,
    cx: &App,
    on_open: impl Fn(String, &mut Window, &mut App) + 'static,
    on_toggle: impl Fn(String, &mut Window, &mut App) + 'static,
) -> AnyElement {
    let on_open = Rc::new(on_open);
    let on_toggle = Rc::new(on_toggle);

    let (active_rows, paused_rows): (Vec<AdwListRow>, Vec<AdwListRow>) =
        rows.into_iter().partition(|r| r.is_active);

    let scroll_id = SharedString::from(format!("{}-adw-list-scroll", id_prefix));

    let mut content = v_flex()
        .flex_none()
        .w_full()
        .max_w(px(700.0))
        .mx_auto()
        .px_6()
        .py_6()
        .gap_6();

    if !active_rows.is_empty() {
        let heading = format!("ACTIVE ({})", active_rows.len());
        content = content.child(render_boxed_group(
            id_prefix,
            "active",
            heading,
            active_rows,
            cx,
            on_open.clone(),
            on_toggle.clone(),
        ));
    }

    if !paused_rows.is_empty() {
        let heading = format!("PAUSED ({})", paused_rows.len());
        content = content.child(render_boxed_group(
            id_prefix,
            "paused",
            heading,
            paused_rows,
            cx,
            on_open,
            on_toggle,
        ));
    }

    div()
        .relative()
        .flex_1()
        .min_h_0()
        .w_full()
        .overflow_hidden()
        .child(
            div()
                .id(scroll_id)
                .size_full()
                .flex()
                .flex_col()
                .overflow_y_scroll()
                .track_scroll(scroll_handle)
                .child(content),
        )
        .child(Scrollbar::vertical(scroll_handle))
        .into_any_element()
}

fn render_boxed_group(
    id_prefix: &'static str,
    group_key: &'static str,
    heading: String,
    rows: Vec<AdwListRow>,
    cx: &App,
    on_open: Rc<dyn Fn(String, &mut Window, &mut App)>,
    on_toggle: Rc<dyn Fn(String, &mut Window, &mut App)>,
) -> AnyElement {
    let theme = *cx.app_theme();
    let surface = cx.surface();
    let shape = cx.shape();
    let chrome = cx.design_system().chrome;

    let mut card = v_flex()
        .w_full()
        .rounded(px(shape.radius_group))
        .border_1()
        .border_color(if chrome.card_uses_card_stroke { surface.card_stroke } else { surface.border })
        .bg(surface.glass(surface.card))
        .when(chrome.floating_panels, |el| el.shadow(vec![surface.sidebar_rim()]))
        .overflow_hidden();

    for (idx, row) in rows.into_iter().enumerate() {
        let row_id = SharedString::from(format!("{}-{}-row-{}", id_prefix, group_key, idx));
        let switch_wrap_id =
            SharedString::from(format!("{}-{}-sw-wrap-{}", id_prefix, group_key, idx));
        let switch_id = SharedString::from(format!("{}-{}-sw-{}", id_prefix, group_key, idx));

        let open_cb = on_open.clone();
        let open_id = row.id.clone();
        let toggle_cb = on_toggle.clone();
        let toggle_id = row.id.clone();

        let is_active = row.is_active;
        let icon_bg = if is_active {
            theme.primary.opacity(0.14)
        } else {
            theme.muted.opacity(0.45)
        };
        let icon_fg = if is_active {
            theme.primary
        } else {
            theme.muted_foreground
        };

        card = card.child(
            h_flex()
                .id(row_id)
                .w_full()
                .min_h(px(62.0))
                .px_4()
                .py_3()
                .items_center()
                .justify_between()
                .gap_3()
                .cursor_pointer()
                .when(idx > 0, |s| {
                    s.border_t_1().border_color(surface.border.opacity(0.75))
                })
                .hover(|s| s.bg(surface.row_hover))
                .on_click(move |_, window, cx| {
                    open_cb(open_id.clone(), window, cx);
                })
                // Left: Icon + Title/Badge + Subtitle
                .child(
                    h_flex()
                        .flex_1()
                        .min_w_0()
                        .items_center()
                        .gap_3p5()
                        .child(
                            div()
                                .flex_shrink_0()
                                .h(px(34.0))
                                .w(px(34.0))
                                .rounded(px(9.0))
                                .bg(icon_bg)
                                .flex()
                                .items_center()
                                .justify_center()
                                .child(svg().data(row.icon).size(px(16.0)).text_color(icon_fg)),
                        )
                        .child(
                            v_flex()
                                .flex_1()
                                .min_w_0()
                                .gap_0p5()
                                .child(
                                    h_flex()
                                        .w_full()
                                        .min_w_0()
                                        .items_center()
                                        .gap_2()
                                        .child(
                                            div()
                                                .text_sm()
                                                .font_weight(FontWeight::MEDIUM)
                                                .text_color(theme.foreground)
                                                .truncate()
                                                .child(row.name),
                                        )
                                        .when(!row.badge.is_empty(), |el| {
                                            el.child(
                                                div()
                                                    .flex_shrink_0()
                                                    .max_w(px(220.0))
                                                    .px_1p5()
                                                    .py_0p5()
                                                    .rounded(px(5.0))
                                                    .bg(if is_active {
                                                        theme.primary.opacity(0.10)
                                                    } else {
                                                        theme.muted.opacity(0.5)
                                                    })
                                                    .text_size(px(11.0))
                                                    .font_family("monospace")
                                                    .text_color(if is_active {
                                                        theme.primary
                                                    } else {
                                                        theme.muted_foreground
                                                    })
                                                    .truncate()
                                                    .child(row.badge),
                                            )
                                        }),
                                )
                                .when(!row.subtitle.is_empty(), |el| {
                                    el.child(
                                        div()
                                            .text_xs()
                                            .text_color(theme.muted_foreground)
                                            .truncate()
                                            .child(row.subtitle),
                                    )
                                }),
                        ),
                )
                // Right: Native toggle switch + Chevron
                .child(
                    h_flex()
                        .flex_shrink_0()
                        .items_center()
                        .gap_2p5()
                        .child(
                            div()
                                .id(switch_wrap_id)
                                .flex()
                                .items_center()
                                .on_mouse_down(MouseButton::Left, |_, _, cx| {
                                    cx.stop_propagation();
                                })
                                .on_click(|_, _, cx| {
                                    cx.stop_propagation();
                                })
                                .child(
                                    Switch::new(switch_id)
                                        .checked(is_active)
                                        .on_click(move |_, window, cx| {
                                            cx.stop_propagation();
                                            toggle_cb(toggle_id.clone(), window, cx);
                                        }),
                                ),
                        )
                        .child(
                            svg()
                                .data(CHEVRON_RIGHT_SVG)
                                .size(px(15.0))
                                .text_color(theme.muted_foreground.opacity(0.55)),
                        ),
                ),
        );
    }

    v_flex()
        .w_full()
        .gap_2()
        .child(
            div()
                .px_1()
                .text_size(px(11.0))
                .font_weight(FontWeight::SEMIBOLD)
                .text_color(theme.muted_foreground)
                .child(heading),
        )
        .child(card)
        .into_any_element()
}

/// Overflow menu callbacks for the HeaderBar `⋯` menu.
pub struct AdwOverflowActions {
    pub on_delivery_logs: Option<Box<dyn Fn(&mut Window, &mut App)>>,
    pub on_docs: Box<dyn Fn(&mut Window, &mut App)>,
    pub on_import: Box<dyn Fn(&mut Window, &mut App)>,
    pub on_export: Box<dyn Fn(&mut Window, &mut App)>,
    pub on_delete_all: Box<dyn Fn(&mut Window, &mut App)>,
    pub on_dismiss: Box<dyn Fn(&mut Window, &mut App)>,
}

/// Render the HeaderBar overflow menu via `overlay::positioned_overlay_layer`
/// (called from `render_global_overlays` inside `GlobalOverlayHost`).
pub fn render_adw_overflow_menu(
    backdrop_id: &'static str,
    id_prefix: &'static str,
    pos: Point<Pixels>,
    has_items: bool,
    cx: &App,
    actions: AdwOverflowActions,
) -> AnyElement {
    let theme = *cx.app_theme();
    let surface = cx.surface();
    let danger: Hsla = rgb(0xef4444).into();

    let mut menu = overlay::popover_surface(cx).w(px(196.0)).gap_0p5();

    if let Some(on_logs) = actions.on_delivery_logs {
        menu = menu.child(
            h_flex()
                .id(SharedString::from(format!("{}-menu-logs", id_prefix)))
                .cursor_pointer()
                .px_2p5()
                .py_1p5()
                .gap_2()
                .items_center()
                .rounded(px(6.0))
                .text_xs()
                .text_color(theme.foreground)
                .hover(|s| s.bg(surface.menu_item_hover))
                .child(
                    svg()
                        .data(ACTIVITY_SVG)
                        .size(px(13.5))
                        .text_color(theme.muted_foreground),
                )
                .child("Delivery Logs")
                .on_mouse_down(MouseButton::Left, move |_, window, cx| {
                    cx.stop_propagation();
                    on_logs(window, cx);
                }),
        );
    }

    let on_docs = actions.on_docs;
    let on_import = actions.on_import;
    let on_export = actions.on_export;
    let on_delete_all = actions.on_delete_all;
    let on_dismiss = actions.on_dismiss;

    menu = menu
        .child(
            h_flex()
                .id(SharedString::from(format!("{}-menu-docs", id_prefix)))
                .cursor_pointer()
                .px_2p5()
                .py_1p5()
                .gap_2()
                .items_center()
                .rounded(px(6.0))
                .text_xs()
                .text_color(theme.foreground)
                .hover(|s| s.bg(surface.menu_item_hover))
                .child(
                    svg()
                        .data(BOOK_OPEN_SVG)
                        .size(px(13.5))
                        .text_color(theme.muted_foreground),
                )
                .child("API Reference")
                .on_mouse_down(MouseButton::Left, move |_, window, cx| {
                    cx.stop_propagation();
                    on_docs(window, cx);
                }),
        )
        .child(
            h_flex()
                .id(SharedString::from(format!("{}-menu-import", id_prefix)))
                .cursor_pointer()
                .px_2p5()
                .py_1p5()
                .gap_2()
                .items_center()
                .rounded(px(6.0))
                .text_xs()
                .text_color(theme.foreground)
                .hover(|s| s.bg(surface.menu_item_hover))
                .child(
                    svg()
                        .data(UPLOAD_SVG)
                        .size(px(13.5))
                        .text_color(theme.muted_foreground),
                )
                .child("Import JSON")
                .on_mouse_down(MouseButton::Left, move |_, window, cx| {
                    cx.stop_propagation();
                    on_import(window, cx);
                }),
        )
        .child(
            h_flex()
                .id(SharedString::from(format!("{}-menu-export", id_prefix)))
                .cursor_pointer()
                .px_2p5()
                .py_1p5()
                .gap_2()
                .items_center()
                .rounded(px(6.0))
                .text_xs()
                .text_color(if has_items {
                    theme.foreground
                } else {
                    theme.muted_foreground.opacity(0.55)
                })
                .when(has_items, |s| s.hover(|s| s.bg(surface.menu_item_hover)))
                .child(
                    svg()
                        .data(DOWNLOAD_SVG)
                        .size(px(13.5))
                        .text_color(if has_items {
                            theme.muted_foreground
                        } else {
                            theme.muted_foreground.opacity(0.45)
                        }),
                )
                .child("Export All")
                .on_mouse_down(MouseButton::Left, move |_, window, cx| {
                    cx.stop_propagation();
                    if has_items {
                        on_export(window, cx);
                    }
                }),
        )
        .child(
            div()
                .my_1()
                .h(px(1.0))
                .w_full()
                .bg(surface.border.opacity(0.75)),
        )
        .child(
            h_flex()
                .id(SharedString::from(format!("{}-menu-delete-all", id_prefix)))
                .when(has_items, |s| s.cursor_pointer())
                .px_2p5()
                .py_1p5()
                .gap_2()
                .items_center()
                .rounded(px(6.0))
                .text_xs()
                .text_color(if has_items {
                    danger
                } else {
                    danger.opacity(0.4)
                })
                .when(has_items, |s| s.hover(|s| s.bg(danger.opacity(0.12))))
                .child(
                    svg()
                        .data(TRASH_SVG)
                        .size(px(13.5))
                        .text_color(if has_items {
                            danger
                        } else {
                            danger.opacity(0.4)
                        }),
                )
                .child("Delete All…")
                .on_mouse_down(MouseButton::Left, move |_, window, cx| {
                    cx.stop_propagation();
                    if has_items {
                        on_delete_all(window, cx);
                    }
                }),
        );

    overlay::positioned_overlay_layer(
        backdrop_id,
        overlay::CONTEXT_MENU_PRIORITY,
        Anchor::TopRight,
        point(pos.x + px(14.0), pos.y + px(16.0)),
        px(8.0),
        move |window, cx| on_dismiss(window, cx),
        menu,
    )
}
