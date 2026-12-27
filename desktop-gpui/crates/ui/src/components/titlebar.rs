//! Frameless window title bar with drag area and window control buttons.

use gpui::{
    div, prelude::FluentBuilder as _, px, rgb, svg, App, InteractiveElement, IntoElement, MouseButton, ParentElement,
    RenderOnce, Styled, Window, WindowControlArea,
};
use crate::components::ui::h_flex;
#[cfg(target_os = "windows")]
use raw_window_handle::{HasWindowHandle, RawWindowHandle};

use wabot_core::icons::{MAXIMIZE_SVG, MINIMIZE_SVG, RESTORE_SVG, X_SVG};
use wabot_core::theme::design_system::{DesignSystemExt, WindowControlStyle};
use wabot_core::theme::manager::AppThemeExt;
use wabot_core::theme::shape::ShapeExt;
use wabot_core::theme::surface::SurfaceExt;
use wabot_core::window_material;

pub const TITLEBAR_HEIGHT: f32 = 48.0;

/// Check if the window is currently maximized.
pub fn is_window_maximized(window: &Window) -> bool {
    #[cfg(target_os = "windows")]
    {
        if let Ok(handle) = HasWindowHandle::window_handle(window) {
            if let RawWindowHandle::Win32(h) = handle.as_raw() {
                let hwnd = h.hwnd.get();
                extern "system" {
                    fn IsZoomed(hwnd: isize) -> i32;
                }
                return unsafe { IsZoomed(hwnd) != 0 };
            }
        }
    }
    window.is_maximized()
}

/// Toggle maximize / restore matching webterm implementation.
pub fn toggle_maximize(window: &mut Window) -> bool {
    #[cfg(target_os = "windows")]
    {
        if let Ok(handle) = HasWindowHandle::window_handle(window) {
            if let RawWindowHandle::Win32(h) = handle.as_raw() {
                let hwnd = h.hwnd.get();
                extern "system" {
                    fn IsZoomed(hwnd: isize) -> i32;
                    fn ShowWindowAsync(hwnd: isize, nCmdShow: i32) -> i32;
                    fn DwmSetWindowAttribute(
                        hwnd: isize,
                        dwAttribute: u32,
                        pvAttribute: *const std::ffi::c_void,
                        cbAttribute: u32,
                    ) -> i32;
                    fn RedrawWindow(
                        hwnd: isize,
                        lprcUpdate: *const std::ffi::c_void,
                        hrgnUpdate: isize,
                        flags: u32,
                    ) -> i32;
                }
                const SW_RESTORE: i32 = 9;
                const SW_MAXIMIZE: i32 = 3;
                const RDW_INVALIDATE: u32 = 0x0001;
                const RDW_UPDATENOW: u32 = 0x0100;
                const RDW_ALLCHILDREN: u32 = 0x0080;

                let is_max = unsafe { IsZoomed(hwnd) != 0 };
                let dark: i32 = 1;

                unsafe {
                    DwmSetWindowAttribute(hwnd, 20, &dark as *const _ as _, 4);
                    DwmSetWindowAttribute(hwnd, 19, &dark as *const _ as _, 4);

                    if is_max {
                        ShowWindowAsync(hwnd, SW_RESTORE);
                    } else {
                        ShowWindowAsync(hwnd, SW_MAXIMIZE);
                    }
                    RedrawWindow(
                        hwnd,
                        std::ptr::null(),
                        0,
                        RDW_INVALIDATE | RDW_UPDATENOW | RDW_ALLCHILDREN,
                    );
                }

                window.on_next_frame(|window, _cx| {
                    window.refresh();
                });

                return !is_max;
            }
        }
    }
    let was_max = window.is_maximized();
    window.zoom_window();
    window.on_next_frame(|window, _cx| {
        window.refresh();
    });
    !was_max
}

const MINIMIZE_WIDTH: f32 = 34.0;
const MAXIMIZE_WIDTH: f32 = 34.0;
const CLOSE_WIDTH: f32 = 36.0;
/// Room the window controls take at the right edge, with their separator.
pub const CONTROLS_WIDTH: f32 = MINIMIZE_WIDTH + MAXIMIZE_WIDTH + CLOSE_WIDTH + 1.0;
/// Windows 11 caption buttons are 46px wide, flush with no separator.
const WINUI_BUTTON_WIDTH: f32 = 46.0;
const WINUI_CLOSE_HOVER: u32 = 0xc42b1c;

