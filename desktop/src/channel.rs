//! Workngn, Workngn Beta and Workngn Canary are three apps that can stand beside each other. The ending of the version
//! decides which one this is, see build.rs. Everything that differs between them is here and in build.sh.

/// Takes the value for this app.
pub const fn of<T: Copy>(stable: T, beta: T, canary: T) -> T {
    match option_env!("WORKNGN_CHANNEL") {
        None => stable,
        Some(channel) => if channel.len() == "beta".len() { beta } else { canary },
    }
}

pub const NAME: &str = of("Workngn", "Workngn Beta", "Workngn Canary");
/// The first part of its links. The system opens each kind with its own app.
pub const LINK: &str = of("workngn", "workngn-beta", "workngn-canary");
/// The program that connects this computer. On Linux, two packages can't bring a file with the same name.
pub const RUNNER: &str = of("workbench-runner", "workbench-runner-beta", "workbench-runner-canary");
/// The server for one person on this computer, see local.rs.
pub const SERVER: &str = of("workngn-server", "workngn-server-beta", "workngn-server-canary");
/// The first part of the files that update it.
pub const FILES: &str = of("Workngn-", "Workngn-Beta-", "Workngn-Canary-");
/// How the ending of its versions begins.
const ENDING: &str = of("", "beta.", "canary.");
#[cfg(target_os = "linux")]
pub const ENTRY: &str = of("Workngn.desktop", "Workngn Beta.desktop", "Workngn Canary.desktop");
#[cfg(target_os = "linux")]
pub const ICON: &[u8] = include_bytes!(concat!("../icons/", env!("WORKNGN_ICONS"), "tray.png"));
#[cfg(target_os = "linux")]
pub const ICON_BUSY: &[u8] = include_bytes!(concat!("../icons/", env!("WORKNGN_ICONS"), "tray-busy.png"));

/// Whether this version is one of this app. Each app takes updates only from its own row of versions, so nobody gets a
/// canary by accident. `ending` is what comes after the "-", and empty for a finished version.
pub fn has(ending: &str) -> bool {
    fits(ENDING, ending)
}

fn fits(own: &str, ending: &str) -> bool {
    match ending.strip_prefix(own) {
        Some(number) if !own.is_empty() => !number.is_empty() && number.bytes().all(|one| one.is_ascii_digit()),
        Some(rest) => rest.is_empty(),
        None => false,
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn each_app_takes_only_its_own_versions() {
        for (own, ending) in [("", ""), ("beta.", "beta.3"), ("canary.", "canary.812")] {
            for other in ["", "beta.3", "canary.812", "rc.1", "beta.", "beta.3.canary.1", "canary", "canary.1x"] {
                assert_eq!(fits(own, other), other == ending, "{own:?} and {other:?}");
            }
        }
    }
}
