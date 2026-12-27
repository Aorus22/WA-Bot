//! Global overlay layer primitives and strict z-order priorities.
//!
//! All app-level popovers, dropdowns, context menus, and modals MUST render
//! through the safe-by-default primitives in this module using GPUI's
//! `deferred(...).with_priority(...)` with an explicit priority ladder:
//!
//! `POPOVER < CONTEXT_MENU < MODAL < MODAL_CONTEXT_MENU < DIALOG_LAYER < TOAST`
//!
//! Every backdrop and overlay surface automatically occludes hitboxes underneath
//! and swallows pointer & scroll events (`on_any_mouse_down`, `on_mouse_up`,
//! `on_scroll_wheel`) with `cx.stop_propagation()` so clicks and scrolls never
//! leak to underlying panes, inputs, or list rows.

use std::rc::Rc;

use gpui::{
    anchored, deferred, div, px, Anchor, AnyElement, App, Div, ElementId, Hsla,
    InteractiveElement, IntoElement, KeyDownEvent, MouseButton, ParentElement, Pixels, Point,
    Stateful, Styled, Window,
};
use gpui::prelude::FluentBuilder;
use gpui_component::v_flex;

use wabot_core::theme::design_system::{DesignSystemExt, SurfaceElevation};
use wabot_core::theme::shape::ShapeExt;
use wabot_core::theme::surface::SurfaceExt;

/// Popovers (dropdown lists, edit history, anchored pickers).
pub const POPOVER_PRIORITY: usize = gpui_base::POPUP_PRIORITY;
/// Context menus and header dropdown menus.
pub const CONTEXT_MENU_PRIORITY: usize = gpui_base::POPUP_PRIORITY + 10;
/// Full-window modals and media viewers.
pub const MODAL_PRIORITY: usize = gpui_base::POPUP_PRIORITY + 20;
/// Context menus opened from inside a full-window modal (e.g. right-click in image viewer).
pub const MODAL_CONTEXT_MENU_PRIORITY: usize = gpui_base::POPUP_PRIORITY + 24;
/// System-level alert dialogs hosted by `gpui_component::Root::dialog_layer`.
#[allow(dead_code)]
pub const DIALOG_LAYER_PRIORITY: usize = gpui_base::POPUP_PRIORITY + 25;
/// Toast notifications hosted by `gpui_component::Root::notification_layer` (always topmost).
#[allow(dead_code)]
pub const TOAST_PRIORITY: usize = gpui_base::POPUP_PRIORITY + 30;

/// Occlude hitboxes underneath and swallow pointer & scroll events so nothing
/// leaks through an overlay backdrop or surface.
fn swallow_overlay_events<E: InteractiveElement + Styled>(el: E) -> E {
    el.occlude()
        .on_any_mouse_down(|_, _, cx| cx.stop_propagation())
        .on_mouse_up(MouseButton::Left, |_, _, cx| cx.stop_propagation())
        .on_mouse_up(MouseButton::Right, |_, _, cx| cx.stop_propagation())
        .on_mouse_up(MouseButton::Middle, |_, _, cx| cx.stop_propagation())
        .on_scroll_wheel(|_, _, cx| cx.stop_propagation())
}

/// Swallow pointer-up and scroll events on a dismissible backdrop whose
/// `on_any_mouse_down` already handles dismissal + `cx.stop_propagation()`.
fn swallow_backdrop_tail_events<E: InteractiveElement + Styled>(el: E) -> E {
    el.occlude()
        .on_mouse_up(MouseButton::Left, |_, _, cx| cx.stop_propagation())
        .on_mouse_up(MouseButton::Right, |_, _, cx| cx.stop_propagation())
        .on_mouse_up(MouseButton::Middle, |_, _, cx| cx.stop_propagation())
        .on_scroll_wheel(|_, _, cx| cx.stop_propagation())
}

