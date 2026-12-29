use std::collections::HashMap;
use std::path::Path;
use std::sync::LazyLock;

use parking_lot::Mutex;
use zbus::blocking::Connection;
use zbus::zvariant::Value;

use super::Notice;

// Delegate notification timeout/dismissal to the OS notification daemon.
const EXPIRE_DEFAULT: i32 = -1;

// GNOME removes an application's notification source when this bus sender
// disconnects. Share one connection until the process exits, and track the
// last daemon notification ID per chat under the same lock so newer messages
// for the same chat replace the previous one in place instead of stacking.
#[derive(Default)]
struct NotificationState {
    connection: Option<Connection>,
    last_id_by_chat: HashMap<String, u32>,
}

static STATE: LazyLock<Mutex<NotificationState>> =
    LazyLock::new(|| Mutex::new(NotificationState::default()));

pub(super) fn show(notice: &Notice, avatar: Option<&Path>, chat_id: &str) -> Result<u32, zbus::Error> {
    let mut state = STATE.lock();
    let replaces_id = state.last_id_by_chat.get(chat_id).copied().unwrap_or(0);
    let id = notify(&mut state.connection, notice, avatar, replaces_id)?;
    state.last_id_by_chat.insert(chat_id.to_owned(), id);
    Ok(id)
}

fn notify(
    connection: &mut Option<Connection>,
    notice: &Notice,
    avatar: Option<&Path>,
    replaces_id: u32,
) -> Result<u32, zbus::Error> {
    if connection.is_none() {
        *connection = Some(Connection::session()?);
    }
    let icon = avatar.and_then(Path::to_str).unwrap_or("wa-bot");
    let mut hints = HashMap::from([
        ("desktop-entry", Value::from("wa-bot")),
        ("category", Value::from("im.received")),
        ("urgency", Value::from(1u8)),
    ]);
    if notice.silent {
        hints.insert("suppress-sound", Value::from(true));
    } else {
        hints.insert("sound-name", Value::from("message-new-instant"));
    }
    if avatar.is_some() {
        hints.insert("image-path", Value::from(icon));
    }
    let result = connection
        .as_ref()
        .unwrap()
        .call_method(
            Some("org.freedesktop.Notifications"),
            "/org/freedesktop/Notifications",
            Some("org.freedesktop.Notifications"),
            "Notify",
            &(
                "WA Bot",
                replaces_id,
                icon,
                notice.title.as_str(),
                notice.body.as_str(),
                Vec::<&str>::new(),
                hints,
                EXPIRE_DEFAULT,
            ),
        )
        .and_then(|reply| reply.body().deserialize::<u32>());
    if result.is_err() {
        *connection = None;
    }
    result
}
