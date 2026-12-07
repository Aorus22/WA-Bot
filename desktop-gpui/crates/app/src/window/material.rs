//! Window glass and backdrop support.

use gpui::{px, App, BoxShadow, Hsla, Window, WindowBackgroundAppearance};
use wabot_settings::MAX_WINDOW_TRANSPARENCY;

pub const WINDOW_CORNER_RADIUS: f32 = 15.0;

/// Active rounded CSD radius, unchanged when the GTK style is disabled.
pub fn corner_radius(cx: &App) -> f32 {
    crate::theme::manager::ThemeManager::global(cx).shape.radius_window
}
pub const WINDOW_SHADOW_MARGIN: f32 = 16.0;

/// Apply the shared glass tint to an opaque theme color. Transparency is
/// expressed as a percentage, where 100 makes the tint fully transparent.
pub fn glass_fill(color: Hsla, transparency: u8) -> Hsla {
    let transparency = transparency.min(MAX_WINDOW_TRANSPARENCY) as f32 / 100.0;
    color.opacity(1.0 - transparency)
}

/// Request GPUI's compositor blur mode when enabled, falling back to plain
/// transparency otherwise.
pub fn background_appearance(blur_enabled: bool) -> WindowBackgroundAppearance {
    if blur_enabled {
        WindowBackgroundAppearance::Blurred
    } else {
        WindowBackgroundAppearance::Transparent
    }
}

/// Whether the restored app window should draw its inset rounded CSD frame.
pub fn is_framed_window(window: &Window) -> bool {
    !window.is_maximized() && !window.is_fullscreen()
}

/// Paint a soft frame shadow inside the reserved transparent margin.
pub fn frame_shadow() -> Vec<BoxShadow> {
    vec![BoxShadow::new(px(0.0), px(3.0), gpui::rgba(0x0000004D).into())
        .blur_radius(px(10.0))]
}
