//! Reusable GPUI components and the surfaces they run on (window or popover).
//! May depend on `wabot-core`, never on app state or screens.

pub mod components;
pub mod layout_pref;
#[cfg(not(target_arch = "wasm32"))]
pub mod popover;
#[cfg(target_arch = "wasm32")]
pub mod popover {
    pub fn is_popover(_cx: &gpui::App) -> bool {
        false
    }
    pub fn is_open(_cx: &gpui::App) -> bool {
        false
    }
}
