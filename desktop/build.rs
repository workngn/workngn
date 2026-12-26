//! Collects the app's own pages with the styles of web/src/design, and lists every request that exists.
use std::{fs, path::Path};

fn main() {
    let built = Path::new("built");
    fs::create_dir_all(built.join("fonts")).unwrap();
    fs::create_dir_all(built.join("scenes")).unwrap();
    let design = Path::new("../web/src/design");
    for (from, names) in [
        (Path::new("pages"), &["index.html", "own.css", "own.js"][..]),
        (design, &["tokens.css", "base.css", "parts.css", "fonts.css", "fonts/InterVariable.woff2", "fonts/SourceCodeVF-Upright.ttf.woff2", "scenes/desk-by-window-strip.webp", "scenes/loose-cable.webp"][..]),
    ] {
        for name in names {
            println!("cargo:rerun-if-changed={}", from.join(name).display());
            fs::copy(from.join(name), built.join(name)).unwrap_or_else(|e| panic!("{name}: {e}"));
        }
    }
    // Only the test app gets this. It clicks in the app's own window, because a test can't do that from outside.
    println!("cargo:rerun-if-env-changed=WORKNGN_TEST_CLICKS");
    if let Ok(clicks) = std::env::var("WORKNGN_TEST_CLICKS") {
        println!("cargo:rerun-if-changed={clicks}");
        let own = built.join("own.js");
        fs::write(&own, fs::read_to_string(&own).unwrap() + &fs::read_to_string(clicks).unwrap()).unwrap();
    }
    // The key for updates. Only the test app can get another one.
    println!("cargo:rerun-if-changed=update-key.pub");
    println!("cargo:rerun-if-env-changed=WORKNGN_TEST_UPDATE_KEY");
    let file = std::env::var("WORKNGN_TEST_UPDATE_KEY").unwrap_or_else(|_| fs::read_to_string("update-key.pub").unwrap());
    if let Some(key) = file.lines().map(str::trim).find(|line| !line.is_empty() && !line.starts_with('#')) {
        println!("cargo:rustc-env=WORKNGN_UPDATE_KEY={key}");
    }
    // A request that is missing here can't be allowed to anyone.
    let requests = &["about", "connect", "unread", "notify", "own_view", "own_open", "own_again", "own_change", "own_shortcut", "own_answer", "own_online", "own_folders", "own_choose", "own_allow", "own_forbid", "own_rules", "own_typed", "own_save", "own_limits", "own_save_limits", "own_quit", "own_setup", "own_help", "own_key", "own_save_key", "own_delete_key", "own_updates"];
    let manifest = tauri_build::AppManifest::new().commands(requests);
    tauri_build::try_build(tauri_build::Attributes::new().app_manifest(manifest)).unwrap();
}
