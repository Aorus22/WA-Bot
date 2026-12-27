//! Foundation shared by every GPUI crate: async runtime, theme engine, icons,
//! router state, text/time helpers and window glass. Knows nothing about
//! components, app state or screens.

pub mod assets;
pub mod navigation;
pub mod runtime;
pub mod theme;
pub mod utils;
pub mod window;

pub use assets::icons;
pub use navigation::router;
pub use utils::{localtime, text_format};
pub use window::material as window_material;
