use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::Arc;
#[cfg(not(target_arch = "wasm32"))]
use std::time::Duration;
#[cfg(not(target_arch = "wasm32"))]
use futures_util::{SinkExt, StreamExt};
use serde::{Deserialize, Serialize};
#[cfg(not(target_arch = "wasm32"))]
use tokio::time::sleep;
#[cfg(not(target_arch = "wasm32"))]
use tokio_tungstenite::connect_async;
#[cfg(not(target_arch = "wasm32"))]
use tokio_tungstenite::tungstenite::protocol::frame::coding::CloseCode;
#[cfg(not(target_arch = "wasm32"))]
use tokio_tungstenite::tungstenite::protocol::CloseFrame;
#[cfg(not(target_arch = "wasm32"))]
use tokio_tungstenite::tungstenite::Message as TungsteniteMessage;

use crate::dto::{BotApproval, ChatState, GroupCache, Message, ReactionEntry};

#[derive(Debug, Clone, Serialize, Deserialize, PartialEq)]
pub struct WsMessage {
    #[serde(rename = "type")]
    pub msg_type: String,
    #[serde(default)]
    pub payload: serde_json::Value,
}

#[derive(Debug, Clone, PartialEq)]
pub enum WsEvent {
    Connected,
    Disconnected,
    NewMessage(Box<Message>),
    MessageStatus {
        chat_id: Option<String>,
        id: String,
        status: String,
    },
    MessageDeleted {
        chat_id: String,
        id: String,
    },
    /// Deleted for everyone by the sender; the message stays, flagged.
    MessageRevoked {
        chat_id: String,
        id: String,
        revoked_at: i64,
    },
    MessageEdited {
        chat_id: String,
        id: String,
        content: String,
        /// The message's extra after the edit, which carries its edit history.
        ///
        /// Boxed: `MessageExtra` is a wide struct (every optional payload kind
        /// at once), so inlining it here would make this variant dwarf all the
        /// others in `WsEvent`.
        extra: Option<Box<crate::dto::MessageExtra>>,
    },
    MessageReaction {
        chat_id: String,
        id: String,
        /// The full, authoritative reaction list after the change
        /// (matches the backend's `message_reaction` broadcast).
        reactions: Vec<ReactionEntry>,
    },
    PollUpdate {
        chat_id: String,
        message_id: String,
        payload: serde_json::Value,
    },
    AlbumUpdate {
        chat_id: String,
        message_id: String,
        content: Option<String>,
        payload: serde_json::Value,
    },
    ChatState(ChatState),
    ChatNameUpdate {
        chat_id: String,
        name: String,
        avatar: Option<String>,
        bot: Option<String>,
    },
    /// Partial in-place patch of a chat row; absent fields are untouched.
    ChatUpdate {
        chat_id: String,
        unread: Option<u32>,
        last_msg: Option<String>,
        /// New disappearing-messages timer in seconds (0 = off).
        disappearing_secs: Option<u32>,
        bot: Option<String>,
    },
    /// A message was starred or unstarred (here or on another device).
    MessageStarred {
        chat_id: String,
        id: String,
        starred: bool,
    },
    /// The chat's pinned messages changed: refetch its pins.
    ChatPinsChanged {
        chat_id: String,
    },
    /// Chat deleted on another device (the backend keeps the data).
    ChatDeleted {
        chat_id: String,
    },
    /// Chat cleared on another device: still listed, but empty.
    ChatCleared {
        chat_id: String,
    },
    ChatsChanged {
        reason: String,
    },
    BotsChanged {
        reason: String,
    },
    GroupUpdated {
        chat_id: String,
        group: Option<Box<GroupCache>>,
    },
    StatusNew {
        sender: String,
        id: String,
    },
    ChannelMessage {
        jid: String,
        payload: serde_json::Value,
    },
    ChannelUpdate {
        jid: String,
    },
    ChannelsChanged {
        reason: String,
    },
    ChatPresence {
        chat_id: String,
        presence: String,
    },
    /// Someone started or stopped typing (or recording) in a chat.
    Typing {
        chat_id: String,
        /// Who is typing; empty when the backend does not say.
        sender: String,
        sender_name: Option<String>,
        composing: bool,
        audio: bool,
    },
    /// Muse's live `agent.status` progress line (independent of typing dots).
    BotStatus {
        chat_id: String,
        sender: String,
        status_text: String,
        active: bool,
    },
    /// Muse HITL approval added, updated, settled, or removed.
    BotApproval {
        approval: Box<BotApproval>,
        removed: bool,
    },
    CallEvent {
        event_type: String,
        payload: serde_json::Value,
    },
    QrCode(String),
    AuthSuccess { phone: Option<String> },
    /// The linked account was logged out (here or from the phone); a new QR follows.
    LoggedOut,
    HistorySync(crate::dto::HistorySyncStatus),
    Raw(WsMessage),
}

