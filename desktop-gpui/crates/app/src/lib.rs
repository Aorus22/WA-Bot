//! WA Bot desktop app: the shell, the root gate and the small screens.
//!
//! The rest lives in its own crate so rustc can build it in parallel; see
//! "Crates" in `docs/GPUI-COMPONENTS.md`. The re-exports below keep one import
//! path (`wabot_app::...`) for the entrypoints.

pub mod components;
pub mod views;

pub use wabot_core::{
    assets, icons, localtime, navigation, router, runtime, text_format, theme, utils, window, window_material,
};
pub use wabot_platform::{backend, notifications, updater};
#[cfg(not(target_arch = "wasm32"))]
pub use wabot_platform::tray;
pub use wabot_state as state;
pub use wabot_ui::popover;
