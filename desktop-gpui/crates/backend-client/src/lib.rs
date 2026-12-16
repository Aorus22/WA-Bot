pub mod client;
pub mod dto;
pub mod error;
mod interactive;
pub mod multipart;
mod sticker_audio;
pub mod ws;

pub use client::HttpClient;
pub use dto::*;
pub use error::{ClientError, Result};
pub use multipart::{SendMediaBuilder, SendMediaOptions};
pub use ws::{WsClient, WsEvent, WsMessage};
