//! What the "Chat media" section shows: the kinds of media a download can be
//! limited to and the plain-language reading of its progress.

use wabot_backend_client::dto::{HistoryMediaStatus, StorageUsage};

use super::history_sync::format_duration;

/// A kind of media the user can choose.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct MediaKind {
    /// What the backend calls it.
    pub id: &'static str,
    pub label: &'static str,
    /// Chosen from the start. Videos and documents are big, so they are not.
    pub by_default: bool,
}

pub const MEDIA_KINDS: [MediaKind; 5] = [
    MediaKind { id: "image", label: "Photos", by_default: true },
    MediaKind { id: "sticker", label: "Stickers", by_default: true },
    MediaKind { id: "audio", label: "Audio & voice notes", by_default: true },
    MediaKind { id: "video", label: "Videos", by_default: false },
    MediaKind { id: "document", label: "Documents", by_default: false },
];

pub fn default_kinds() -> Vec<String> {
    MEDIA_KINDS.iter().filter(|k| k.by_default).map(|k| k.id.to_string()).collect()
}

/// True while a download is running or being stopped.
pub fn is_active(state: &str) -> bool {
    matches!(state, "running" | "cancelling")
}

pub fn state_label(state: &str) -> &'static str {
    match state {
        "running" => "Downloading",
        "cancelling" => "Stopping…",
        "completed" => "Done",
        "partial" => "Done, with failures",
        "cancelled" => "Stopped",
        "interrupted" => "Paused",
        "failed" => "Failed",
        _ => "Not run yet",
    }
}

/// "812 B", "34.5 MB", "1.2 GB".
pub fn format_bytes(bytes: u64) -> String {
    if bytes < 1024 {
        return format!("{bytes} B");
    }
    let units = ["KB", "MB", "GB", "TB"];
    let mut value = bytes as f64 / 1024.0;
    let mut unit = 0;
    while value >= 1024.0 && unit < units.len() - 1 {
        value /= 1024.0;
        unit += 1;
    }
    if value >= 100.0 {
        format!("{} {}", value.round() as u64, units[unit])
    } else {
        format!("{value:.1} {}", units[unit])
    }
}

/// Shares of the bar (downloaded, gone from the server, failed), each 0..=1.
pub fn progress_shares(st: &HistoryMediaStatus) -> (f32, f32, f32) {
    if st.total == 0 {
        return (0.0, 0.0, 0.0);
    }
    let share = |n: u64| (n as f32 / st.total as f32).clamp(0.0, 1.0);
    // Media the phone does not have either is "gone" too: the grey part of the bar.
    (share(st.done), share(st.unavailable + st.missing), share(st.failed))
}

/// Structured storage usage pairs ("Chats", "62.0 MB") for metric pills.
pub fn usage_pills(usage: Option<&StorageUsage>) -> Vec<(&'static str, String)> {
    let Some(usage) = usage else { return Vec::new() };
    let mut pills = Vec::new();
    if let Some(bytes) = usage.chat_bytes {
        pills.push(("Chats", format_bytes(bytes)));
    }
    if let Some(bytes) = usage.media_bytes {
        pills.push(("Media", format_bytes(bytes)));
    }
    pills
}

/// "Chats 62.4 MB · Media 540 MB" from the sizes of the two databases; `None`
/// when neither is known.
#[cfg_attr(not(test), allow(dead_code))]
pub fn usage_text(usage: Option<&StorageUsage>) -> Option<String> {
    let pills = usage_pills(usage);
    (!pills.is_empty()).then(|| {
        pills
            .into_iter()
            .map(|(k, v)| format!("{k} {v}"))
            .collect::<Vec<_>>()
            .join(" · ")
    })
}

/// "Downloading · 130 of 9800 files (1%)".
pub fn headline(st: &HistoryMediaStatus) -> String {
    let mut parts = vec![state_label(&st.state).to_string()];
    if st.total > 0 {
        let handled = st.done + st.unavailable + st.failed + st.missing;
        parts.push(format!("{handled} of {} files ({}%)", st.total, (handled * 100 + st.total / 2) / st.total));
    }
    parts.join(" · ")
}