fn controls_width(winui: bool) -> f32 {
    if winui {
        WINUI_BUTTON_WIDTH * 3.0
    } else {
        CONTROLS_WIDTH
    }
}

/// Width the window controls take over a header: none in a panel popover,
/// which has no window chrome.
pub fn controls_room(cx: &App) -> f32 {
    if crate::popover::is_popover(cx) {
        0.0
    } else {
        controls_width(cx.shape().winui)
    }
}

/// Empty space that moves the window when dragged.
pub fn drag_area() -> gpui::Div {
    div()
        .flex_1()
        .h_full()
        .window_control_area(WindowControlArea::Drag)
        .on_mouse_down(MouseButton::Left, |_, window, cx| {
            // The compositor takes over the drag and swallows the release, so a
            // selection begun by this press would stay armed and grow with the
            // pointer afterwards.
            gpui_base::GlobalState::suppress_text_selection(cx);
            window.defer(cx, |window, cx| gpui_base::TextSelection::clear(window, cx));
            window.start_window_move();
        })
}

/// Minimize, maximize/restore and close.
fn control_buttons(window: &Window, cx: &App) -> gpui::Div {
    let theme = cx.app_theme();
    let shape = cx.shape();
    let surface = cx.surface();
    let chrome = cx.design_system().chrome;
    let hover_bg = surface.control_hover;
    let is_max = is_window_maximized(window);
    let framed = window_material::is_framed_window(window);
    let circular = matches!(
        chrome.window_controls,
        WindowControlStyle::Circular | WindowControlStyle::CircularOutlined
    );
    let outlined = chrome.window_controls == WindowControlStyle::CircularOutlined;
    let (min_w, max_w, close_w) = match chrome.window_control_width {
        Some(w) => (w, w, w),
        None => (MINIMIZE_WIDTH, MAXIMIZE_WIDTH, CLOSE_WIDTH),
    };
    let compact = chrome.window_control_width.is_some();
    let glyph = if compact { 10.0 } else { 12.0 };
    let close_glyph = if compact { 12.0 } else { 13.0 };
    let close_hover = if compact { WINUI_CLOSE_HOVER } else { 0xe81123 };
    h_flex()
        .items_center()
        .h_full()
        .child(
            div()
                .id("btn-min")
                .flex()
                .items_center()
                .justify_center()
                .w(px(min_w))
                .h_full()
                .when(circular, |s| {
                    s.child(
                        div()
                            .flex()
                            .items_center()
                            .justify_center()
                            .size(px(shape.titlebar_control_size))
                            .rounded_full()
                            .bg(surface.glass(theme.foreground.opacity(0.10)))
                            .when(outlined, |b| b.border_1().border_color(surface.control_stroke))
                            .text_color(theme.foreground)
                            .hover(|s| s.bg(hover_bg))
                            .child(
                                svg()
                                    .data(MINIMIZE_SVG)
                                    .size(px(12.0))
                                    .text_color(theme.foreground),
                            ),
                    )
                })
                .when(!circular, |s| {
                    s.hover(|s| s.bg(hover_bg))
                        .child(svg().data(MINIMIZE_SVG).size(px(glyph)).text_color(theme.foreground))
                })
                .cursor_pointer()
                .on_mouse_down(MouseButton::Left, |_, window, _| {
                    window.minimize_window();
                }),
        )
        .child(
            div()
                .id("btn-max")
                .flex()
                .items_center()
                .justify_center()
                .w(px(max_w))
                .h_full()
                .when(circular, |s| {
                    s.child(
                        div()
                            .flex()
                            .items_center()
                            .justify_center()
                            .size(px(shape.titlebar_control_size))
                            .rounded_full()
                            .bg(surface.glass(theme.foreground.opacity(0.10)))
                            .when(outlined, |b| b.border_1().border_color(surface.control_stroke))
                            .text_color(theme.foreground)
                            .hover(|s| s.bg(hover_bg))
                            .child(
                                svg()
                                    .data(if is_max { RESTORE_SVG } else { MAXIMIZE_SVG })
                                    .size(px(12.0))
                                    .text_color(theme.foreground),
                            ),
                    )
                })
                .when(!circular, |s| {
                    s.hover(|s| s.bg(hover_bg)).child(
                        svg()
                            .data(if is_max { RESTORE_SVG } else { MAXIMIZE_SVG })
                            .size(px(glyph))
                            .text_color(theme.foreground),
                    )
                })
                .cursor_pointer()
                .on_mouse_down(MouseButton::Left, |_, window, _| {
                    toggle_maximize(window);
                }),
        )
        .child(
            div()
                .id("btn-close")
                .flex()
                .items_center()
                .justify_center()
                .w(px(close_w))
                .h_full()
                .when(circular, |s| {
                    s.child(
                        div()
                            .flex()
                            .items_center()
                            .justify_center()
                            .size(px(shape.titlebar_control_size))
                            .rounded_full()
                            .bg(surface.glass(theme.foreground.opacity(0.10)))
                            .when(outlined, |b| b.border_1().border_color(surface.control_stroke))
                            .text_color(theme.foreground)
                            .hover(|s| s.bg(rgb(0xe81123)).text_color(rgb(0xffffff)))
                            .child(
                                svg()
                                    .data(X_SVG)
                                    .size(px(13.0))
                                    .text_color(theme.foreground),
                            ),
                    )
                })
                .when(!circular, |s| {
                    s.when(framed, |s| s.rounded_tr(px(shape.radius_window)))
                        .hover(|s| s.bg(rgb(close_hover)).text_color(rgb(0xffffff)))
                        .child(svg().data(X_SVG).size(px(close_glyph)).text_color(theme.foreground))
                })
                .cursor_pointer()
                .on_mouse_down(MouseButton::Left, |_, window, _| {
                    window.remove_window();
                }),
        )
}

