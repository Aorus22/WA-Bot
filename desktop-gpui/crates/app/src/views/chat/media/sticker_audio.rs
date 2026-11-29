//! Lightweight single-active playback controller for WhatsApp sound stickers.
//!
//! Uses `ffplay` (or `mpv` fallback) so clicking a sound sticker plays its
//! attached audio clip without autoplay and stops any previously playing
//! sticker audio.

use std::process::{Child, Command, Stdio};
use std::sync::{LazyLock, Mutex};

struct ActivePlayback {
    message_id: String,
    child: Child,
}

static ACTIVE: LazyLock<Mutex<Option<ActivePlayback>>> = LazyLock::new(|| Mutex::new(None));

fn prune_finished(slot: &mut Option<ActivePlayback>) {
    if let Some(ref mut active) = slot {
        if let Ok(Some(_)) = active.child.try_wait() {
            *slot = None;
        }
    }
}

/// Returns true if `message_id` currently has an active sound sticker clip playing.
pub fn is_playing(message_id: &str) -> bool {
    let Ok(mut slot) = ACTIVE.lock() else {
        return false;
    };
    prune_finished(&mut slot);
    slot.as_ref().is_some_and(|a| a.message_id == message_id)
}

/// Stops any currently playing sound sticker audio.
pub fn stop_all() {
    if let Ok(mut slot) = ACTIVE.lock() {
        if let Some(mut active) = slot.take() {
            let _ = active.child.kill();
            let _ = active.child.wait();
        }
    }
}

/// Toggles playback for `message_id` at `audio_url`.
/// Returns true if playback started, false if stopped or unavailable.
pub fn toggle(message_id: &str, audio_url: &str) -> bool {
    let Ok(mut slot) = ACTIVE.lock() else {
        return false;
    };
    prune_finished(&mut slot);

    if let Some(mut active) = slot.take() {
        let was_same = active.message_id == message_id;
        let _ = active.child.kill();
        let _ = active.child.wait();
        if was_same {
            return false;
        }
    }

    let spawned = Command::new("ffplay")
        .args(["-nodisp", "-autoexit", "-loglevel", "quiet", audio_url])
        .stdin(Stdio::null())
        .stdout(Stdio::null())
        .stderr(Stdio::null())
        .spawn()
        .or_else(|_| {
            Command::new("mpv")
                .args(["--no-video", "--really-quiet", audio_url])
                .stdin(Stdio::null())
                .stdout(Stdio::null())
                .stderr(Stdio::null())
                .spawn()
        });

    if let Ok(child) = spawned {
        *slot = Some(ActivePlayback {
            message_id: message_id.to_string(),
            child,
        });
        true
    } else {
        false
    }
}
