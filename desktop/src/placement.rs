//! Where the workspace's window was, and where it fits now. Sizes are without the frame, and in points, so text
//! keeps its size on every screen. A position is in the unit that all screens of the system share: see `Unit`.
use serde::{Deserialize, Serialize};
use std::time::{Duration, Instant};

#[derive(Serialize, Deserialize, Clone, Copy, Debug, PartialEq)]
pub struct Placement {
    pub position: Option<(i32, i32)>,
    pub size: (u32, u32),
    pub maximized: bool,
}

#[derive(Clone, Copy)]
pub struct Screen {
    pub origin: (i32, i32),
    pub size: (u32, u32),
    pub scale: f64,
}

/// How a system counts over all its screens. Windows and Linux count pixels. A Mac counts points, and the library
/// multiplies them with the scale of each single screen. So two screens can claim the same pixels there.
#[derive(Clone, Copy, PartialEq)]
pub enum Unit {
    Pixels,
    Points,
}

pub const UNIT: Unit = if cfg!(target_os = "macos") { Unit::Points } else { Unit::Pixels };

impl Unit {
    fn of(self, pixels: f64, scale: f64) -> f64 {
        if self == Unit::Points { pixels / scale } else { pixels }
    }

    pub fn position(self, (x, y): (i32, i32), scale: f64) -> (i32, i32) {
        (self.of(x.into(), scale).round() as i32, self.of(y.into(), scale).round() as i32)
    }

    pub fn size(self, (w, h): (u32, u32), scale: f64) -> (u32, u32) {
        (self.of(w.into(), scale).round() as u32, self.of(h.into(), scale).round() as u32)
    }

    pub fn screen(self, origin: (i32, i32), size: (u32, u32), scale: f64) -> Screen {
        Screen { origin: self.position(origin, scale), size: self.size(size, scale), scale: if self == Unit::Points { 1.0 } else { scale } }
    }
}

impl Placement {
    pub fn valid(&self) -> bool {
        let (w, h) = self.size;
        (360..=65536).contains(&w)
            && (480..=65536).contains(&h)
            && self.position.is_none_or(|(x, y)| x.unsigned_abs() <= 1_000_000 && y.unsigned_abs() <= 1_000_000)
    }

    /// Choose the work area that needs the least movement. Include the frame and title bar.
    pub fn fit(self, screens: &[Screen], border: (u32, u32)) -> Option<Self> {
        if !self.valid() {
            return None;
        }
        screens
            .iter()
            .filter_map(|screen| {
                let scale = screen.scale;
                if !scale.is_finite() || scale <= 0.0 {
                    return None;
                }
                let axis = |start: i32, length: u32, frame: u32, wanted: u32, at: i32| {
                    let room = length.checked_sub(frame)?;
                    let size = wanted.min((room as f64 / scale).floor() as u32);
                    if size == 0 {
                        return None;
                    }
                    let spare = room.checked_sub((size as f64 * scale).ceil() as u32)?;
                    let end = start.checked_add(i32::try_from(spare).ok()?)?;
                    Some((at.clamp(start, end), size))
                };
                let (x, y) = self.position.unwrap_or(screen.origin);
                let (left, w) = axis(screen.origin.0, screen.size.0, border.0, self.size.0, x)?;
                let (top, h) = axis(screen.origin.1, screen.size.1, border.1, self.size.1, y)?;
                let distance = u64::from(left.abs_diff(x)) + u64::from(top.abs_diff(y));
                Some((distance, Self { position: self.position.map(|_| (left, top)), size: (w, h), ..self }))
            })
            .min_by_key(|(distance, _)| *distance)
            .map(|(_, place)| place)
    }
}

/// While somebody moves a window, or the system lets it grow over the whole screen, many places come in between.
/// Only one where it rests counts.
#[derive(Default)]
pub struct Movement {
    last: Option<Placement>,
    moving: Option<(Placement, Instant)>,
    unsaved: bool,
}