/// The window controls, set into the top right corner over the page, after a
/// thin separator. The page's own header leaves `CONTROLS_WIDTH` free there.
pub fn controls_overlay(window: &Window, cx: &App) -> gpui::AnyElement {
    if crate::popover::is_popover(cx) || !cx.design_system().chrome.show_window_controls {
        return div().into_any_element();
    }
    let chrome = cx.design_system().chrome;
    h_flex()
        .absolute()
        .top_0()
        .right_0()
        .h(px(cx.shape().header_height))
        .w(px(controls_width(chrome.window_control_width.is_some())))
        .when_some(chrome.controls_overlay_inset, |controls, (top, right, height)| {
            controls.top(px(top)).right(px(right)).h(px(height))
        })
        .items_center()
        .occlude()
        .when(chrome.controls_separator, |s| {
            s.child(div().w(px(1.0)).h(px(24.0)).bg(cx.surface().border.opacity(0.7)))
        })
        .child(control_buttons(window, cx))
        .into_any_element()
}

#[derive(Default, IntoElement)]
pub struct AppTitleBar {
    attached_to_sidebar: bool,
}

impl AppTitleBar {
    pub fn new() -> Self {
        Self::default()
    }

    /// Omit the top-left window corner rounding when the titlebar sits beside
    /// a full-height navigation sidebar.
    pub fn attached_to_sidebar(mut self) -> Self {
        self.attached_to_sidebar = true;
        self
    }
}

impl RenderOnce for AppTitleBar {
    fn render(self, window: &mut Window, cx: &mut App) -> impl IntoElement {
        // A panel popover has no window chrome.
        if crate::popover::is_popover(cx) {
            return div().into_any_element();
        }
        let theme = cx.app_theme();
        let shape = cx.shape();
        let surface = cx.surface();
        let framed = window_material::is_framed_window(window);
        let window_active = window.is_window_active();
        let header_background = if window_active {
            surface.titlebar_background
        } else {
            surface.titlebar_backdrop
        };
        let border = surface.titlebar_border;

        let compact_label = cx.design_system().chrome.titlebar_compact_label;
        h_flex()
            .id("app-titlebar")
            .w_full()
            .h(px(shape.titlebar_height))
            .bg(header_background)
            .border_b_1()
            .border_color(border)
            .items_center()
            .justify_between()
            .pl_3()
            .flex_shrink_0()
            .when(framed, |s| {
                s.rounded_tr(px(shape.radius_window))
                    .when(!self.attached_to_sidebar, |s| s.rounded_tl(px(shape.radius_window)))
            })
            // NOTE: Do not set window_control_area(Drag) here so children remain interactive!
            .child(
                h_flex().items_center().gap_2().child(
                    div()
                        .when(!compact_label, |s| s.text_sm().font_weight(gpui::FontWeight::SEMIBOLD))
                        .when(compact_label, |s| s.text_xs().font_weight(gpui::FontWeight::NORMAL))
                        .text_color(theme.foreground)
                        .opacity(if window_active { 1.0 } else { surface.titlebar_unfocused_opacity })
                        .child("WA Bot"),
                ),
            )
            .child(drag_area())
            .child(control_buttons(window, cx))
            .into_any_element()
    }
}
