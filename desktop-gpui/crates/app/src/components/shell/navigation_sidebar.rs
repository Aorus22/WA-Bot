//! App navigation rail. Its outer width stays fixed across appearance profiles.

use std::time::Duration;

use gpui::{
    div, prelude::FluentBuilder as _, px, Animation, AnimationExt as _, AnyElement, App, ElementId,
    InteractiveElement, IntoElement, ParentElement, RenderOnce, StatefulInteractiveElement, Styled,
    Window,
};
use crate::components::ui::{v_flex, Icon, IconName, Tooltip};
use crate::components::motion;
use crate::router::{AppRoute, Router};
use crate::theme::design_system::{DesignSystemExt, SelectionIndicator};
use crate::theme::manager::AppThemeExt;
use crate::theme::shape::ShapeExt;
use crate::theme::surface::SurfaceExt;
use crate::window_material;

pub const SIDEBAR_WIDTH: f32 = 68.0;

#[derive(Default, IntoElement)]
pub struct NavigationSidebar;

impl NavigationSidebar {
    pub fn new() -> Self {
        Self
    }
}

impl RenderOnce for NavigationSidebar {
    fn render(self, window: &mut Window, cx: &mut App) -> impl IntoElement {
        let shape = cx.shape();
        let surface = cx.surface();
        let design = cx.design_system();
        let chrome = design.chrome;
        let background = if window.is_window_active() {
            surface.navigation_sidebar_background
        } else {
            surface.navigation_sidebar_backdrop
        };
        let border = surface.navigation_sidebar_border;
        let framed = !crate::popover::is_popover(cx)
            && window_material::is_framed_window(window);
        let current_prefix = if cx.has_global::<Router>() {
            Router::global(cx).current_route.path_prefix()
        } else {
            "/chat"
        };

        let rail = v_flex()
            .id("nav-sidebar")
            .when(!chrome.floating_rail, |rail| rail.w(px(SIDEBAR_WIDTH)))
            .h_full()
            .bg(background)
            .border_r_1()
            .border_color(border)
            .items_center()
            .py_6()
            .flex_shrink_0()
            // The navigation rail always spans full window height so switching
            // between Chat and titlebar pages never shifts it vertically.
            .when(chrome.floating_rail, |rail| {
                rail.w_full()
                    .py(px(chrome.rail_padding_y))
                    .rounded(px(chrome.rail_radius))
                    .border_1()
                    .bg(surface.glass(surface.control_fill))
                    .shadow(vec![surface.sidebar_rim()])
            })
            .when(framed && !chrome.floating_rail, |s| {
                s.rounded_tl(px(shape.radius_window))
                    .rounded_bl(px(shape.radius_window))
            })
            .justify_between()
            .child(
                // Top nav items
                v_flex()
                    .gap(px(chrome.rail_item_gap))
                    .items_center()
                    .w_full()
                    .child(Self::render_item("Chats", "/chat", IconName::Inbox, current_prefix == "/chat", AppRoute::Chat, cx))
                    .child(Self::render_item("Status", "/status", IconName::CircleCheck, current_prefix == "/status", AppRoute::Status, cx))
                    .child(Self::render_item("Channels", "/channels", IconName::Bell, current_prefix == "/channels", AppRoute::Channels, cx))
                    .child(Self::render_item("Calls", "/calls", IconName::Network, current_prefix == "/calls", AppRoute::Calls, cx))
                    .child(Self::render_item("Triggers", "/triggers", IconName::Bot, current_prefix == "/triggers", AppRoute::Triggers, cx))
                    .child(Self::render_item("Cron Jobs", "/cron", IconName::Calendar, current_prefix == "/cron", AppRoute::Cron, cx))
                    .child(Self::render_item("Webhooks", "/webhooks", IconName::Globe, current_prefix == "/webhooks", AppRoute::Webhooks, cx))
                    .child(Self::render_item("Documentation", "/documentation", IconName::FileText, current_prefix == "/documentation", AppRoute::Documentation, cx)),
            )
            .child(
                // Bottom settings item
                v_flex()
                    .w_full()
                    .items_center()
                    .child(Self::render_item("Settings", "/settings", IconName::Settings, current_prefix == "/settings", AppRoute::Settings, cx)),
            );
        if chrome.floating_rail {
            div().w(px(SIDEBAR_WIDTH)).h_full().flex_shrink_0()
                .p(px(chrome.rail_inset)).child(rail).into_any_element()
        } else {
            rail.into_any_element()
        }
    }
}

