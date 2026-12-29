//! Primary display state and conversion from screen pixels to native touch pixels.

use std::process::Command;

use crate::device::{AXIS_X_MAX, AXIS_Y_MAX, HEIGHT, SCALE, WIDTH};
use crate::protocol::Status;

#[derive(Debug, PartialEq, Eq)]
pub enum ScreenError {
    Unreadable,
    Blocked(Status),
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Rotation {
    Upright = 0,
    QuarterTurn = 1,
    HalfTurn = 2,
    ThreeQuarterTurn = 3,
}

impl Rotation {
    pub fn from_android(value: u8) -> Option<Self> {
        match value {
            0 => Some(Self::Upright),
            1 => Some(Self::QuarterTurn),
            2 => Some(Self::HalfTurn),
            3 => Some(Self::ThreeQuarterTurn),
            _ => None,
        }
    }

    pub fn size(self) -> (i32, i32) {
        match self {
            Self::Upright | Self::HalfTurn => (WIDTH, HEIGHT),
            Self::QuarterTurn | Self::ThreeQuarterTurn => (HEIGHT, WIDTH),
        }
    }

    pub fn native_point(self, x: i32, y: i32) -> Option<(i32, i32)> {
        let (width, height) = self.size();
        if !(0..width).contains(&x) || !(0..height).contains(&y) {
            return None;
        }
        Some(match self {
            Self::Upright => (x, y),
            Self::QuarterTurn => (WIDTH - 1 - y, x),
            Self::HalfTurn => (WIDTH - 1 - x, HEIGHT - 1 - y),
            Self::ThreeQuarterTurn => (y, HEIGHT - 1 - x),
        })
    }

    pub fn native_raw(self, x: i32, y: i32, sub_x: i32, sub_y: i32) -> Option<(i32, i32)> {
        let (width, height) = self.size();
        if !(0..width).contains(&x)
            || !(0..height).contains(&y)
            || !(0..SCALE).contains(&sub_x)
            || !(0..SCALE).contains(&sub_y)
        {
            return None;
        }
        let rx = x * SCALE + sub_x;
        let ry = y * SCALE + sub_y;
        Some(match self {
            Self::Upright => (rx, ry),
            Self::QuarterTurn => (AXIS_X_MAX - ry, rx),
            Self::HalfTurn => (AXIS_X_MAX - rx, AXIS_Y_MAX - ry),
            Self::ThreeQuarterTurn => (ry, AXIS_Y_MAX - rx),
        })
    }
}

#[cfg(any(target_os = "android", test))]
mod bridge;

#[cfg(target_os = "android")]
pub(crate) use bridge::{control, is_available as bridge_available};

#[cfg(not(target_os = "android"))]
pub(crate) fn control(_: u8, _: impl Fn() -> bool) -> Result<String, &'static str> {
    Err("screen_control_unavailable")
}

#[cfg(not(target_os = "android"))]
pub(crate) fn bridge_available() -> Option<bool> {
    None
}

pub fn ensure_ready() -> Result<Rotation, ScreenError> {
    let output = Command::new("/system/bin/dumpsys")
        .arg("display")
        .output()
        .map_err(|_| ScreenError::Unreadable)?;
    if !output.status.success() {
        return Err(ScreenError::Unreadable);
    }
    let text = String::from_utf8_lossy(&output.stdout);
    decide(&text).map_err(ScreenError::Blocked)
}

fn decide(dump: &str) -> Result<Rotation, Status> {
    let mut state = None;
    let mut base = None;
    let mut overridden = None;
    let mut primary_power_controller = false;
    for line in dump.lines() {
        let line = line.trim();
        if line == "Display Power Controller:" {
            primary_power_controller = false;
        } else if let Some(id) = line.strip_prefix("mDisplayId=") {
            primary_power_controller = id == "0";
        } else if primary_power_controller {
            if let Some(value) = line.strip_prefix("mScreenState=") {
                state = Some(value);
            }
        }
        if line.contains(", displayId 0,") {
            if line.starts_with("mBaseDisplayInfo=") {
                base = display_rotation(line);
            } else if line.starts_with("mOverrideDisplayInfo=") {
                overridden = Some(display_rotation(line));
            }
        }
    }
    if state != Some("ON") {
        return Err(Status::ScreenOff);
    }
    overridden.unwrap_or(base).ok_or(Status::Rotation)
}

fn display_rotation(line: &str) -> Option<Rotation> {
    let value = line
        .split(", ")
        .find_map(|field| field.strip_prefix("rotation "))?;
    Rotation::from_android(value.parse().ok()?)
}

#[cfg(test)]
mod tests {
    use super::*;

    fn dump(rotation: u8, state: &str) -> String {
        format!(
            "mBaseDisplayInfo=DisplayInfo{{\"Built-in screen\", displayId 0, rotation 0, type INTERNAL}}\n\
            mOverrideDisplayInfo=DisplayInfo{{\"Built-in screen\", displayId 0, rotation {rotation}, type INTERNAL}}\n\
            mOverrideDisplayInfo=DisplayInfo{{\"Virtual\", displayId 5, rotation 0, type VIRTUAL}}\n\
            Display Power Controller:\nmDisplayId=0\nmScreenState={state}\n\
            Display Power Controller:\nmDisplayId=5\nmScreenState=OFF"
        )
    }

    #[test]
    fn uses_logical_rotation_and_power_state_of_the_primary_display() {
        for value in 0..=3 {
            assert_eq!(
                decide(&dump(value, "ON")),
                Ok(Rotation::from_android(value).unwrap())
            );
        }
    }

    #[test]
    fn off_screen_is_rejected() {
        assert_eq!(decide(&dump(1, "OFF")), Err(Status::ScreenOff));
    }

    #[test]
    fn maps_rotated_frame_corners_to_the_native_touch_axes() {
        for rotation in [
            Rotation::Upright,
            Rotation::QuarterTurn,
            Rotation::HalfTurn,
            Rotation::ThreeQuarterTurn,
        ] {
            let (w, h) = rotation.size();
            let (n0, n1) = match rotation {
                Rotation::Upright => ((0, 0), (WIDTH - 1, HEIGHT - 1)),
                Rotation::QuarterTurn => ((WIDTH - 1, 0), (0, HEIGHT - 1)),
                Rotation::HalfTurn => ((WIDTH - 1, HEIGHT - 1), (0, 0)),
                Rotation::ThreeQuarterTurn => ((0, HEIGHT - 1), (WIDTH - 1, 0)),
            };
            assert_eq!(rotation.native_point(0, 0), Some(n0));
            assert_eq!(rotation.native_point(w - 1, h - 1), Some(n1));
            assert_eq!(rotation.native_point(w, h - 1), None);
            assert_eq!(rotation.native_raw(0, 0, -1, 0), None);
            assert_eq!(rotation.native_raw(0, 0, SCALE, 0), None);
            let (r0, r1) = (
                rotation.native_raw(0, 0, 0, 0).unwrap(),
                rotation.native_raw(w - 1, h - 1, SCALE - 1, SCALE - 1).unwrap(),
            );
            assert!((0..=AXIS_X_MAX).contains(&r0.0) && (0..=AXIS_Y_MAX).contains(&r0.1));
            assert!((0..=AXIS_X_MAX).contains(&r1.0) && (0..=AXIS_Y_MAX).contains(&r1.1));
        }
        assert_eq!(Rotation::Upright.native_raw(10, 20, 3, 5), Some((83, 165)));
        assert_eq!(
            Rotation::QuarterTurn.native_raw(10, 20, 3, 5),
            Some((AXIS_X_MAX - 165, 83))
        );
    }
}
