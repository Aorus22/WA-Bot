//! Kinetic scrolling for touchpads.
//!
//! Wayland compositors report finger scrolling only while the fingers move, then send
//! `wl_pointer.axis_stop` when they lift. Continuing the motion is left to the client.
//! This module holds the platform-independent part: estimating the release velocity and
//! evaluating the deceleration curve.

use std::{
    collections::VecDeque,
    time::{Duration, Instant},
};

use gpui::{Pixels, Point, point, px};

/// Only motion this close to the release counts towards the velocity.
const VELOCITY_WINDOW_MS: u32 = 80;
/// Fingers that rested this long before lifting had already stopped.
const ASSUME_STOPPED_MS: u32 = 50;
/// Slower releases, in pixels per second, do not fling.
const MIN_VELOCITY: f32 = 50.;
/// Fastest fling, in pixels per second: the start of Chromium's curve.
const MAX_VELOCITY: f32 = 20_946.;

/// Chromium's touchpad fling curve (`ui/events/gestures/fling_curve.cc`), where
/// `velocity(t) = (v0 + BETA) * e^(-GAMMA * t) - BETA`. The constant term makes the
/// tail settle quickly rather than creep.
const BETA: f32 = 172.;
const GAMMA: f32 = 3.7;

struct Sample {
    /// Compositor timestamp in milliseconds. It wraps.
    time: u32,
    delta: Point<Pixels>,
}

/// Follows one finger scroll, from the first axis event until the fingers lift.
#[derive(Default)]
pub(crate) struct TouchpadScroll {
    samples: VecDeque<Sample>,
    active: bool,
}

impl TouchpadScroll {
    /// Records finger motion. Returns true for the first motion of a gesture.
    pub fn motion(&mut self, time: u32, delta: Point<Pixels>) -> bool {
        let started = !self.active;
        self.active = true;
        // Both axes of a diagonal motion arrive as separate events with the same time.
        match self.samples.back_mut() {
            Some(last) if last.time == time => last.delta += delta,
            _ => self.samples.push_back(Sample { time, delta }),
        }
        while self
            .samples
            .front()
            .is_some_and(|first| time.wrapping_sub(first.time) > VELOCITY_WINDOW_MS)
        {
            self.samples.pop_front();
        }
        started
    }

    pub fn is_active(&self) -> bool {
        self.active
    }

    /// Ends the gesture and returns its velocity in pixels per second, or `None` when
    /// it was too slow to fling.
    pub fn release(&mut self, time: u32) -> Option<Point<f32>> {
        self.active = false;
        let samples = std::mem::take(&mut self.samples);
        let (first, last) = (samples.front()?, samples.back()?);
        if time.wrapping_sub(last.time) > ASSUME_STOPPED_MS {
            return None;
        }
        let elapsed = last.time.wrapping_sub(first.time);
        if elapsed == 0 {
            return None;
        }
        // The first delta covers the time before its own timestamp, so it is left out.
        let distance = samples
            .iter()
            .skip(1)
            .fold(Point::default(), |sum: Point<Pixels>, sample| {
                sum + sample.delta
            });
        let seconds = elapsed as f32 / 1000.;
        let velocity = point(distance.x.as_f32() / seconds, distance.y.as_f32() / seconds);
        (velocity.x.hypot(velocity.y) >= MIN_VELOCITY).then_some(velocity)
    }

    /// Forgets the gesture without flinging.
    pub fn cancel(&mut self) {
        self.active = false;
        self.samples.clear();
    }
}

/// A fling in progress. Its position is a closed-form function of time, so a late frame
/// lands further along the same curve instead of slowing the fling down.
pub(crate) struct Fling {
    direction: Point<f32>,
    speed: f32,
    started_at: Instant,
    duration: Duration,
    emitted: f32,
}

impl Fling {
    pub fn new(velocity: Point<f32>, now: Instant) -> Self {
        let magnitude = velocity.x.hypot(velocity.y).max(f32::EPSILON);
        let speed = magnitude.min(MAX_VELOCITY);
        Self {
            direction: point(velocity.x / magnitude, velocity.y / magnitude),
            speed,
            started_at: now,
            duration: Duration::from_secs_f32(((speed + BETA) / BETA).ln() / GAMMA),
            emitted: 0.,
        }
    }