impl NavigationSidebar {
    fn render_item(
        label: &'static str,
        _prefix: &'static str,
        icon: IconName,
        is_active: bool,
        route: AppRoute,
        cx: &App,
    ) -> impl IntoElement {
        let theme = cx.app_theme();
        let shape = cx.shape();
        let surface = cx.surface();
        let chrome = cx.design_system().chrome;

        // The active pill and its edge indicator ease in when an item becomes
        // active (id differs from the inactive one, so the animation restarts).
        let indicator: AnyElement = if is_active && chrome.nav_indicator != SelectionIndicator::None {
            let leading_pill = chrome.nav_indicator == SelectionIndicator::LeadingPill;
            let (height, left, radius) = if leading_pill { (16., 4., 1.5) } else { (24., 0., 0.) };
            div()
                .absolute()
                .left(px(left))
                .w(px(3.))
                .bg(theme.primary)
                .when(leading_pill, |s| s.rounded(px(radius)))
                .when(!leading_pill, |s| s.rounded_r_full())
                .with_animation(
                    (ElementId::from("nav-indicator"), label),
                    Animation::new(Duration::from_millis(180)).with_easing(motion::ease_out_cubic),
                    move |el, d| el.h(px(height * d)).opacity(d),
                )
                .into_any_element()
        } else {
            div().into_any_element()
        };

        let (selected, stroke, selected_hover) = surface.sidebar_selection();
        let button = div()
            .id(label)
            .p_3()
            .rounded(px(chrome.nav_item_radius))
            .when_some(chrome.nav_item_size, |s, size| {
                s.size(px(size)).p_0().flex().items_center().justify_center()
            })
            .when(chrome.nav_item_bordered, |s| {
                s.border_1()
                    .border_color(if is_active { stroke } else { gpui::transparent_black() })
            })
            .when(chrome.nav_item_rim && is_active, |s| {
                s.shadow(vec![surface.sidebar_rim()])
            })
            .cursor_pointer()
            .tooltip(move |window, cx| Tooltip::new(label).build(window, cx))
            .on_click(move |_, _, cx| {
                if cx.has_global::<Router>() {
                    Router::global_mut(cx).navigate(route.clone());
                    cx.refresh_windows();
                }
            })
            .when(!is_active, |s| {
                s.text_color(theme.muted_foreground)
                    .hover(|h| h.bg(surface.navigation_hover).text_color(theme.foreground))
            })
            .child(Icon::new(icon));

        let button: AnyElement = if is_active {
            let (bg, from_fg, to_fg, hover_bg) = if chrome.nav_item_rim {
                (selected, theme.muted_foreground, theme.foreground, selected_hover)
            } else if shape.styled {
                (
                    surface.navigation_selected,
                    theme.muted_foreground,
                    theme.foreground,
                    surface.navigation_selected_hover,
                )
            } else {
                (
                    surface.navigation_selected,
                    theme.muted_foreground,
                    theme.primary_foreground,
                    theme.primary.opacity(0.85),
                )
            };
            let from_bg = if shape.styled {
                surface.navigation_hover
            } else {
                bg.opacity(0.)
            };
            button
                .hover(move |h| h.bg(hover_bg))
                .with_animation(
                    (ElementId::from("nav-active"), label),
                    Animation::new(Duration::from_millis(160)).with_easing(motion::ease_out_cubic),
                    move |el, d| {
                        el.bg(motion::lerp_color(from_bg, bg, d))
                            .text_color(motion::lerp_color(from_fg, to_fg, d))
                    },
                )
                .into_any_element()
        } else {
            button.into_any_element()
        };

        div()
            .relative()
            .flex()
            .items_center()
            .justify_center()
            .w_full()
            .child(indicator)
            .child(button)
    }
}
