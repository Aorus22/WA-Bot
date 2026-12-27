//! OS integration: the bundled backend process, in-app updates, the tray icon and
//! desktop notifications. Browser builds get stubs with the same names.

#[cfg(not(target_arch = "wasm32"))]
pub mod backend;
#[cfg(target_arch = "wasm32")]
pub mod backend {
    /// Web builds connect to an already-running backend and never spawn or restart one.
    pub async fn restart(_base_url: &str) -> Result<String, String> {
        Err("Backend restart is not available in the browser".into())
    }
}
pub mod notifications;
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
