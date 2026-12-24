use thiserror::Error;

#[derive(Debug, Error)]
pub enum ClientError {
    #[cfg(not(target_arch = "wasm32"))]
    #[error("HTTP request error: {0}")]
    Http(#[from] reqwest::Error),

    #[cfg(target_arch = "wasm32")]
    #[error("HTTP request error: {0}")]
    Http(String),

    #[error("JSON error: {0}")]
    Json(#[from] serde_json::Error),

    #[cfg(not(target_arch = "wasm32"))]
    #[error("API error (status {status}): {message}")]
    Api {
        status: reqwest::StatusCode,
        message: String,
    },

    #[cfg(target_arch = "wasm32")]
    #[error("API error (status {status}): {message}")]
    Api {
        status: crate::http_shim::StatusCode,
        message: String,
    },

    #[error("WebSocket error: {0}")]
    WebSocket(String),

    #[error("IO error: {0}")]
    Io(#[from] std::io::Error),

    #[error("{0}")]
    Custom(String),
}

pub type Result<T> = std::result::Result<T, ClientError>;

impl ClientError {
    /// The backend answered 404 (for a lookup: nothing there).
    pub fn is_not_found(&self) -> bool {
        #[cfg(not(target_arch = "wasm32"))]
        {
            matches!(self, ClientError::Api { status, .. } if *status == reqwest::StatusCode::NOT_FOUND)
        }
        #[cfg(target_arch = "wasm32")]
        {
            matches!(self, ClientError::Api { status, .. } if *status == crate::http_shim::StatusCode::NOT_FOUND)
        }
    }
}
