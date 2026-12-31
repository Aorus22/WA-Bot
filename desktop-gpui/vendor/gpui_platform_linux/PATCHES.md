# Local patches

Vendored from `gpui_platform_linux` 0.3.0 on crates.io. These changes are kept local until
an upstream release includes equivalent behavior. Re-check them when updating GPUI: the
version here must match the `gpui` pin in `desktop-gpui/Cargo.toml`.

Touchpad momentum on Wayland. Compositors only report finger motion and then send
`wl_pointer.axis_stop`; upstream ignores that event, so scrolling stopped dead when the
fingers lifted.

- `src/linux/wayland/touchpad_fling.rs` (new): release velocity and Chromium's touchpad
  fling curve.
- `src/linux/wayland/client.rs`:
  - Finger scrolling is sent as `Started`, `Moved`, then `Ended`. Momentum follows as
    `Moved`, the same sequence GPUI produces on macOS. Upstream only sends `Moved`.
  - `advance_touchpad_fling` scrolls the content that was under the pointer at release.
  - A new scroll, a button or key press, a modifier change, the pointer leaving the
    window, or fingers resting on the touchpad (`zwp_pointer_gesture_hold_v1`) stops it.
- `src/linux/wayland/window.rs`: `frame` advances the fling first, so the motion is paced
  by the compositor's frame callbacks.

Mouse wheels, other scroll sources and X11 are unchanged.