/// Mount a full-window modal at `MODAL_PRIORITY` in the global overlay layer.
///
/// Automatically applies `.occlude()` and swallows pointer/scroll events on the
/// full-window container so clicks and scrolls never leak underneath.
pub fn modal_layer(content: impl IntoElement + 'static) -> AnyElement {
    deferred(swallow_overlay_events(div().absolute().inset_0()).child(content))
        .with_priority(MODAL_PRIORITY)
        .into_any_element()
}

/// Mount a full-window popover / context menu layer at `CONTEXT_MENU_PRIORITY`.
///
/// Automatically applies `.occlude()` and swallows pointer/scroll events on the
/// full-window container.
#[allow(dead_code)]
pub fn popover_layer(content: impl IntoElement + 'static) -> AnyElement {
    deferred(swallow_overlay_events(div().absolute().inset_0()).child(content))
        .with_priority(CONTEXT_MENU_PRIORITY)
        .into_any_element()
}

/// Mount a positioned popover or context menu with a full-window occluding
/// dismiss backdrop at the specified priority.
///
/// Clicking anywhere outside `surface` or pressing `Escape` invokes `on_dismiss`
/// and stops event propagation so underlying rows/buttons/inputs are never
/// triggered. Clicking or scrolling inside `surface` is swallowed by the surface
/// wrapper so it neither dismisses the overlay nor leaks underneath.
pub fn positioned_overlay_layer(
    backdrop_id: &'static str,
    priority: usize,
    anchor: Anchor,
    position: Point<Pixels>,
    margin: Pixels,
    on_dismiss: impl Fn(&mut Window, &mut App) + 'static,
    surface: impl IntoElement + 'static,
) -> AnyElement {
    let on_dismiss = Rc::new(on_dismiss);
    let dismiss_mouse = on_dismiss.clone();
    let dismiss_key = on_dismiss;

    deferred(
        swallow_backdrop_tail_events(
            div()
                .id(backdrop_id)
                .absolute()
                .inset_0()
                .on_any_mouse_down(move |_, window, cx| {
                    cx.stop_propagation();
                    dismiss_mouse(window, cx);
                })
                .on_key_down(move |ev: &KeyDownEvent, window, cx| {
                    if ev.keystroke.key.as_str() == "escape" {
                        cx.stop_propagation();
                        dismiss_key(window, cx);
                    }
                }),
        )
        .child(
            gpui_base::Positioner::corner(anchor, position)
                .margin(margin)
                .child(swallow_overlay_events(div()).child(surface)),
        ),
    )
    .with_priority(priority)
    .into_any_element()
}

/// Mount an anchored popover/dropdown relative to its parent element at
/// `POPOVER_PRIORITY` with automatic occlusion and event swallowing.
pub fn anchored_popover(
    anchor: Anchor,
    offset: Point<Pixels>,
    surface: impl IntoElement + 'static,
) -> AnyElement {
    deferred(
        anchored()
            .anchor(anchor)
            .offset(offset)
            .child(swallow_overlay_events(div()).child(surface)),
    )
    .with_priority(POPOVER_PRIORITY)
    .into_any_element()
}

/// Wrap a pane-scoped full-bleed overlay (e.g. an in-pane drawer sheet or
/// attachment preview) with `absolute().inset_0()`, `.occlude()`, and full
/// pointer/scroll event swallowing.
pub fn pane_overlay(id: impl Into<ElementId>, content: impl IntoElement) -> Stateful<Div> {
    swallow_overlay_events(div().id(id).absolute().inset_0()).child(content)
}

/// Wrap an inline floating surface (e.g. composer attach panel or mention popup)
/// with `.occlude()` and full pointer/scroll event swallowing.
pub fn floating_surface<E: InteractiveElement + Styled>(el: E) -> E {
    swallow_overlay_events(el)
}