/// How long it ran and, while running, how long is left.
pub fn timing_text(st: &HistoryMediaStatus) -> Option<String> {
    st.started_at?;
    let active = is_active(&st.state);
    let mut parts = vec![format!(
        "{} {}",
        if active { "running for" } else { "ran for" },
        format_duration(st.elapsed_ms / 1000)
    )];
    if active {
        parts.push(match st.eta_ms {
            Some(ms) => format!("about {} left", format_duration(ms / 1000)),
            None => "estimating time…".to_string(),
        });
    }
    Some(parts.join(" · "))
}

/// Structured stat badge for a media download run.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct MediaStat {
    pub label: &'static str,
    pub value: String,
    pub danger: bool,
}

/// Structured breakdown of media download results for compact metric chips.
pub fn result_stats(st: &HistoryMediaStatus) -> Vec<MediaStat> {
    let mut stats = vec![MediaStat {
        label: "Downloaded",
        value: format!("{} ({})", st.done, format_bytes(st.bytes)),
        danger: false,
    }];
    if st.recovered > 0 {
        stats.push(MediaStat {
            label: "Recovered",
            value: st.recovered.to_string(),
            danger: false,
        });
    }
    if st.unavailable > 0 {
        stats.push(MediaStat {
            label: "Expired",
            value: st.unavailable.to_string(),
            danger: false,
        });
    }
    if st.missing > 0 {
        stats.push(MediaStat {
            label: "Missing",
            value: st.missing.to_string(),
            danger: false,
        });
    }
    if st.failed > 0 {
        stats.push(MediaStat {
            label: "Failed",
            value: st.failed.to_string(),
            danger: true,
        });
    }
    stats
}

#[cfg_attr(not(test), allow(dead_code))]
pub fn result_text(st: &HistoryMediaStatus) -> String {
    result_stats(st)
        .into_iter()
        .map(|s| format!("{}: {}", s.label, s.value))
        .collect::<Vec<_>>()
        .join(" · ")
}

/// Why a download stopped before the end, and how many files remain; `None`
/// unless it can be resumed.
pub fn paused_text(st: &HistoryMediaStatus) -> Option<String> {
    if !st.resumable {
        return None;
    }
    let why = match st.state.as_str() {
        "interrupted" => "Paused (restarted)",
        "cancelled" => "Stopped",
        _ => "Paused",
    };
    Some(format!("{why} · {} files left · Resume to continue", st.remaining))
}

/// The last problem worth showing, with how many there were.
pub fn error_text(st: &HistoryMediaStatus) -> Option<String> {
    let last = st.errors.last()?;
    Some(if st.errors.len() > 1 {
        format!("{} (and {} more)", last.message, st.errors.len() - 1)
    } else {
        last.message.clone()
    })
}

/// How many files of a kind a download would try: those WhatsApp's servers may
/// still have, plus the expired ones when the phone is asked.
pub fn files_of_kind(st: Option<&HistoryMediaStatus>, kind: &str, ask_phone: bool) -> u64 {
    let Some(st) = st else { return 0 };
    let available = st.available.get(kind).copied().unwrap_or(0);
    let expired = if ask_phone { st.expired.get(kind).copied().unwrap_or(0) } else { 0 };
    available + expired
}

/// "4826 files selected" for the chosen kinds.
pub fn chosen_text(st: Option<&HistoryMediaStatus>, kinds: &[String], ask_phone: bool) -> String {
    if kinds.is_empty() {
        return "Select at least one media type".to_string();
    }
    let count: u64 = kinds.iter().map(|k| files_of_kind(st, k, ask_phone)).sum();
    format!("{count} files selected")
}

#[cfg(test)]
mod tests {
    use super::*;
    use wabot_backend_client::dto::HistorySyncError;

    fn status(state: &str, total: u64, done: u64) -> HistoryMediaStatus {
        HistoryMediaStatus {
            state: state.into(),
            total,
            done,
            started_at: Some(1_000),
            ..Default::default()
        }
    }

    #[test]
    fn photos_stickers_and_audio_are_chosen_from_the_start() {
        assert_eq!(default_kinds(), ["image", "sticker", "audio"]);
        assert_eq!(MEDIA_KINDS.len(), 5);
    }

    #[test]
    fn states_and_sizes_read_naturally() {
        assert!(is_active("running") && is_active("cancelling"));
        for stopped in ["completed", "partial", "failed", "cancelled", "interrupted", "idle"] {
            assert!(!is_active(stopped), "{stopped}");
        }
        assert_eq!(state_label("interrupted"), "Paused");
        assert_eq!(format_bytes(812), "812 B");
        assert_eq!(format_bytes(35_651_584), "34.0 MB");
        assert_eq!(format_bytes(1_288_490_189), "1.2 GB");
    }

