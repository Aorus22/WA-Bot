//! Shared motion language for the shell.
//!
//! One set of durations and easings so every transition in the app moves the
//! same way: things enter with a fast start that settles softly (ease-out
//! quint) and never bounce. All helpers go through gpui's `with_animation`,
//! which already honours `App::reduce_motion` (static end state, no frames).
//!
//! gpui keys animation state by element id and drops it once the element is
//! no longer rendered, so an id that *changes* (route, chat, status) restarts
//! the animation, while a stable id plays once per mount.

use std::time::Duration;

use gpui::{
    percentage, px, Animation, AnimationExt as _, AnimationElement, ElementId, Hsla, IntoElement,
    Rgba, Styled, Transformation,
};
use crate::components::ui::Icon;

/// Hover-adjacent feedback: menus, popovers, small chips.
pub const FAST_MS: u64 = 140;
/// Fast route cross-fade: quick enough to feel instant, soft enough to hide mount cut.
pub const ROUTE_FADE_MS: u64 = 120;
/// Default entrance: overlays, cards, route changes.
pub const BASE_MS: u64 = 220;

/// Ease-out quint: quick start, long soft landing.
pub fn ease_out(d: f32) -> f32 {
    1.0 - (1.0 - d).powi(5)
}

/// Ease-out cubic: a little gentler, for small travel distances.
pub fn ease_out_cubic(d: f32) -> f32 {
    1.0 - (1.0 - d).powi(3)
}

/// A one-shot animation with the shared ease-out curve.
pub fn enter(ms: u64) -> Animation {
    Animation::new(Duration::from_millis(ms)).with_easing(ease_out)
}

/// Linear interpolation.
pub fn lerp(from: f32, to: f32, t: f32) -> f32 {
    from + (to - from) * t
}

/// Interpolate two colors in sRGB (including alpha), so a fade between a
/// transparent and an opaque color never passes through a muddy hue.
pub fn lerp_color(from: Hsla, to: Hsla, t: f32) -> Hsla {
    let (a, b): (Rgba, Rgba) = (from.into(), to.into());
    Rgba {
        r: lerp(a.r, b.r, t),
        g: lerp(a.g, b.g, t),
        b: lerp(a.b, b.b, t),
        a: lerp(a.a, b.a, t),
    }
    .into()
}

/// Fade a whole element in.
pub fn fade_in<E: Styled + IntoElement + 'static>(
    el: E,
    id: impl Into<ElementId>,
    ms: u64,
) -> AnimationElement<E> {
    el.with_animation(id, enter(ms), |el, d| el.opacity(d))
}

/// Subtle opacity-only fade from `from_opacity` to 1.0 (no layout/offset shift).
pub fn soft_fade_in<E: Styled + IntoElement + 'static>(
    el: E,
    id: impl Into<ElementId>,
    ms: u64,
    from_opacity: f32,
) -> AnimationElement<E> {
    el.with_animation(
        id,
        Animation::new(Duration::from_millis(ms)).with_easing(ease_out_cubic),
        move |el, d| el.opacity(lerp(from_opacity, 1.0, d)),
    )
}

/// Fade in while rising `distance` px into place. The element must be
/// `relative()` for the offset to apply.
#[allow(dead_code)]
pub fn rise_in<E: Styled + IntoElement + 'static>(
    el: E,
    id: impl Into<ElementId>,
    ms: u64,
    distance: f32,
) -> AnimationElement<E> {
    el.with_animation(id, enter(ms), move |el, d| {
        el.opacity(d).top(px(distance * (1.0 - d)))
    })
}

/// WhatsApp's bubble entrance: a quick fade while the bubble settles up into
/// place (WhatsApp also grows it from about 97%; gpui cannot scale a div, so
/// the settle carries the motion). No overshoot. The element must be `relative()`.
pub fn bubble_in<E: Styled + IntoElement + 'static>(
    el: E,
    id: impl Into<ElementId>,
    ms: u64,
    rise: f32,
) -> AnimationElement<E> {
    el.with_animation(
        id,
        Animation::new(Duration::from_millis(ms)).with_easing(ease_out_cubic),
        move |el, d| el.opacity(d).top(px(rise * (1.0 - d))),
    )
}

