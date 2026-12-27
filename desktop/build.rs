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
    // The ending of the version says which app this is, see src/channel.rs. Without one, it's Workngn itself.
    println!("cargo:rerun-if-env-changed=WORKNGN_VERSION");
    let version = std::env::var("WORKNGN_VERSION").unwrap_or_default();
    let channel = ["beta", "canary", "pull"].into_iter().find(|channel| version.contains(&format!("-{channel}.")));
    // Only this file sets it. From outside, it would turn a finished version into another app.
    println!("cargo:rerun-if-env-changed=WORKNGN_CHANNEL");
    assert!(std::env::var_os("WORKNGN_CHANNEL").is_none(), "WORKNGN_CHANNEL is set. Unset it: only the version decides which app this is.");
    println!("cargo:rustc-env=WORKNGN_ICONS={}", channel.map(|channel| format!("{}/", if channel == "pull" { "canary" } else { channel })).unwrap_or_default());
    let name = match channel {
        None => "Workngn".to_owned(),
        Some("beta") => "Workngn Beta".to_owned(),
        Some("canary") => "Workngn Canary".to_owned(),
        Some(_) => format!("Workngn Pull Request {}", version.rsplit('.').next().unwrap()),
    };
    println!("cargo:rustc-env=WORKNGN_NAME={name}");
    if let Some(channel) = channel {
        println!("cargo:rustc-env=WORKNGN_CHANNEL={channel}");
        let page = built.join("index.html");
        let text = fs::read_to_string(&page).unwrap();
        assert!(text.contains("<title>Workngn</title>") && text.contains("</svg>Workngn</p>"));
        fs::write(page, text.replace("<title>Workngn</title>", &format!("<title>{name}</title>")).replace("</svg>Workngn</p>", &format!("</svg>{name}</p>"))).unwrap();
    }
    // The key for updates: each of the three apps has its own, and the test build of a pull request has none. Only the test app can get another one.
    let line = |file: &str| file.lines().map(str::trim).find(|line| !line.is_empty() && !line.starts_with('#')).map(String::from);
    let mut keys = Vec::new();
    for (whose, name) in [(None, "update-key.pub"), (Some("beta"), "update-key-beta.pub"), (Some("canary"), "update-key-canary.pub")] {
        println!("cargo:rerun-if-changed={name}");
        if let Some(key) = line(&fs::read_to_string(name).unwrap()) {
            assert!(keys.iter().all(|(_, other)| *other != key), "{name} has the key of another app");
            keys.push((whose, key));
        }
    }
    println!("cargo:rerun-if-env-changed=WORKNGN_TEST_UPDATE_KEY");
    let own = || keys.into_iter().find(|(whose, _)| *whose == channel).map(|(_, key)| key);
    if let Some(key) = std::env::var("WORKNGN_TEST_UPDATE_KEY").map_or_else(|_| own(), |file| line(&file)) {
        println!("cargo:rustc-env=WORKNGN_UPDATE_KEY={key}");
    }
    // A request that is missing here can't be allowed to anyone.
    let requests = &["about", "connect", "unread", "notify", "switch_server", "own_view", "own_open", "own_forget_server", "own_place", "own_name", "own_places", "own_again", "own_change", "own_shortcut", "own_answer", "own_online", "own_folders", "own_choose", "own_allow", "own_forbid", "own_rules", "own_typed", "own_save", "own_limits", "own_save_limits", "own_quit", "own_setup", "own_help", "own_key", "own_save_key", "own_delete_key", "own_updates", "own_backups", "own_open_backup", "own_forgotten", "own_service", "own_typed_service", "own_save_service", "own_remove_service", "own_service_key", "own_coding", "own_connect_tool", "own_codex", "own_answer_tool", "own_disconnect_tool"];
    let manifest = tauri_build::AppManifest::new().commands(requests);
    tauri_build::try_build(tauri_build::Attributes::new().app_manifest(manifest)).unwrap();
}