impl WsMessage {
    fn chat_id_field(&self) -> String {
        self.payload
            .get("chatId")
            .and_then(|v| v.as_str())
            .unwrap_or_default()
            .to_string()
    }

    pub fn to_event(&self) -> WsEvent {
        match self.msg_type.as_str() {
            "qr_code" => {
                let code = self
                    .payload
                    .get("code")
                    .and_then(|v| v.as_str())
                    .unwrap_or_default()
                    .to_string();
                WsEvent::QrCode(code)
            }
            "auth_success" => WsEvent::AuthSuccess {
                phone: self
                    .payload
                    .get("phone")
                    .and_then(|v| v.as_str())
                    .filter(|p| !p.is_empty())
                    .map(String::from),
            },
            "logged_out" => WsEvent::LoggedOut,
            "new_message" => {
                match serde_json::from_value::<Message>(self.payload.clone()) {
                    Ok(msg) => WsEvent::NewMessage(Box::new(msg)),
                    Err(error) => {
                        eprintln!("[websocket] invalid incoming message: {error}");
                        WsEvent::Raw(self.clone())
                    }
                }
            }
            "message_status" => WsEvent::MessageStatus {
                chat_id: self
                    .payload
                    .get("chatId")
                    .and_then(|v| v.as_str())
                    .map(String::from),
                id: self
                    .payload
                    .get("id")
                    .and_then(|v| v.as_str())
                    .unwrap_or_default()
                    .to_string(),
                status: self
                    .payload
                    .get("status")
                    .and_then(|v| v.as_str())
                    .unwrap_or_default()
                    .to_string(),
            },
            "message_deleted" => WsEvent::MessageDeleted {
                chat_id: self
                    .payload
                    .get("chatId")
                    .and_then(|v| v.as_str())
                    .unwrap_or_default()
                    .to_string(),
                id: self
                    .payload
                    .get("id")
                    .and_then(|v| v.as_str())
                    .unwrap_or_default()
                    .to_string(),
            },
            "message_edited" => WsEvent::MessageEdited {
                chat_id: self
                    .payload
                    .get("chatId")
                    .and_then(|v| v.as_str())
                    .unwrap_or_default()
                    .to_string(),
                id: self
                    .payload
                    .get("id")
                    .and_then(|v| v.as_str())
                    .unwrap_or_default()
                    .to_string(),
                content: self
                    .payload
                    .get("content")
                    .and_then(|v| v.as_str())
                    .unwrap_or_default()
                    .to_string(),
                extra: self
                    .payload
                    .get("extra")
                    .and_then(|v| serde_json::from_value(v.clone()).ok())
                    .map(Box::new),
            },
            "message_reaction" => WsEvent::MessageReaction {
                chat_id: self
                    .payload
                    .get("chatId")
                    .and_then(|v| v.as_str())
                    .unwrap_or_default()
                    .to_string(),
                id: self
                    .payload
                    .get("id")
                    .and_then(|v| v.as_str())
                    .unwrap_or_default()
                    .to_string(),
                reactions: self
                    .payload
                    .get("reactions")
                    .and_then(|v| serde_json::from_value(v.clone()).ok())
                    .unwrap_or_default(),
            },
            "poll_update" => WsEvent::PollUpdate {
                chat_id: self
                    .payload
                    .get("chatId")
                    .and_then(|v| v.as_str())
                    .unwrap_or_default()
                    .to_string(),
                // The backend broadcasts `{chatId, id, extra}`.
                message_id: self
                    .payload
                    .get("id")
                    .or_else(|| self.payload.get("messageId"))
                    .and_then(|v| v.as_str())
                    .unwrap_or_default()
                    .to_string(),
                payload: self.payload.clone(),
            },
            "album_update" => WsEvent::AlbumUpdate {
                chat_id: self
                    .payload
                    .get("chatId")
                    .and_then(|v| v.as_str())
                    .unwrap_or_default()
                    .to_string(),
                message_id: self
                    .payload
                    .get("id")
                    .or_else(|| self.payload.get("messageId"))
                    .and_then(|v| v.as_str())
                    .unwrap_or_default()
                    .to_string(),
                content: self
                    .payload
                    .get("content")
                    .and_then(|v| v.as_str())
                    .map(String::from),
                payload: self.payload.clone(),
            },
            "chat_state" => {
                if let Ok(state) = serde_json::from_value::<ChatState>(self.payload.clone()) {
                    WsEvent::ChatState(state)
                } else {
                    WsEvent::Raw(self.clone())
                }
            }
            "chat_name_update" => WsEvent::ChatNameUpdate {
                chat_id: self
                    .payload
                    .get("chatId")
                    .and_then(|v| v.as_str())
                    .unwrap_or_default()
                    .to_string(),
                name: self
                    .payload
                    .get("name")
                    .and_then(|v| v.as_str())
                    .unwrap_or_default()
                    .to_string(),
                avatar: self
                    .payload
                    .get("avatar")
                    .and_then(|v| v.as_str())
                    .map(String::from),
                bot: self
                    .payload
                    .get("bot")
                    .and_then(|v| v.as_str())
                    .filter(|s| !s.is_empty())
                    .map(String::from),
            },
            "chat_update" => WsEvent::ChatUpdate {
                chat_id: self.chat_id_field(),
                unread: self
                    .payload
                    .get("unread")
                    .and_then(|v| v.as_u64())
                    .map(|v| v as u32),
                last_msg: self
                    .payload
                    .get("lastMsg")
                    .and_then(|v| v.as_str())
                    .map(String::from),
                disappearing_secs: self
                    .payload
                    .get("disappearingSecs")
                    .and_then(|v| v.as_u64())
                    .map(|v| v as u32),
                bot: self
                    .payload
                    .get("bot")
                    .and_then(|v| v.as_str())
                    .filter(|s| !s.is_empty())
                    .map(String::from),
            },
            "message_revoked" => WsEvent::MessageRevoked {
                chat_id: self.chat_id_field(),
                id: self
                    .payload
                    .get("id")
                    .and_then(|v| v.as_str())
                    .unwrap_or_default()
                    .to_string(),
                revoked_at: self.payload.get("revokedAt").and_then(|v| v.as_i64()).unwrap_or(0),
            },
            "message_starred" => WsEvent::MessageStarred {
                chat_id: self.chat_id_field(),
                id: self
                    .payload
                    .get("id")
                    .and_then(|v| v.as_str())
                    .unwrap_or_default()
                    .to_string(),
                starred: self.payload.get("starred").and_then(|v| v.as_bool()).unwrap_or(false),
            },
            "chat_pins_changed" => WsEvent::ChatPinsChanged { chat_id: self.chat_id_field() },
            "chat_deleted" => WsEvent::ChatDeleted { chat_id: self.chat_id_field() },
            "chat_cleared" => WsEvent::ChatCleared { chat_id: self.chat_id_field() },
            "chats_changed" => WsEvent::ChatsChanged {
                reason: self
                    .payload
                    .get("reason")
                    .and_then(|v| v.as_str())
                    .unwrap_or_default()
                    .to_string(),
            },
            "bots_changed" => WsEvent::BotsChanged {
                reason: self
                    .payload
                    .get("reason")
                    .and_then(|v| v.as_str())
                    .unwrap_or_default()
                    .to_string(),
            },
            "group_updated" => WsEvent::GroupUpdated {
                chat_id: self.chat_id_field(),
                group: self
                    .payload
                    .get("group")
                    .and_then(|g| serde_json::from_value(g.clone()).ok())
                    .map(Box::new),
            },
            "status_new" => WsEvent::StatusNew {
                sender: self
                    .payload
                    .get("sender")
                    .and_then(|v| v.as_str())
                    .unwrap_or_default()
                    .to_string(),
                id: self
                    .payload
                    .get("id")
                    .and_then(|v| v.as_str())
                    .unwrap_or_default()
                    .to_string(),
            },
            "channel_message" => WsEvent::ChannelMessage {
                jid: self
                    .payload
                    .get("jid")
                    .and_then(|v| v.as_str())
                    .unwrap_or_default()
                    .to_string(),
                payload: self.payload.clone(),
            },
            "channel_update" => WsEvent::ChannelUpdate {
                jid: self
                    .payload
                    .get("jid")
                    .and_then(|v| v.as_str())
                    .unwrap_or_default()
                    .to_string(),
            },
            "channels_changed" => WsEvent::ChannelsChanged {
                reason: self
                    .payload
                    .get("reason")
                    .and_then(|v| v.as_str())
                    .unwrap_or_default()
                    .to_string(),
            },
            "chat_presence" => WsEvent::Typing {
                chat_id: self.chat_id_field(),
                sender: self
                    .payload
                    .get("sender")
                    .and_then(|v| v.as_str())
                    .unwrap_or_default()
                    .to_string(),
                sender_name: self
                    .payload
                    .get("senderName")
                    .and_then(|v| v.as_str())
                    .filter(|name| !name.trim().is_empty())
                    .map(str::to_string),
                composing: self.payload.get("state").and_then(|v| v.as_str()) == Some("composing"),
                audio: self.payload.get("media").and_then(|v| v.as_str()) == Some("audio"),
            },
            "bot_status" => WsEvent::BotStatus {
                chat_id: self.chat_id_field(),
                sender: self
                    .payload
                    .get("sender")
                    .and_then(|v| v.as_str())
                    .unwrap_or_default()
                    .to_string(),
                status_text: self
                    .payload
                    .get("statusText")
                    .and_then(|v| v.as_str())
                    .unwrap_or_default()
                    .to_string(),
                active: self
                    .payload
                    .get("active")
                    .and_then(|v| v.as_bool())
                    .unwrap_or(false),
            },
            "bot_approval" => {
                let removed = self
                    .payload
                    .get("removed")
                    .and_then(|v| v.as_bool())
                    .unwrap_or(false);
                match self
                    .payload
                    .get("approval")
                    .cloned()
                    .and_then(|v| serde_json::from_value::<BotApproval>(v).ok())
                {
                    Some(approval) => WsEvent::BotApproval {
                        approval: Box::new(approval),
                        removed,
                    },
                    None => WsEvent::Raw(self.clone()),
                }
            }
            "presence" => WsEvent::ChatPresence {
                chat_id: self
                    .payload
                    .get("chatId")
                    .or_else(|| self.payload.get("jid"))
                    .and_then(|v| v.as_str())
                    .unwrap_or_default()
                    .to_string(),
                presence: self
                    .payload
                    .get("presence")
                    .and_then(|v| v.as_str())
                    .unwrap_or_default()
                    .to_string(),
            },
            "history_sync" => {
                if let Ok(status) = serde_json::from_value::<crate::dto::HistorySyncStatus>(self.payload.clone()) {
                    WsEvent::HistorySync(status)
                } else {
                    WsEvent::Raw(self.clone())
                }
            }
            s if s.starts_with("call.") => WsEvent::CallEvent {
                event_type: s.to_string(),
                payload: self.payload.clone(),
            },
            _ => WsEvent::Raw(self.clone()),
        }
    }
}

