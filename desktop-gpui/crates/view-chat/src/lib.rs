//! Chat view matching Web ChatPage, ChatSidebar, and ChatArea with 1:1 parity.
//!
//! `chat_page` is the entry point (state + `render`); the other modules hold the
//! pieces it assembles: `sidebar`, `conversation`, `composer`, `sheets`,
//! `dialogs`, `messages`, and chat media, plus data loading and actions.

use std::collections::HashSet;
use std::ops::Range;
use gpui::prelude::FluentBuilder as _;
use gpui::*;
#[cfg(test)]
use core::prelude::v1::test;
use wabot_backend_client::client::HttpClient;
use wabot_backend_client::dto::{CallType, Chat, GroupCache, LinkPreview, Message, MessageReceipt, PinnedMessage, ReactionEntry};
use wabot_backend_client::multipart::SendMediaBuilder;

use wabot_ui::components::{emoji_picker::{EmojiPickerState, EMOJI_CATEGORIES}, toast};
use wabot_ui::components::message_bubble::{MessageBubbleHelper, MessageTicks};
use wabot_ui::components::ui::{
    h_flex, v_flex, Icon, IconName, InputEvent, InputState, Scrollbar, ScrollbarMode, Spinner,
    TextField, TextFieldEvent, Textarea, TextareaState, Tooltip,
};
use wabot_core::icons::*;
use wabot_state::auth::AuthState;
use wabot_state::call::CallManager;
use wabot_state::chat::ChatStore;
use wabot_core::theme::design_system::DesignSystemExt;
use wabot_core::theme::manager::{ActiveTokens, AppThemeExt, ChatTextExt, ThemeManager};
use wabot_core::theme::shape::ShapeExt;
use wabot_core::window_material;
use wabot_state::mentions::render_message_mentions_with_spans;
pub use wabot_ui::layout_pref;
use layout_pref::LayoutKind;


mod chat_actions;
mod chat_page;
mod community;
mod composer;
mod constants;
mod conversation;
mod data;
mod dialogs;
mod group_settings;
mod helpers;
pub mod media;
mod messages;
mod sheets;
mod sidebar;
mod state;

pub(crate) use media::viewer_math::*;
pub(crate) use media::thumbnail::*;
pub use composer::*;
pub use conversation::{MentionText, TextMenuRequest};
pub use chat_page::*;
pub use community::ChatListEntry;
pub(crate) use community::*;
pub(crate) use group_settings::*;
pub use state::*;

pub(crate) use constants::*;
pub(crate) use helpers::*;
pub use helpers::render_avatar;