/// Pre-styled modal dialog card with guaranteed 100% opaque `surface.dialog`
/// background, border, corner radius, and elevation shadow.
pub fn modal_surface(cx: &App) -> Div {
    let shape = cx.shape();
    let surface = cx.surface();
    let elevation = cx.design_system().chrome.dialog_elevation;
    v_flex()
        .rounded_2xl()
        .when(shape.styled, |el| el.rounded(px(shape.radius_popover)))
        .bg(surface.dialog)
        .border_1()
        .border_color(surface.border)
        .when(elevation == SurfaceElevation::Stock, |el| el.shadow_2xl())
        .when(elevation == SurfaceElevation::Medium, |el| el.shadow_md())
        .when_some(elevation.box_shadows(), |el, shadows| el.shadow(shadows))
}

/// Pre-styled popover/menu card with guaranteed 100% opaque `surface.popover`
/// background, border, corner radius, and shadow.
pub fn popover_surface(cx: &App) -> Div {
    let shape = cx.shape();
    let surface = cx.surface();
    v_flex()
        .p_1()
        .rounded(px(shape.radius_popover))
        .bg(surface.popover)
        .border_1()
        .border_color(surface.border)
        .when(shape.shadows, |el| el.shadow_lg())
}

/// Safe-by-default centered modal builder rendered at `MODAL_PRIORITY` (by default).
///
/// Automatically provides:
/// - `deferred(...).with_priority(...)`
/// - full-window scrim backdrop with `.occlude()` and pointer/scroll event swallowing
/// - consistent backdrop click + `Escape` dismissal via `on_dismiss`
/// - surface wrapper that swallows pointer/scroll events so interacting with the
///   modal never triggers backdrop dismiss or leaks to elements underneath
pub struct Modal {
    id: &'static str,
    priority: usize,
    scrim: Option<Hsla>,
    animated: bool,
    on_dismiss: Option<Rc<dyn Fn(&mut Window, &mut App)>>,
}

impl Modal {
    pub fn new(id: &'static str) -> Self {
        Self {
            id,
            priority: MODAL_PRIORITY,
            scrim: None,
            animated: true,
            on_dismiss: None,
        }
    }

    #[allow(dead_code)]
    pub fn priority(mut self, priority: usize) -> Self {
        self.priority = priority;
        self
    }

    pub fn scrim(mut self, scrim: Hsla) -> Self {
        self.scrim = Some(scrim);
        self
    }

    pub fn animated(mut self, animated: bool) -> Self {
        self.animated = animated;
        self
    }

    pub fn on_dismiss(mut self, handler: impl Fn(&mut Window, &mut App) + 'static) -> Self {
        self.on_dismiss = Some(Rc::new(handler));
        self
    }

    pub fn render(self, cx: &App, surface: impl IntoElement + 'static) -> AnyElement {
        let scrim = self.scrim.unwrap_or_else(|| cx.surface().scrim);
        let mut surface_wrap = swallow_overlay_events(div()).child(surface);

        let backdrop = if let Some(dismiss) = self.on_dismiss {
            let dismiss_bg = dismiss.clone();
            let dismiss_key = dismiss;
            surface_wrap = surface_wrap.on_key_down(move |ev: &KeyDownEvent, window, cx| {
                if ev.keystroke.key.as_str() == "escape" {
                    cx.stop_propagation();
                    dismiss_key(window, cx);
                }
            });
            swallow_backdrop_tail_events(
                div()
                    .id(self.id)
                    .absolute()
                    .inset_0()
                    .bg(scrim)
                    .flex()
                    .items_center()
                    .justify_center()
                    .on_any_mouse_down(move |_, window, cx| {
                        cx.stop_propagation();
                        dismiss_bg(window, cx);
                    }),
            )
            .child(surface_wrap)
        } else {
            swallow_overlay_events(
                div()
                    .id(self.id)
                    .absolute()
                    .inset_0()
                    .bg(scrim)
                    .flex()
                    .items_center()
                    .justify_center(),
            )
            .child(surface_wrap)
        };

        let content: AnyElement = if self.animated {
            crate::components::motion::modal_in(backdrop, self.id).into_any_element()
        } else {
            backdrop.into_any_element()
        };

        deferred(content)
            .with_priority(self.priority)
            .into_any_element()
    }
}