pub type UrlResolver = Arc<dyn Fn() -> String + Send + Sync>;

#[derive(Clone)]
pub struct WsClient {
    url_resolver: UrlResolver,
    user_id: Option<String>,
    sender: flume::Sender<WsEvent>,
    receiver: flume::Receiver<WsEvent>,
    is_running: Arc<AtomicBool>,
    is_connected: Arc<AtomicBool>,
}

impl WsClient {
    pub fn new(url_resolver: UrlResolver, user_id: Option<String>) -> Self {
        let (sender, receiver) = flume::unbounded();
        Self {
            url_resolver,
            user_id,
            sender,
            receiver,
            is_running: Arc::new(AtomicBool::new(false)),
            is_connected: Arc::new(AtomicBool::new(false)),
        }
    }

    pub fn from_static_url(url: impl Into<String>, user_id: Option<String>) -> Self {
        let static_url = url.into();
        let resolver = Arc::new(move || static_url.clone());
        Self::new(resolver, user_id)
    }

    pub fn is_connected(&self) -> bool {
        self.is_connected.load(Ordering::SeqCst)
    }

    pub fn is_running(&self) -> bool {
        self.is_running.load(Ordering::SeqCst)
    }

    pub fn subscribe(&self) -> flume::Receiver<WsEvent> {
        self.receiver.clone()
    }

