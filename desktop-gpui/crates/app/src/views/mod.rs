//! Application views. The large screens are separate crates.

pub mod auth;
pub mod calls;
pub mod channels;
pub mod documentation;
pub mod root;
pub mod status;

pub use wabot_view_bot as bot;
pub use wabot_view_chat as chat;
pub use wabot_view_settings as settings;

pub use auth::*;
pub use bot::*;
pub use calls::*;
pub use channels::*;
pub use chat::*;
pub use documentation::*;
pub use root::*;
pub use settings::*;
pub use status::*;