/// Two-stage arrival glow envelope inspired by OpenCode Rune (`arrivals.rs`):
/// fast ~70ms rise to peak, followed by a two-component exponential decay
/// (fast τ=110ms + slow tail τ=200ms) normalized to hit 0 cleanly at `d = 1.0`.
pub fn arrival_glow_intensity(d: f32) -> f32 {
    const TOTAL_MS: f32 = 900.0;
    const RISE_MS: f32 = 70.0;
    const FAST_TAU_MS: f32 = 110.0;
    const SLOW_TAU_MS: f32 = 200.0;
    const FAST_WEIGHT: f32 = 0.55;
    const SLOW_WEIGHT: f32 = 0.45;

    let d = d.clamp(0.0, 1.0);
    if d <= 0.0 || d >= 1.0 {
        return 0.0;
    }
    let t = d * TOTAL_MS;
    if t <= RISE_MS {
        return ease_out_cubic(t / RISE_MS);
    }
    let dt = t - RISE_MS;
    let max_dt = TOTAL_MS - RISE_MS;
    let raw = FAST_WEIGHT * (-dt / FAST_TAU_MS).exp()
        + SLOW_WEIGHT * (-dt / SLOW_TAU_MS).exp();
    let end = FAST_WEIGHT * (-max_dt / FAST_TAU_MS).exp()
        + SLOW_WEIGHT * (-max_dt / SLOW_TAU_MS).exp();
    ((raw - end) / (1.0 - end)).clamp(0.0, 1.0)
}

/// Soft surface + border glow pulse for a newly landed message bubble.
/// Pure color interpolation via [`lerp_color`] — zero layout recalculation.
pub fn arrival_glow<E: Styled + IntoElement + 'static>(
    el: E,
    id: impl Into<ElementId>,
    ms: u64,
    base_bg: Hsla,
    glow_bg: Hsla,
    base_border: Hsla,
    glow_border: Hsla,
) -> AnimationElement<E> {
    el.with_animation(
        id,
        Animation::new(Duration::from_millis(ms)),
        move |el, d| {
            let k = arrival_glow_intensity(d);
            el.bg(lerp_color(base_bg, glow_bg, k))
                .border_color(lerp_color(base_border, glow_border, k))
        },
    )
}

/// The reverse of [`bubble_in`]: fade out while sinking `distance` px.
pub fn pop_out<E: Styled + IntoElement + 'static>(
    el: E,
    id: impl Into<ElementId>,
    ms: u64,
    distance: f32,
) -> AnimationElement<E> {
    el.with_animation(id, enter(ms), move |el, d| {
        el.opacity((1.0 - d).clamp(0.0, 1.0)).top(px(distance * d))
    })
}

/// Entrance for a full-window modal backdrop that centres its card: the
/// backdrop fades in and the card (centred by the backdrop's flex) drifts up
/// by half of the padding it starts with.
pub fn modal_in<E: Styled + IntoElement + 'static>(
    backdrop: E,
    id: impl Into<ElementId>,
) -> AnimationElement<E> {
    backdrop.with_animation(id, enter(BASE_MS), |el, d| {
        el.opacity(d).pt(px(24.0 * (1.0 - d)))
    })
}

/// A loader icon that turns continuously (one revolution per second).
pub fn spinning(icon: Icon) -> AnimationElement<Icon> {
    icon.with_animation(
        "spin",
        Animation::new(Duration::from_millis(1000)).repeat(),
        |icon, d| icon.transform(Transformation::rotate(percentage(d))),
    )
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn easing_hits_endpoints_and_is_monotonic() {
        for f in [ease_out, ease_out_cubic] {
            assert_eq!(f(0.0), 0.0);
            assert_eq!(f(1.0), 1.0);
            let mut prev = 0.0;
            for i in 1..=20 {
                let v = f(i as f32 / 20.0);
                assert!(v >= prev);
                prev = v;
            }
        }
    }

    #[test]
    fn color_lerp_endpoints() {
        let a = Hsla { h: 0.0, s: 0.0, l: 0.0, a: 0.0 };
        let b = Hsla { h: 0.5, s: 1.0, l: 0.5, a: 1.0 };
        assert_eq!(lerp_color(a, b, 1.0).a, 1.0);
        assert_eq!(lerp_color(a, b, 0.0).a, 0.0);
    }

    #[test]
    fn arrival_glow_rises_fast_then_decays_to_zero() {
        assert_eq!(arrival_glow_intensity(0.0), 0.0);
        assert_eq!(arrival_glow_intensity(1.0), 0.0);
        let peak_d = 70.0 / 900.0;
        assert!((arrival_glow_intensity(peak_d) - 1.0).abs() < 1e-4);
        let mut prev = arrival_glow_intensity(peak_d);
        for step in 1..=20 {
            let d = peak_d + (1.0 - peak_d) * (step as f32 / 20.0);
            let v = arrival_glow_intensity(d);
            assert!(v <= prev + 1e-5);
            prev = v;
        }
    }
}