    #[cfg(not(target_arch = "wasm32"))]
    pub fn start(&self) {
        if self
            .is_running
            .compare_exchange(false, true, Ordering::SeqCst, Ordering::SeqCst)
            .is_err()
        {
            return;
        }

        let is_running = Arc::clone(&self.is_running);
        let is_connected = Arc::clone(&self.is_connected);
        let url_resolver = Arc::clone(&self.url_resolver);
        let user_id = self.user_id.clone();
        let sender = self.sender.clone();

        tokio::spawn(async move {
            while is_running.load(Ordering::SeqCst) {
                let ws_url = (url_resolver)();
                if ws_url.is_empty() {
                    sleep(Duration::from_millis(500)).await;
                    continue;
                }

                match connect_async(&ws_url).await {
                    Ok((mut stream, _)) => {
                        is_connected.store(true, Ordering::SeqCst);
                        let _ = sender.send(WsEvent::Connected);

                        // 1. Send authenticate handshake if user_id is provided
                        if let Some(ref uid) = user_id {
                            let auth_payload = serde_json::json!({
                                "type": "authenticate",
                                "payload": {
                                    "userId": uid
                                }
                            });
                            let _ = stream
                                .send(TungsteniteMessage::Text(auth_payload.to_string().into()))
                                .await;
                        }

                        let mut normal_close = false;
                        let mut ping_interval = tokio::time::interval(Duration::from_secs(20));
                        // Consume the immediate first tick so we ping after 20s.
                        ping_interval.tick().await;
                        let mut last_activity = tokio::time::Instant::now();
                        const READ_TIMEOUT: Duration = Duration::from_secs(45);

                        loop {
                            tokio::select! {
                                msg_opt = stream.next() => {
                                    let Some(msg_res) = msg_opt else {
                                        break;
                                    };
                                    last_activity = tokio::time::Instant::now();
                                    match msg_res {
                                        Ok(TungsteniteMessage::Text(text)) => {
                                            if let Ok(msg) = serde_json::from_str::<WsMessage>(&text) {
                                                let _ = sender.send(msg.to_event());
                                            }
                                        }
                                        Ok(TungsteniteMessage::Close(frame)) => {
                                            if let Some(CloseFrame { code, .. }) = frame {
                                                if code == CloseCode::Normal {
                                                    normal_close = true;
                                                }
                                            }
                                            break;
                                        }
                                        Ok(_) => {}
                                        Err(_) => break,
                                    }
                                }
                                _ = ping_interval.tick() => {
                                    if last_activity.elapsed() >= READ_TIMEOUT {
                                        eprintln!("[websocket] Read timeout ({:?}), reconnecting...", READ_TIMEOUT);
                                        break;
                                    }
                                    if stream.send(TungsteniteMessage::Ping(Vec::new().into())).await.is_err() {
                                        eprintln!("[websocket] Ping failed, reconnecting...");
                                        break;
                                    }
                                }
                            }
                        }

                        is_connected.store(false, Ordering::SeqCst);
                        let _ = sender.send(WsEvent::Disconnected);

                        if normal_close || !is_running.load(Ordering::SeqCst) {
                            break;
                        }

                        // Reconnect backoff ~3s
                        sleep(Duration::from_millis(3000)).await;
                    }
                    Err(_) => {
                        is_connected.store(false, Ordering::SeqCst);
                        if !is_running.load(Ordering::SeqCst) {
                            break;
                        }
                        // Reconnect backoff ~3s
                        sleep(Duration::from_millis(3000)).await;
                    }
                }
            }
            is_running.store(false, Ordering::SeqCst);
            is_connected.store(false, Ordering::SeqCst);
        });
    }

