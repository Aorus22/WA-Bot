//! Lightweight single-active audio playback controller for voice notes,
//! audio messages, and WhatsApp sound stickers.
//!
//! Uses `ffplay` (with `mpv` fallback) so clicking a voice message or sound
//! sticker plays its audio clip without autoplay and stops any previously
//! playing audio clip.

use std::collections::HashMap;
use std::process::{Child, Command, Stdio};
use std::sync::{LazyLock, Mutex};
use wabot_core::runtime::Instant;

struct ActivePlayback {
    message_id: String,
    child: Child,
    started_at: Instant,
    offset_secs: f32,
    duration_secs: Option<f32>,
}

static ACTIVE: LazyLock<Mutex<Option<ActivePlayback>>> = LazyLock::new(|| Mutex::new(None));
static DURATION_CACHE: LazyLock<Mutex<HashMap<String, f32>>> =
    LazyLock::new(|| Mutex::new(HashMap::new()));

fn prune_finished(slot: &mut Option<ActivePlayback>) {
    if let Some(ref mut active) = slot {
        if let Ok(Some(_)) = active.child.try_wait() {
            *slot = None;
        }
    }
}

fn spawn_player(audio_url: &str, start_secs: f32) -> std::io::Result<Child> {
    let mut ffplay = Command::new("ffplay");
    ffplay.args(["-nodisp", "-autoexit", "-loglevel", "quiet"]);
    if start_secs > 0.05 {
        ffplay.args(["-ss", &format!("{start_secs:.3}")]);
    }
    ffplay
        .arg(audio_url)
        .stdin(Stdio::null())
        .stdout(Stdio::null())
        .stderr(Stdio::null())
        .spawn()
        .or_else(|_| {
            let mut mpv = Command::new("mpv");
            mpv.args(["--no-video", "--really-quiet"]);
            if start_secs > 0.05 {
                mpv.arg(format!("--start={start_secs:.3}"));
            }
            mpv.arg(audio_url)
                .stdin(Stdio::null())
                .stdout(Stdio::null())
                .stderr(Stdio::null())
                .spawn()
        })
}

fn cached_duration(message_id: &str) -> Option<f32> {
    DURATION_CACHE
        .lock()
        .ok()
        .and_then(|map| map.get(message_id).copied())
}

fn cache_duration(message_id: &str, secs: f32) {
    if let Ok(mut map) = DURATION_CACHE.lock() {
        map.insert(message_id.to_string(), secs);
    }
}

/// Returns true if `message_id` currently has an active audio clip playing.
pub fn is_playing(message_id: &str) -> bool {
    let Ok(mut slot) = ACTIVE.lock() else {
        return false;
    };
    prune_finished(&mut slot);
    slot.as_ref().is_some_and(|a| a.message_id == message_id)
}

/// Returns `(elapsed_secs, duration_secs)` if `message_id` is currently playing.
pub fn playback_progress(message_id: &str) -> Option<(f32, Option<f32>)> {
    let Ok(mut slot) = ACTIVE.lock() else {
        return None;
    };
    prune_finished(&mut slot);
    slot.as_ref()
        .filter(|a| a.message_id == message_id)
        .map(|a| {
            let raw = a.offset_secs + a.started_at.elapsed().as_secs_f32();
            let elapsed = match a.duration_secs {
                Some(dur) if dur > 0.0 => raw.min(dur),
                _ => raw,
            };
            (elapsed, a.duration_secs)
        })
}

/// Stops any currently playing audio clip.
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
    toggle_with_duration(message_id, audio_url, None)
}

/// Toggles playback for `message_id` at `audio_url`, optionally carrying a
/// known duration in seconds (or probing it asynchronously with `ffprobe`).
pub fn toggle_with_duration(
    message_id: &str,
    audio_url: &str,
    duration_hint: Option<u32>,
) -> bool {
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

    if let Ok(child) = spawn_player(audio_url, 0.0) {
        let duration_secs = duration_hint
            .filter(|&d| d > 0)
            .map(|d| d as f32)
            .or_else(|| cached_duration(message_id));
        if let Some(secs) = duration_secs {
            cache_duration(message_id, secs);
        }
        *slot = Some(ActivePlayback {
            message_id: message_id.to_string(),
            child,
            started_at: Instant::now(),
            offset_secs: 0.0,
            duration_secs,
        });
        drop(slot);

        // If duration wasn't provided, probe it in the background with ffprobe
        // so the voice-note waveform progress bar reflects the real length.
        if duration_secs.is_none() {
            let probe_id = message_id.to_string();
            let probe_url = audio_url.to_string();
            std::thread::spawn(move || {
                if let Some(secs) = probe_duration_secs(&probe_url) {
                    cache_duration(&probe_id, secs);
                    if let Ok(mut slot) = ACTIVE.lock() {
                        if let Some(ref mut active) = *slot {
                            if active.message_id == probe_id && active.duration_secs.is_none() {
                                active.duration_secs = Some(secs);
                            }
                        }
                    }
                }
            });
        }
        true
    } else {
        false
    }
}

/// Starts or seeks playback for `message_id` at `fraction` (`0.0..=1.0`) of its duration.
/// Returns true if playback is running after the seek.
pub fn seek_fraction(
    message_id: &str,
    audio_url: &str,
    fraction: f32,
    duration_hint: Option<u32>,
) -> bool {
    let frac = fraction.clamp(0.0, 0.98);

    // Resolve known duration before holding the playback lock.
    let mut duration_secs = duration_hint
        .filter(|&d| d > 0)
        .map(|d| d as f32)
        .or_else(|| cached_duration(message_id));

    if duration_secs.is_none() {
        if let Ok(slot) = ACTIVE.lock() {
            if let Some(active) = slot.as_ref().filter(|a| a.message_id == message_id) {
                duration_secs = active.duration_secs;
            }
        }
    }

    if duration_secs.is_none() {
        if let Some(probed) = probe_duration_secs(audio_url) {
            cache_duration(message_id, probed);
            duration_secs = Some(probed);
        }
    } else if let Some(secs) = duration_secs {
        cache_duration(message_id, secs);
    }

    let target_secs = duration_secs.map_or(0.0, |dur| (dur * frac).max(0.0));

    let Ok(mut slot) = ACTIVE.lock() else {
        return false;
    };
    prune_finished(&mut slot);

    if let Some(mut active) = slot.take() {
        let _ = active.child.kill();
        let _ = active.child.wait();
    }

    if let Ok(child) = spawn_player(audio_url, target_secs) {
        *slot = Some(ActivePlayback {
            message_id: message_id.to_string(),
            child,
            started_at: Instant::now(),
            offset_secs: target_secs,
            duration_secs,
        });
        true
    } else {
        false
    }
}

fn probe_duration_secs(audio_url: &str) -> Option<f32> {
    let output = Command::new("ffprobe")
        .args([
            "-v",
            "error",
            "-show_entries",
            "format=duration",
            "-of",
            "default=noprint_wrappers=1:nokey=1",
            audio_url,
        ])
        .stdin(Stdio::null())
        .stderr(Stdio::null())
        .output()
        .ok()?;
    if !output.status.success() {
        return None;
    }
    let text = String::from_utf8_lossy(&output.stdout);
    let secs = text.trim().parse::<f32>().ok()?;
    if secs.is_finite() && secs > 0.0 {
        Some(secs)
    } else {
        None
    }
}
