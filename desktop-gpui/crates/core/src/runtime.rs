//! Centralized async runtime boundary.
//!
//! UI views and components call [`spawn`] and [`sleep`] instead of touching `tokio` directly,
//! keeping the desktop runtime isolated from non-native (WASM) targets.
//! On the web, [`spawn`] schedules async browser tasks (e.g. `fetch` calls to an already-running
//! backend) — it never spawns any OS process.

use std::future::Future;
use std::time::Duration;

#[cfg(not(target_arch = "wasm32"))]
pub use std::time::{Instant, SystemTime, UNIX_EPOCH};
#[cfg(target_arch = "wasm32")]
pub use web_time::{Instant, SystemTime, UNIX_EPOCH};

#[cfg(not(target_arch = "wasm32"))]
use std::sync::LazyLock;

#[cfg(not(target_arch = "wasm32"))]
pub static TOKIO_RT: LazyLock<tokio::runtime::Runtime> = LazyLock::new(|| {
    tokio::runtime::Builder::new_multi_thread()
        .enable_all()
        .build()
        .expect("Failed to initialize Tokio runtime")
});

#[cfg(not(target_arch = "wasm32"))]
pub fn enter() -> tokio::runtime::EnterGuard<'static> {
    TOKIO_RT.enter()
}

#[cfg(not(target_arch = "wasm32"))]
pub fn spawn<F>(future: F) -> tokio::task::JoinHandle<F::Output>
where
    F: Future + Send + 'static,
    F::Output: Send + 'static,
{
    TOKIO_RT.spawn(future)
}

#[cfg(not(target_arch = "wasm32"))]
pub fn spawn_blocking<F, R>(f: F) -> tokio::task::JoinHandle<R>
where
    F: FnOnce() -> R + Send + 'static,
    R: Send + 'static,
{
    TOKIO_RT.spawn_blocking(f)
}

#[cfg(not(target_arch = "wasm32"))]
pub fn block_on<F: Future>(future: F) -> F::Output {
    TOKIO_RT.block_on(future)
}

#[cfg(not(target_arch = "wasm32"))]
pub async fn sleep(duration: Duration) {
    tokio::time::sleep(duration).await;
}

// --- wasm32 browser task runtime (no OS threads, no OS process spawning) ---

#[cfg(target_arch = "wasm32")]
#[derive(Debug)]
pub struct JoinError;

#[cfg(target_arch = "wasm32")]
impl std::fmt::Display for JoinError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.write_str("task cancelled")
    }
}

#[cfg(target_arch = "wasm32")]
impl std::error::Error for JoinError {}

#[cfg(target_arch = "wasm32")]
pub struct JoinHandle<T: 'static> {
    rx: flume::r#async::RecvFut<'static, T>,
    finished: std::rc::Rc<std::cell::Cell<bool>>,
}

#[cfg(target_arch = "wasm32")]
impl<T: 'static> JoinHandle<T> {
    pub fn is_finished(&self) -> bool {
        self.finished.get()
    }
}

#[cfg(target_arch = "wasm32")]
impl<T: 'static> Future for JoinHandle<T> {
    type Output = Result<T, JoinError>;

    fn poll(
        mut self: std::pin::Pin<&mut Self>,
        cx: &mut std::task::Context<'_>,
    ) -> std::task::Poll<Self::Output> {
        use std::task::Poll;
        match std::pin::Pin::new(&mut self.rx).poll(cx) {
            Poll::Ready(Ok(val)) => Poll::Ready(Ok(val)),
            Poll::Ready(Err(_)) => Poll::Ready(Err(JoinError)),
            Poll::Pending => Poll::Pending,
        }
    }
}

#[cfg(target_arch = "wasm32")]
pub fn spawn<F>(future: F) -> JoinHandle<F::Output>
where
    F: Future + 'static,
    F::Output: 'static,
{
    let (tx, rx) = flume::bounded(1);
    let finished = std::rc::Rc::new(std::cell::Cell::new(false));
    let done = std::rc::Rc::clone(&finished);
    wasm_bindgen_futures::spawn_local(async move {
        let out = future.await;
        done.set(true);
        let _ = tx.send(out);
    });
    JoinHandle {
        rx: rx.into_recv_async(),
        finished,
    }
}

#[cfg(target_arch = "wasm32")]
pub fn spawn_blocking<F, R>(f: F) -> JoinHandle<R>
where
    F: FnOnce() -> R + 'static,
    R: 'static,
{
    let (tx, rx) = flume::bounded(1);
    let finished = std::rc::Rc::new(std::cell::Cell::new(false));
    let done = std::rc::Rc::clone(&finished);
    wasm_bindgen_futures::spawn_local(async move {
        let out = f();
        done.set(true);
        let _ = tx.send(out);
    });
    JoinHandle {
        rx: rx.into_recv_async(),
        finished,
    }
}

#[cfg(target_arch = "wasm32")]
pub async fn sleep(duration: Duration) {
    use wasm_bindgen::closure::Closure;
    use wasm_bindgen::JsCast;

    let ms = duration.as_millis().min(i32::MAX as u128) as i32;
    let promise = js_sys::Promise::new(&mut |resolve, _| {
        if let Some(window) = web_sys::window() {
            let cb = Closure::once_into_js(move || {
                let _ = resolve.call0(&wasm_bindgen::JsValue::NULL);
            });
            let _ = window.set_timeout_with_callback_and_timeout_and_arguments_0(
                cb.unchecked_ref(),
                ms,
            );
        } else {
            let _ = resolve.call0(&wasm_bindgen::JsValue::NULL);
        }
    });
    let _ = wasm_bindgen_futures::JsFuture::from(promise).await;
}