    /// The scroll distance since the previous call.
    pub fn advance(&mut self, now: Instant) -> Point<Pixels> {
        let elapsed = now
            .saturating_duration_since(self.started_at)
            .min(self.duration)
            .as_secs_f32();
        let distance =
            (self.speed + BETA) / GAMMA * (1. - (-GAMMA * elapsed).exp()) - BETA * elapsed;
        let step = (distance - self.emitted).max(0.);
        self.emitted += step;
        point(px(self.direction.x * step), px(self.direction.y * step))
    }

    pub fn is_finished(&self, now: Instant) -> bool {
        now.saturating_duration_since(self.started_at) >= self.duration
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn down(y: f32) -> Point<Pixels> {
        point(px(0.), px(y))
    }

    fn swipe(start: u32, step_ms: u32, delta: f32, count: u32) -> (TouchpadScroll, u32) {
        let mut scroll = TouchpadScroll::default();
        let mut time = start;
        for index in 0..count {
            time = start.wrapping_add(index * step_ms);
            assert_eq!(scroll.motion(time, down(delta)), index == 0);
        }
        (scroll, time)
    }

    #[test]
    fn lifting_while_moving_keeps_the_finger_speed() {
        let (mut scroll, last) = swipe(1_000, 10, -20., 12);
        let velocity = scroll.release(last + 8).unwrap();
        assert!((velocity.y + 2_000.).abs() < 1., "{velocity:?}");
        assert_eq!(velocity.x, 0.);
        assert!(!scroll.is_active());
    }

    #[test]
    fn a_quick_flick_of_two_events_flings() {
        let (mut scroll, last) = swipe(0, 8, 24., 2);
        assert!(scroll.release(last + 8).is_some());
    }

    #[test]
    fn resting_or_barely_moving_fingers_do_not_fling() {
        let (mut scroll, last) = swipe(0, 10, 20., 10);
        assert!(scroll.release(last + ASSUME_STOPPED_MS + 1).is_none());

        let (mut scroll, last) = swipe(0, 10, 0.3, 10);
        assert!(scroll.release(last + 8).is_none());

        let (mut scroll, last) = swipe(0, 10, 20., 1);
        assert!(scroll.release(last).is_none());
    }

    #[test]
    fn timestamps_may_wrap() {
        let (mut scroll, last) = swipe(u32::MAX - 25, 10, 20., 8);
        let velocity = scroll.release(last.wrapping_add(8)).unwrap();
        assert!((velocity.y - 2_000.).abs() < 1., "{velocity:?}");
    }

    #[test]
    fn both_axes_of_one_event_are_a_single_sample() {
        let mut scroll = TouchpadScroll::default();
        for time in [0, 10, 20] {
            scroll.motion(time, down(30.));
            scroll.motion(time, point(px(10.), px(0.)));
        }
        let velocity = scroll.release(25).unwrap();
        assert!((velocity.y - 3_000.).abs() < 1., "{velocity:?}");
        assert!((velocity.x - 1_000.).abs() < 1., "{velocity:?}");
    }

    #[test]
    fn a_fling_starts_at_the_release_speed_and_only_slows_down() {
        let start = Instant::now();
        let mut fling = Fling::new(point(0., -2_000.), start);
        let mut now = start;
        let mut previous = f32::MAX;
        let mut frames = 0;
        while !fling.is_finished(now) {
            now += Duration::from_millis(8);
            let step = fling.advance(now);
            assert_eq!(step.x.as_f32().abs(), 0.);
            let step = -step.y.as_f32();
            if frames == 0 {
                assert!((15.0..16.1).contains(&step), "{step}");
            }
            assert!(step >= 0. && step <= previous + 0.01, "{step} > {previous}");
            previous = step;
            frames += 1;
        }
        assert!(previous < 0.2, "stopped abruptly at {previous}");
        assert_eq!(fling.advance(now + Duration::from_secs(1)), Point::default());
    }

    #[test]
    fn dropped_frames_do_not_change_the_distance() {
        let start = Instant::now();
        let total = |step_ms: u64| {
            let mut fling = Fling::new(point(0., 3_000.), start);
            let mut now = start;
            let mut distance = 0.;
            while !fling.is_finished(now) {
                now += Duration::from_millis(step_ms);
                distance += fling.advance(now).y.as_f32();
            }
            distance
        };
        assert!((total(4) - total(90)).abs() < 0.5);
    }
}