impl Movement {
    /// A new window. Its first place is no change, so a start without the second screen forgets nothing.
    pub fn begin(place: Option<Placement>) -> Self {
        Self { last: place, ..Self::default() }
    }

    pub fn last(&self) -> Option<Placement> {
        self.last
    }

    fn rest(&mut self, now: Instant, quitting: bool) {
        if let Some((place, _)) = self.moving.take_if(|(_, since)| quitting || now.duration_since(*since) >= Duration::from_millis(400)) {
            (self.last, self.unsaved) = (Some(place), true);
        }
    }

    pub fn observe(&mut self, normal: Option<Placement>, maximized: bool, now: Instant) {
        self.rest(now, false);
        let next = if maximized { self.last.map(|place| Placement { maximized: true, ..place }) } else { normal.filter(Placement::valid) };
        let Some(next) = next else { return };
        if self.last == Some(next) {
            self.moving = None;
        } else if self.moving.is_none_or(|(place, _)| place != next) {
            self.moving = Some((next, now));
        }
    }

    pub fn take(&mut self, now: Instant, quitting: bool) -> Option<Placement> {
        self.rest(now, quitting);
        if std::mem::take(&mut self.unsaved) { self.last } else { None }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn screen(x: i32, y: i32, w: u32, h: u32, scale: f64) -> Screen {
        Screen { origin: (x, y), size: (w, h), scale }
    }

    #[test]
    fn fits_the_available_work_area() {
        let main = screen(0, 0, 1920, 1080, 1.0);
        let left = screen(-1280, 0, 1280, 1024, 1.0);
        let right = screen(1920, 0, 1600, 900, 1.0);
        for (screens, position, expected, size) in [
            (vec![main], (20, 30), (20, 30), (900, 700)),
            (vec![main, left], (-1200, 50), (-1200, 50), (900, 700)),
            (vec![main, right], (2000, 100), (2000, 100), (900, 700)),
            (vec![screen(0, 0, 320, 400, 1.0)], (20, 30), (0, 0), (300, 360)),
            (vec![screen(-1920, -1080, 1920, 1080, 1.0)], (10, 10), (-920, -740), (900, 700)),
            (vec![screen(0, 0, 1280, 720, 1.0)], (0, 0), (0, 0), (900, 680)),
            (vec![main], (2000, 100), (1000, 100), (900, 700)),
            (vec![main], (-1100, 0), (0, 0), (900, 700)),
            (vec![screen(0, 24, 800, 600, 1.0)], (20, 10), (0, 24), (780, 560)),
            (vec![screen(0, 0, 1600, 1200, 2.0)], (30, 40), (0, 0), (790, 580)),
            (vec![main, screen(0, -900, 1200, 900, 1.0)], (10, -800), (10, -800), (900, 700)),
            (vec![main, screen(0, 1080, 1280, 800, 1.0)], (900, 1300), (360, 1140), (900, 700)),
            (vec![left, main], (-100, 0), (0, 0), (900, 700)),
            (vec![screen(50, 20, 1200, 900, 1.25)], (200, 20), (105, 20), (900, 688)),
            (vec![main, screen(1920, 0, 2000, 1600, 2.0)], (2220, 200), (2100, 160), (900, 700)),
        ] {
            let saved = Placement { position: Some(position), size: (900, 700), maximized: true };
            assert_eq!(saved.fit(&screens, (20, 40)), Some(Placement { position: Some(expected), size, maximized: true }), "{position:?}");
        }
    }

    #[test]
    fn size_only_and_bad_settings() {
        let screens = [screen(0, 0, 800, 600, 1.0)];
        let place = Placement { position: None, size: (900, 700), maximized: false };
        let fit = place.fit(&screens, (0, 0)).unwrap();
        assert_eq!((fit.position, fit.size), (None, (800, 600)));
        assert_eq!(place.fit(&[], (0, 0)), None);
        for bad in [
            Placement { size: (0, 700), ..place },
            Placement { size: (900, u32::MAX), ..place },
            Placement { position: Some((i32::MIN, 0)), ..place },
        ] {
            assert_eq!(bad.fit(&screens, (0, 0)), None);
        }
    }

    #[test]
    fn a_mac_with_two_kinds_of_screens() {
        // A notebook with two pixels for each point, and to its right a screen with one. Both claim the pixels from 1512 on.
        let screens = [Unit::Points.screen((0, 0), (3024, 1964), 2.0), Unit::Points.screen((1512, 0), (1920, 1080), 1.0)];
        for (pixels, scale, at) in [((1600, 40), 1.0, (1600, 40)), ((200, 80), 2.0, (100, 40))] {
            let saved = Placement { position: Some(Unit::Points.position(pixels, scale)), size: (800, 700), maximized: false };
            assert_eq!(saved.fit(&screens, (0, 28)), Some(Placement { position: Some(at), ..saved }));
        }
        let away = Placement { position: Some((1600, 40)), size: (800, 700), maximized: false };
        assert_eq!(away.fit(&screens[..1], (0, 28)).unwrap().position, Some((712, 40)));
    }

    #[test]
    fn filling_the_screen_keeps_the_place_from_before() {
        let place = Placement { position: Some((100, 50)), size: (700, 600), maximized: false };
        let mut movement = Movement::begin(Some(place));
        let now = Instant::now();
        let step = Duration::from_millis(50);
        for i in 1..4 {
            let between = Placement { size: (700 + 200 * i, 600 + 50 * i), ..place };
            movement.observe(Some(between), false, now + step * i);
        }
        movement.observe(None, true, now + step * 4);
        assert_eq!(movement.take(now + step * 20, false), Some(Placement { maximized: true, ..place }));
        // It opens again: smaller at first, and then it grows.
        let full = Placement { maximized: true, ..place };
        let mut movement = Movement::begin(Some(full));
        movement.observe(Some(place), false, now);
        movement.observe(None, true, now + step);
        assert_eq!(movement.take(now + step * 20, true), None);
    }

    #[test]
    fn waits_for_the_last_move_and_keeps_normal_bounds() {
        let mut movement = Movement::default();
        let place = Placement { position: Some((-800, 20)), size: (700, 600), maximized: false };
        let later = Placement { position: Some((-750, 20)), ..place };
        let now = Instant::now();
        let tick = Duration::from_millis(250);
        movement.observe(Some(place), false, now);
        movement.observe(Some(later), false, now + tick);
        movement.observe(None, false, now + tick);
        assert_eq!(movement.take(now + tick * 2, false), None);
        assert_eq!(movement.take(now + tick * 3, false), Some(later));
        assert_eq!(movement.take(now + tick * 4, false), None);
        movement.observe(None, true, now + tick * 5);
        assert_eq!(movement.take(now + tick * 5, true), Some(Placement { maximized: true, ..later }));
    }
}

#[cfg(test)]
mod settings_tests {
    use super::*;
    use crate::settings::Settings;

    #[test]
    fn old_or_broken_window_data_keeps_other_settings() {
        for text in [
            r#"{"zoom":1.25}"#,
            r#"{"zoom":1.25,"window":"broken"}"#,
            r#"{"zoom":1.25,"window":{"position":[0,0],"size":[-1,500],"maximized":false}}"#,
            r#"{"zoom":1.25,"window":{"position":[0,0],"size":[0,500],"maximized":false}}"#,
        ] {
            let settings: Settings = serde_json::from_str(text).unwrap();
            assert_eq!(settings.zoom, Some(1.25));
            assert_eq!(settings.window, None);
        }
    }

    #[test]
    fn window_survives_a_settings_round_trip() {
        let place = Placement { position: Some((-850, 30)), size: (800, 600), maximized: true };
        let settings = Settings { window: Some(place), ..Settings::default() };
        let saved = serde_json::to_string(&settings).unwrap();
        assert_eq!(serde_json::from_str::<Settings>(&saved).unwrap(), settings);
    }
}