    #[cfg(target_arch = "wasm32")]
    pub fn start(&self) {
        use wasm_bindgen::closure::Closure;
        use wasm_bindgen::JsCast;

        if self
            .is_running
            .compare_exchange(false, true, Ordering::SeqCst, Ordering::SeqCst)
            .is_err()
        {
            return;
        }

        let ws_url = (self.url_resolver)();
        if ws_url.is_empty() {
            self.is_running.store(false, Ordering::SeqCst);
            return;
        }

        let Ok(ws) = web_sys::WebSocket::new(&ws_url) else {
            self.is_running.store(false, Ordering::SeqCst);
            return;
        };

        let is_connected = Arc::clone(&self.is_connected);
        let is_running = Arc::clone(&self.is_running);
        let sender = self.sender.clone();
        let user_id = self.user_id.clone();

        {
            let ws_open = ws.clone();
            let is_connected = Arc::clone(&is_connected);
            let sender = sender.clone();
            let on_open = Closure::<dyn FnMut()>::new(move || {
                is_connected.store(true, Ordering::SeqCst);
                let _ = sender.send(WsEvent::Connected);
                if let Some(ref uid) = user_id {
                    let auth_payload = serde_json::json!({
                        "type": "authenticate",
                        "payload": { "userId": uid }
                    });
                    let _ = ws_open.send_with_str(&auth_payload.to_string());
                }
            });
            ws.set_onopen(Some(on_open.as_ref().unchecked_ref()));
            on_open.forget();
        }

        {
            let sender = sender.clone();
            let on_message = Closure::<dyn FnMut(web_sys::MessageEvent)>::new(
                move |e: web_sys::MessageEvent| {
                if let Some(text) = e.data().as_string() {
                    if let Ok(msg) = serde_json::from_str::<WsMessage>(&text) {
                        let _ = sender.send(msg.to_event());
                    }
                }
            });
            ws.set_onmessage(Some(on_message.as_ref().unchecked_ref()));
            on_message.forget();
        }

        {
            let on_close = Closure::<dyn FnMut(web_sys::CloseEvent)>::new(move |_| {
                is_connected.store(false, Ordering::SeqCst);
                is_running.store(false, Ordering::SeqCst);
                let _ = sender.send(WsEvent::Disconnected);
            });
            ws.set_onclose(Some(on_close.as_ref().unchecked_ref()));
            on_close.forget();
        }
    }

