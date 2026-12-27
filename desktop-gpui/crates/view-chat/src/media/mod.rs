//! Chat-only media viewers and playback/capture support.

mod image_viewer;
pub(crate) mod sticker_audio;
pub(crate) mod thumbnail;
#[cfg(not(target_arch = "wasm32"))]
pub mod video_player;
#[cfg(target_arch = "wasm32")]
pub mod video_player {
    use std::sync::Arc;

    #[derive(Clone, Debug)]
    pub struct VideoInfo {
        pub width: u32,
        pub height: u32,
        pub duration: f32,
        pub has_audio: bool,
    }

    impl VideoInfo {
        pub fn frame_size(&self) -> (u32, u32) {
            (self.width, self.height)
        }
    }

    pub struct VideoPlayer {
        info: VideoInfo,
    }

    impl VideoPlayer {
        pub fn start(
            _url: &str,
            _info: VideoInfo,
            _at: f32,
            _volume: f32,
            _paused: bool,
        ) -> Result<Self, String> {
            Err("Video playback is not available in this WASM build yet".into())
        }
        pub fn info(&self) -> &VideoInfo { &self.info }
        pub fn position(&self) -> f32 { 0.0 }
        pub fn frames_shown(&self) -> u64 { 0 }
        pub fn is_paused(&self) -> bool { true }
        pub fn is_ended(&self) -> bool { false }
        pub fn has_ended(&self) -> bool { false }
        pub fn is_muted(&self) -> bool { false }
        pub fn set_paused(&self, _paused: bool) {}
        pub fn set_muted(&self, _muted: bool) {}
        pub fn set_volume(&self, _volume: f32) {}
        pub fn next_frame(&self) -> Option<Arc<gpui::RenderImage>> { None }
        pub fn take_frame(&self) -> Option<Vec<u8>> { None }
        pub fn error(&self) -> Option<String> { None }
    }

    pub fn ffmpeg_available() -> bool { false }
    pub fn probe(_url: &str) -> Result<VideoInfo, String> {
        Err("Video playback is not available in this WASM build yet".into())
    }
    pub fn format_time(secs: f32) -> String {
        let s = secs.max(0.0) as u64;
        format!("{}:{:02}", s / 60, s % 60)
    }
}
mod video_viewer;
pub(crate) mod viewer_math;
#[cfg(not(target_arch = "wasm32"))]
pub mod voice_recorder;
#[cfg(target_arch = "wasm32")]
pub mod voice_recorder {
    pub const MIN_SECONDS: f32 = 1.0;
    pub const MAX_SECONDS: f32 = 300.0;

    pub struct Recording {
        pub wav: Vec<u8>,
        pub seconds: f32,
        pub peak: i16,
    }

    pub struct VoiceRecorder;

    impl VoiceRecorder {
        pub fn start() -> Result<Self, String> {
            Err("Voice recording is not available in this WASM build yet".into())
        }
        pub fn elapsed(&self) -> f32 { 0.0 }
        pub fn seconds(&self) -> f32 { 0.0 }
        pub fn peaks(&self, _count: usize) -> Vec<f32> { Vec::new() }
        pub fn finish(self) -> Recording {
            Recording { wav: Vec::new(), seconds: 0.0, peak: 0 }
        }
        pub fn cancel(self) {}
    }

    pub fn format_timer(secs: f32) -> String {
        let s = secs.max(0.0) as u64;
        format!("{}:{:02}", s / 60, s % 60)
    }
}

pub(crate) use video_viewer::VideoView;
