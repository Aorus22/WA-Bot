//! WA Bot desktop app core library.

pub mod runtime;
#[cfg(not(target_arch = "wasm32"))]
pub use runtime::TOKIO_RT;

#[cfg(not(target_arch = "wasm32"))]
pub mod backend;
#[cfg(target_arch = "wasm32")]
pub mod backend {
    /// Web builds connect to an already-running backend and never spawn or restart one.
    pub async fn restart(_base_url: &str) -> Result<String, String> {
        Err("Backend restart is not available in the browser".into())
    }
}
#[cfg(target_arch = "wasm32")]
pub use wabot_backend_client::dto::chat;
pub mod components;
pub mod assets;
pub mod navigation;
pub mod notifications;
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
pub mod state;
pub mod theme;
#[cfg(not(target_arch = "wasm32"))]
pub mod tray;
#[cfg(not(target_arch = "wasm32"))]
pub mod updater;
#[cfg(target_arch = "wasm32")]
pub mod updater {
    use std::path::PathBuf;

    pub const CURRENT_VERSION: &str = env!("CARGO_PKG_VERSION");

    #[derive(Debug, Clone, PartialEq, Eq)]
    pub struct UpdateInfo {
        pub version: String,
        pub notes: String,
        pub page_url: String,
        pub appimage_url: Option<String>,
        pub sums_url: Option<String>,
    }

    #[derive(Debug, Clone, PartialEq, Eq)]
    pub enum InstallKind {
        AppImage(PathBuf),
        Package,
        Dev,
    }

    pub fn install_kind() -> InstallKind {
        InstallKind::Dev
    }

    pub fn check() -> Result<Option<UpdateInfo>, String> {
        Err("Updates are not available in the browser".into())
    }

    pub fn download_and_install(
        _info: &UpdateInfo,
        _done: &std::sync::atomic::AtomicU64,
        _total: &std::sync::atomic::AtomicU64,
    ) -> Result<(), String> {
        Err("Updates are not available in the browser".into())
    }

    pub fn spawn_restart() -> Result<(), String> {
        Err("Restart is not available in the browser".into())
    }
}
pub mod utils;
pub mod views;
pub mod window;

// Keep the existing module paths stable for the rest of the app.
pub use assets::icons;
#[cfg(not(target_arch = "wasm32"))]
pub use backend::process as backend_process;
pub use navigation::router;
pub use utils::{localtime, text_format};
#[cfg(not(target_arch = "wasm32"))]
pub use views::chat::media::{video_player, voice_recorder};
pub use window::material as window_material;