    pub fn stop(&self) {
        self.is_running.store(false, Ordering::SeqCst);
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn event(msg_type: &str, payload: serde_json::Value) -> WsEvent {
        WsMessage { msg_type: msg_type.into(), payload }.to_event()
    }

    #[test]
    fn new_messages_preserve_backend_notification_policy() {
        for suppressed in [false, true] {
            let WsEvent::NewMessage(msg) = event("new_message", serde_json::json!({
                "id": "m1", "chatId": "123@g.us", "notificationSuppressed": suppressed
            })) else { panic!("expected new_message") };
            assert_eq!(msg.notification_suppressed, suppressed);
        }
        let WsEvent::NewMessage(msg) = event("new_message", serde_json::json!({
            "id": "m1", "chatId": "123@g.us"
        })) else { panic!("expected legacy new_message") };
        assert!(!msg.notification_suppressed);
    }

    #[test]
    fn message_edited_carries_the_edit_history() {
        let WsEvent::MessageEdited { content, extra, .. } = event("message_edited", serde_json::json!({
            "chatId": "a@s.whatsapp.net", "id": "m1", "content": "second",
            "extra": {"edits": [{"content": "first", "timestamp": 1000}], "editedAt": 2000}
        })) else { panic!("expected message_edited") };
        assert_eq!(content, "second");
        let extra = extra.expect("extra");
        assert_eq!(extra.edits.len(), 1);
        assert_eq!(extra.edits[0].content, "first");
        assert_eq!(extra.edited_at, Some(2000));
    }

    #[test]
    fn chat_presence_is_a_typing_event() {
        assert_eq!(
            event("chat_presence", serde_json::json!({
                "chatId": "g@g.us", "sender": "628@s.whatsapp.net", "senderName": "Budi",
                "state": "composing", "media": "audio"
            })),
            WsEvent::Typing {
                chat_id: "g@g.us".into(),
                sender: "628@s.whatsapp.net".into(),
                sender_name: Some("Budi".into()),
                composing: true,
                audio: true,
            }
        );
        let WsEvent::Typing { composing, audio, sender_name, .. } = event("chat_presence", serde_json::json!({
            "chatId": "a@s.whatsapp.net", "state": "paused", "media": "text", "senderName": ""
        })) else { panic!("expected typing") };
        assert!(!composing && !audio && sender_name.is_none());
    }

    #[test]
    fn parses_targeted_chat_events() {
        assert_eq!(
            event("chat_update", serde_json::json!({"chatId": "a@s.whatsapp.net", "unread": 0})),
            WsEvent::ChatUpdate { chat_id: "a@s.whatsapp.net".into(), unread: Some(0), last_msg: None, disappearing_secs: None, bot: None }
        );
        assert_eq!(
            event("chat_update", serde_json::json!({"chatId": "a@s.whatsapp.net", "lastMsg": ""})),
            WsEvent::ChatUpdate { chat_id: "a@s.whatsapp.net".into(), unread: None, last_msg: Some(String::new()), disappearing_secs: None, bot: None }
        );
        assert_eq!(
            event("chat_deleted", serde_json::json!({"chatId": "a@s.whatsapp.net"})),
            WsEvent::ChatDeleted { chat_id: "a@s.whatsapp.net".into() }
        );
        assert_eq!(
            event("chat_cleared", serde_json::json!({"chatId": "a@s.whatsapp.net"})),
            WsEvent::ChatCleared { chat_id: "a@s.whatsapp.net".into() }
        );
    }

    #[test]
    fn a_revoked_message_is_flagged_not_removed() {
        assert_eq!(
            event("message_revoked", serde_json::json!({"chatId": "a@s.whatsapp.net", "id": "m1", "revokedAt": 1700000000000i64})),
            WsEvent::MessageRevoked { chat_id: "a@s.whatsapp.net".into(), id: "m1".into(), revoked_at: 1700000000000 }
        );
    }

    #[test]
    fn parses_star_pin_and_disappearing_events() {
        assert_eq!(
            event("message_starred", serde_json::json!({"chatId": "a@s.whatsapp.net", "id": "m1", "starred": true})),
            WsEvent::MessageStarred { chat_id: "a@s.whatsapp.net".into(), id: "m1".into(), starred: true }
        );
        assert_eq!(
            event("chat_pins_changed", serde_json::json!({"chatId": "g@g.us"})),
            WsEvent::ChatPinsChanged { chat_id: "g@g.us".into() }
        );
        assert_eq!(
            event("chat_update", serde_json::json!({"chatId": "g@g.us", "disappearingSecs": 604800})),
            WsEvent::ChatUpdate {
                chat_id: "g@g.us".into(),
                unread: None,
                last_msg: None,
                disappearing_secs: Some(604_800),
                bot: None,
            }
        );
    }
}