    #[test]
    fn usage_names_the_sizes_that_are_known() {
        assert_eq!(usage_text(None), None);
        assert_eq!(usage_text(Some(&StorageUsage::default())), None);
        let both = StorageUsage { chat_bytes: Some(65_000_000), media_bytes: Some(540 * 1024 * 1024) };
        assert_eq!(usage_text(Some(&both)).unwrap(), "Chats 62.0 MB · Media 540 MB");
        let chat_only = StorageUsage { chat_bytes: Some(2048), media_bytes: None };
        assert_eq!(usage_text(Some(&chat_only)).unwrap(), "Chats 2.0 KB");
    }

    #[test]
    fn the_bar_and_headline_count_every_handled_file() {
        let mut st = status("running", 100, 30);
        st.unavailable = 10;
        st.failed = 5;
        let (done, gone, failed) = progress_shares(&st);
        assert!((done - 0.30).abs() < 1e-6 && (gone - 0.10).abs() < 1e-6 && (failed - 0.05).abs() < 1e-6);
        assert_eq!(headline(&st), "Downloading · 45 of 100 files (45%)");
        assert_eq!(progress_shares(&status("idle", 0, 0)), (0.0, 0.0, 0.0));
        assert_eq!(headline(&status("idle", 0, 0)), "Not run yet");
    }

    #[test]
    fn timing_shows_time_left_only_while_running() {
        let mut st = status("running", 100, 10);
        st.elapsed_ms = 125_000;
        assert_eq!(timing_text(&st).unwrap(), "running for 2 min · estimating time…");
        st.eta_ms = Some(900_000);
        assert_eq!(timing_text(&st).unwrap(), "running for 2 min · about 15 min left");
        st.state = "cancelled".into();
        assert_eq!(timing_text(&st).unwrap(), "ran for 2 min");
        st.started_at = None;
        assert_eq!(timing_text(&st), None);
    }

    #[test]
    fn a_stopped_download_says_why_and_what_is_left() {
        let mut st = status("interrupted", 100, 30);
        st.remaining = 70;
        assert_eq!(paused_text(&st), None);
        st.resumable = true;
        let text = paused_text(&st).unwrap();
        assert!(text.contains("restarted") && text.contains("70 files left") && text.contains("Resume"), "{text}");
        st.state = "cancelled".into();
        assert!(paused_text(&st).unwrap().contains("Stopped"));
    }

    #[test]
    fn results_errors_and_the_chosen_count() {
        let mut st = status("completed", 10, 7);
        st.bytes = 5 * 1024 * 1024;
        assert_eq!(result_text(&st), "Downloaded: 7 (5.0 MB)");
        st.unavailable = 2;
        st.failed = 1;
        let text = result_text(&st);
        assert!(text.contains("Expired: 2") && text.contains("Failed: 1"), "{text}");

        assert_eq!(error_text(&st), None);
        st.errors = vec![
            HistorySyncError { chat_id: None, message: "first".into() },
            HistorySyncError { chat_id: None, message: "second".into() },
        ];
        assert_eq!(error_text(&st).unwrap(), "second (and 1 more)");

        st.available.insert("image".into(), 4826);
        st.available.insert("video".into(), 228);
        let kinds = vec!["image".to_string(), "sticker".to_string()];
        assert_eq!(chosen_text(Some(&st), &kinds, false), "4826 files selected");
        assert_eq!(chosen_text(None, &kinds, false), "0 files selected");
        assert_eq!(chosen_text(Some(&st), &[], false), "Select at least one media type");
        // Expired files count only when the phone is asked.
        st.expired.insert("image".into(), 9000);
        assert_eq!(chosen_text(Some(&st), &kinds, false), "4826 files selected");
        assert_eq!(chosen_text(Some(&st), &kinds, true), "13826 files selected");
        assert_eq!(files_of_kind(Some(&st), "image", true), 13826);

        st.recovered = 3;
        st.missing = 4;
        let text = result_text(&st);
        assert!(text.contains("Recovered: 3") && text.contains("Missing: 4"), "{text}");
    }
}
