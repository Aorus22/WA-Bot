//! Global overlay layer primitives and strict z-order priorities.
//!
//! All app-level popovers, context menus, and modals render through the
//! root-level `GlobalOverlayHost` (mounted inside `AppShellView`) using
//! GPUI's `deferred(...).with_priority(...)` with an explicit priority ladder:
//!
//! `POPOVER < CONTEXT_MENU < MODAL < MODAL_CONTEXT_MENU < DIALOG_LAYER < TOAST`
//!
//! Every backdrop and overlay surface occludes hitboxes underneath and
//! swallows pointer & scroll events (`on_any_mouse_down`, `on_mouse_up`,
//! `on_scroll_wheel`) with `cx.stop_propagation()` so clicks never leak to
//! underlying panes or list rows.

use gpui::{
    deferred, div, Anchor, AnyElement, App, InteractiveElement, IntoElement, MouseButton,
    ParentElement, Pixels, Point, Styled, Window,
};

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
pub fn swallow_overlay_events<E: InteractiveElement + Styled>(el: E) -> E {
    el.occlude()
        .on_any_mouse_down(|_, _, cx| cx.stop_propagation())
        .on_mouse_up(MouseButton::Left, |_, _, cx| cx.stop_propagation())
        .on_mouse_up(MouseButton::Right, |_, _, cx| cx.stop_propagation())
        .on_mouse_up(MouseButton::Middle, |_, _, cx| cx.stop_propagation())
        .on_scroll_wheel(|_, _, cx| cx.stop_propagation())
}

/// Swallow pointer-up and scroll events on a dismissible backdrop whose
/// `on_any_mouse_down` already handles dismissal + `cx.stop_propagation()`.
pub fn swallow_backdrop_tail_events<E: InteractiveElement + Styled>(el: E) -> E {
    el.occlude()
        .on_mouse_up(MouseButton::Left, |_, _, cx| cx.stop_propagation())
        .on_mouse_up(MouseButton::Right, |_, _, cx| cx.stop_propagation())
        .on_mouse_up(MouseButton::Middle, |_, _, cx| cx.stop_propagation())
        .on_scroll_wheel(|_, _, cx| cx.stop_propagation())
}

/// Mount a full-window modal at `MODAL_PRIORITY` in the global overlay layer.
pub fn modal_layer(content: impl IntoElement + 'static) -> AnyElement {
    deferred(div().absolute().inset_0().child(content))
        .with_priority(MODAL_PRIORITY)
        .into_any_element()
}

/// Mount a positioned popover or context menu with a full-window occluding
/// dismiss backdrop at the specified priority.
///
/// Clicking anywhere outside `surface` invokes `on_dismiss` and stops event
/// propagation so underlying rows/buttons are never triggered. Clicking or
/// scrolling inside `surface` is swallowed by the surface wrapper so it
/// neither dismisses the overlay nor leaks underneath.
pub fn positioned_overlay_layer(
    backdrop_id: &'static str,
    priority: usize,
    anchor: Anchor,
    position: Point<Pixels>,
    margin: Pixels,
    on_dismiss: impl Fn(&mut Window, &mut App) + 'static,
    surface: impl IntoElement + 'static,
) -> AnyElement {
    deferred(
        swallow_backdrop_tail_events(
            div()
                .id(backdrop_id)
                .absolute()
                .inset_0()
                .on_any_mouse_down(move |_, window, cx| {
                    cx.stop_propagation();
                    on_dismiss(window, cx);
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
