//! What the app remembers between two starts. Nothing secret: the sign-in is kept by the system's web engine.
use serde::{Deserialize, Serialize};
use std::{fs, io, path::Path};

#[derive(Serialize, Deserialize, Default, Clone, Debug, PartialEq)]
#[serde(default)]
pub struct Settings {
    pub server: Option<String>,
    /// Whether that server is the one on this computer, which the app starts itself.
    pub here: bool,
    pub zoom: Option<f64>,
    pub shortcut: Option<String>,
    /// What the app has explained once and doesn't repeat.
    pub told: Vec<String>,
    /// Whether the app looks for updates by itself. Nothing means that the person hasn't chosen.
    pub updates: Option<bool>,
    /// A version that couldn't be installed. The app doesn't try it again.
    pub stuck: Option<String>,
}

impl Settings {
    /// A missing or damaged file means a fresh start.
    pub fn read(file: &Path) -> Self {
        fs::read_to_string(file).ok().and_then(|text| serde_json::from_str(&text).ok()).unwrap_or_default()
    }

    pub fn write(&self, file: &Path) -> io::Result<()> {
        if let Some(folder) = file.parent() {
            fs::create_dir_all(folder)?;
        }
        let half = file.with_extension("half"); // so that a crash never leaves half a file
        fs::write(&half, serde_json::to_string_pretty(self)?)?;
        fs::rename(half, file)
    }
}

const SIZES: [f64; 11] = [0.5, 0.67, 0.75, 0.8, 0.9, 1.0, 1.1, 1.25, 1.5, 1.75, 2.0];

/// The next larger (1) or smaller (-1) size.
pub fn next_zoom(now: f64, step: isize) -> f64 {
    let at = SIZES.iter().position(|size| *size >= now - 0.001).unwrap_or(SIZES.len() - 1);
    SIZES[at.saturating_add_signed(step).min(SIZES.len() - 1)]
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn remembers_and_survives_damage() {
        let folder = std::env::temp_dir().join(format!("workngn-settings-{}", std::process::id()));
        let file = folder.join("deeper/settings.json");
        assert_eq!(Settings::read(&file), Settings::default());
        let some = Settings { server: Some("https://chat.example.com/".into()), here: true, zoom: Some(1.25), shortcut: Some("Control+Alt+KeyK".into()), updates: Some(false), stuck: None, told: vec!["tray".into()] };
        some.write(&file).unwrap();
        assert_eq!(Settings::read(&file), some);
        fs::write(&file, "{\"server\": ").unwrap();
        assert_eq!(Settings::read(&file), Settings::default());
        fs::remove_dir_all(folder).unwrap();
    }

    #[test]
    fn zoom_moves_in_steps_and_stops_at_the_ends() {
        assert_eq!(next_zoom(1.0, 1), 1.1);
        assert_eq!(next_zoom(1.0, -1), 0.9);
        assert_eq!(next_zoom(2.0, 1), 2.0);
        assert_eq!(next_zoom(0.5, -1), 0.5);
        assert_eq!(next_zoom(99.0, 1), 2.0);
    }
}
