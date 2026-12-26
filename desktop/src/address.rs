//! Which server addresses the app accepts, and where the workspace's page may go.
use crate::channel;
use std::{
    collections::VecDeque,
    time::{Duration, Instant},
};
use sha2::{Digest, Sha256};
use tauri::Url;

/// Turns what a person typed into the server's address, without the path.
/// The error is a sentence for that person.
pub fn read(typed: &str) -> Result<Url, &'static str> {
    let whole = whole(typed)?;
    Url::parse(&whole.origin().ascii_serialization()).map_err(|_| UNCLEAR)
}

/// The page to join, such as /join#ABC, if a person pasted an invite link. Opening it changes nothing yet: they
/// still have to say yes there.
pub fn invitation(typed: &str) -> Option<String> {
    let link = whole(typed).ok()?;
    let code = link.fragment().filter(|code| (1..=100).contains(&code.len()) && code.bytes().all(|b| b.is_ascii_alphanumeric()))?;
    (link.path() == "/join" && link.query().is_none()).then(|| format!("/join#{code}"))
}

const UNCLEAR: &str = "This isn't a complete address. It looks like https://chat.example.com.";

fn whole(typed: &str) -> Result<Url, &'static str> {
    let typed = typed.trim();
    if typed.is_empty() {
        return Err("Enter the address of your workspace.");
    }
    if typed.len() > 2000 {
        return Err(UNCLEAR);
    }
    let whole = if typed.contains("://") {
        typed.to_owned()
    } else {
        let secure = Url::parse(&format!("https://{typed}")).map_err(|_| UNCLEAR)?;
        format!("{}://{typed}", if on_this_computer(&secure) { "http" } else { "https" })
    };
    let url = Url::parse(&whole).map_err(|_| UNCLEAR)?;
    if !url.username().is_empty() || url.password().is_some() {
        return Err("Leave out the part before the @ sign."); // it can hide where an address really leads
    }
    match url.scheme() {
        "https" => {}
        "http" if on_this_computer(&url) => {}
        "http" => return Err("The address must start with https, so that nobody can read along."),
        _ => return Err(UNCLEAR),
    }
    Ok(url)
}

pub fn on_this_computer(url: &Url) -> bool {
    // The url library reads the many ways to write a number, such as 127.1.
    match url.host_str() {
        Some("localhost" | "[::1]") => true,
        Some(host) => host.parse::<std::net::Ipv4Addr>().is_ok_and(|ip| ip.is_loopback()),
        None => false,
    }
}

/// What to do when the page wants to go somewhere.
#[derive(Debug, PartialEq)]
pub enum Way {
    Stay,
    Browser,
    Nowhere,
}

pub fn way(to: &Url, server: &Url) -> Way {
    // The scheme is compared too, because a blob: address has the origin of the page that made it.
    if to.scheme() == server.scheme() && to.origin() == server.origin() {
        Way::Stay
    } else if to.scheme() == "https" && to.username().is_empty() && to.password().is_none() {
        Way::Browser
    } else {
        Way::Nowhere
    }
}

/// Where a link such as workngn://chat.example.com/w/1/c/2 leads. Anyone can write one, on any website.
#[derive(Debug, PartialEq)]
pub enum Link {
    /// A workspace's page on the person's own server, without the server.
    Page(String),
    /// Another server. The app never opens it, and only says its name.
    Elsewhere(String),
    Nowhere,
}

pub fn link(text: &str, server: &Url) -> Link {
    let Some(rest) = text.strip_prefix(channel::LINK).and_then(|rest| rest.strip_prefix("://")).filter(|rest| rest.len() <= 2000) else { return Link::Nowhere };
    let Ok(to) = Url::parse(&format!("{}://{rest}", server.scheme())) else { return Link::Nowhere };
    if !to.username().is_empty() || to.password().is_some() {
        Link::Nowhere
    } else if to.origin() != server.origin() {
        Link::Elsewhere(to.host_str().unwrap_or_default().chars().take(100).collect())
    } else if to.path().starts_with("/w/") {
        // Only the workspace's pages: opening one of them never changes anything.
        Link::Page(to.as_str()[to.origin().ascii_serialization().len()..].to_owned())
    } else {
        Link::Nowhere
    }
}

/// Keeps a page from filling the person's browser with tabs.
#[derive(Default)]
pub struct Links(VecDeque<Instant>);

impl Links {
    pub fn may_open(&mut self, now: Instant) -> bool {
        self.0.retain(|then| now.duration_since(*then) < Duration::from_secs(10));
        let free = self.0.len() < 5;
        if free {
            self.0.push_back(now);
        }
        free
    }
}

/// A fixed name for the place where the sign-in for one server is kept, apart from other servers.
pub fn storage(server: &Url) -> [u8; 16] {
    storage_for(server, channel::APART)
}

fn storage_for(server: &Url, app: &str) -> [u8; 16] {
    let whole = Sha256::digest((server.origin().ascii_serialization() + app).as_bytes());
    std::array::from_fn(|i| whole[i])
}

/// Every page of the server, as Tauri writes it.
pub fn pages(server: &Url) -> String {
    format!("{}/*", server.origin().ascii_serialization())
}

/// Whether the answer of /api/v1/health comes from a Workngn server.
pub fn is_workngn(answer: &str) -> bool {
    let Ok(answer) = serde_json::from_str::<serde_json::Value>(answer) else { return false };
    answer["version"].is_string() && matches!(answer["database"].as_str(), Some("ok" | "unavailable"))
}

/// The color in a page's answer, such as "rgb(255, 255, 255)". The page is not trusted to answer well.
pub fn color(answer: &str) -> Option<(u8, u8, u8)> {
    let mut parts = answer.strip_prefix("rgb(")?.strip_suffix(')')?.split(", ").map(|n| n.parse().ok());
    let color = (parts.next()??, parts.next()??, parts.next()??);
    parts.next().is_none().then_some(color)
}

#[cfg(test)]
mod tests {
    use super::*;
    use tauri::utils::url::UrlPattern;

    fn ok(typed: &str) -> String {
        read(typed).unwrap_or_else(|e| panic!("{typed}: {e}")).to_string()
    }
    fn url(text: &str) -> Url {
        Url::parse(text).unwrap()
    }

    #[test]
    fn accepts_what_people_type() {
        assert_eq!(ok("https://chat.example.com"), "https://chat.example.com/");
        assert_eq!(ok("  chat.example.com "), "https://chat.example.com/");
        assert_eq!(ok("chat.example.com:8443"), "https://chat.example.com:8443/");
        assert_eq!(ok("https://Chat.Example.com/w/1/c/2?x=1#y"), "https://chat.example.com/");
        assert_eq!(ok("localhost:5173"), "http://localhost:5173/");
        assert_eq!(ok("http://127.0.0.1:5173/w"), "http://127.0.0.1:5173/");
        assert_eq!(ok("http://[::1]:5173"), "http://[::1]:5173/");
    }

    #[test]
    fn an_invite_link_leads_to_its_page() {
        let join = Some("/join#K7Q2ABC".to_owned());
        assert_eq!(invitation(" https://chat.example.com/join#K7Q2ABC "), join);
        assert_eq!(invitation("chat.example.com/join#K7Q2ABC"), join);
        assert_eq!(invitation("http://127.0.0.1:8080/join#K7Q2ABC"), join);
        assert_eq!(ok("https://chat.example.com/join#K7Q2ABC"), "https://chat.example.com/");
        for other in [
            "https://chat.example.com", "https://chat.example.com/join", "https://chat.example.com/join#", "https://chat.example.com/w/1#K7Q2ABC",
            "https://chat.example.com/join/x#K7Q2ABC", "https://chat.example.com/join?x=1#K7Q2ABC", "https://chat.example.com/join#a/../b",
            "http://chat.example.com/join#K7Q2ABC", "https://chat.example.com@evil.example/join#K7Q2ABC", "javascript:alert(1)",
        ] {
            assert_eq!(invitation(other), None, "{other}");
        }
        assert_eq!(invitation(&format!("https://chat.example.com/join#{}", "a".repeat(101))), None);
    }

    #[test]
    fn refuses_addresses_that_could_do_harm() {
        for typed in [
            "", "   ", "http://chat.example.com", "http://192.168.1.5", "http://0.0.0.0:80", "http://localhost.example.com",
            "http://127.0.0.1.example.com", "https://chat.example.com@evil.example", "https://a:b@evil.example",
            "file:///etc/hosts", "javascript:alert(1)", "javascript://x/%0aalert(1)", "tauri://localhost", "ftp://example.com",
            "data:text/html,x", "https://", "two words",
        ] {
            assert!(read(typed).is_err(), "accepted {typed}");
        }
        assert!(read(&"a".repeat(100_000)).is_err());
    }

    #[test]
    fn shows_foreign_letters_that_imitate_others() {
        // The first letter is Cyrillic. It must not look like the real address.
        assert!(ok("https://аpple.example").starts_with("https://xn--"));
    }

    #[test]
    fn the_page_stays_on_its_server() {
        let home = url("https://chat.example.com/");
        assert_eq!(way(&url("https://chat.example.com/w/1"), &home), Way::Stay);
        assert_eq!(way(&url("https://example.com/news"), &home), Way::Browser);
        assert_eq!(way(&url("https://chat.example.com:444/"), &home), Way::Browser);
        for to in [
            "http://chat.example.com/", "http://example.com/", "file:///etc/hosts", "tauri://localhost/", "about:blank",
            "about:srcdoc", "blob:https://chat.example.com/1", "data:text/html,x", "javascript:1", "x-anything://a",
            "https://user@example.com/", "https://:word@example.com/",
        ] {
            assert_eq!(way(&url(to), &home), Way::Nowhere, "{to}");
        }
    }

    #[test]
    fn a_link_opens_only_a_page_of_the_own_workspace() {
        let home = url("https://chat.example.com/");
        // Written for Workngn itself. A beta and a canary have links of their own.
        let link = |text: &str, server: &Url| link(&text.replace("workngn://", &format!("{}://", channel::LINK)), server);
        let page = |path: &str| Link::Page(path.to_owned());
        assert_eq!(link("workngn://chat.example.com/w/1/c/2?x=1#y", &home), page("/w/1/c/2?x=1#y"));
        assert_eq!(link("workngn://Chat.Example.com:443/w/1", &home), page("/w/1"));
        assert_eq!(link("workngn://127.0.0.1:8080/w/1", &url("http://127.0.0.1:8080/")), page("/w/1"));
        assert_eq!(link("workngn://evil.example/w/1", &home), Link::Elsewhere("evil.example".into()));
        assert_eq!(link("workngn://chat.example.com:444/w/1", &home), Link::Elsewhere("chat.example.com".into()));
        for harmful in [
            "workngn://chat.example.com/", "workngn://chat.example.com/api/v1/session", "workngn://chat.example.com/w/../join/x",
            "workngn://chat.example.com@evil.example/w/1", "workngn://", "https://chat.example.com/w/1", "javascript:alert(1)", "workngn-other://chat.example.com/w/1", "x-workngn://chat.example.com/w/1",
        ] {
            assert_eq!(link(harmful, &home), Link::Nowhere, "{harmful}");
        }
        assert_eq!(link(&format!("workngn://chat.example.com/w/{}", "x".repeat(2000)), &home), Link::Nowhere);
        for other in ["workngn", "workngn-beta", "workngn-canary", "workngn-pull"].into_iter().filter(|kind| *kind != channel::LINK) {
            assert_eq!(super::link(&format!("{other}://chat.example.com/w/1"), &home), Link::Nowhere, "{other}");
        }
    }

    #[test]
    fn opens_only_a_few_links_at_once() {
        let (mut links, start) = (Links::default(), Instant::now());
        assert_eq!((0..50).filter(|_| links.may_open(start)).count(), 5);
        assert!(!links.may_open(start + Duration::from_secs(9)));
        assert!(links.may_open(start + Duration::from_secs(10)));
    }

    #[test]
    fn keeps_servers_apart() {
        let one = storage(&url("https://a.example/w/1"));
        // Without this place, everybody would have to sign in again after an update.
        assert_eq!(storage_for(&url("https://a.example/"), "")[..], Sha256::digest(b"https://a.example")[..16]);
        assert_ne!(storage_for(&url("https://a.example/"), "Workngn Pull Request 1"), storage_for(&url("https://a.example/"), "Workngn Pull Request 2"));
        assert_eq!(one, storage(&url("https://a.example/")));
        assert_ne!(one, storage(&url("https://b.example/")));
        assert_ne!(one, storage(&url("https://a.example:444/")));
    }

    #[test]
    fn allows_exactly_one_server() {
        let pattern: UrlPattern = pages(&url("https://chat.example.com/w")).parse().unwrap();
        assert!(pattern.test(&url("https://chat.example.com/")));
        assert!(pattern.test(&url("https://chat.example.com/w/1?a=b#c")));
        for other in ["https://chat.example.com:444/", "http://chat.example.com/", "https://x.chat.example.com/", "https://example.com/chat.example.com/"] {
            assert!(!pattern.test(&url(other)), "{other}");
        }
        let near: UrlPattern = pages(&url("http://127.0.0.1:5197/")).parse().unwrap();
        assert!(near.test(&url("http://127.0.0.1:5197/w")) && !near.test(&url("http://127.0.0.1:5198/w")));
    }

    #[test]
    fn knows_a_workngn_server() {
        assert!(is_workngn(r#"{"database":"ok","version":"dev"}"#));
        assert!(is_workngn(r#"{"database":"unavailable","version":"1.2"}"#));
        for answer in ["", "<html>", "[]", "{}", r#"{"status":"ok"}"#, r#"{"database":"ok"}"#, r#"{"database":1,"version":"1"}"#] {
            assert!(!is_workngn(answer), "{answer}");
        }
    }

    #[test]
    fn reads_only_plain_colors() {
        assert_eq!(color("rgb(255, 0, 16)"), Some((255, 0, 16)));
        for answer in ["", "red", "rgb(1, 2)", "rgb(1, 2, 3, 4)", "rgb(256, 0, 0)", "rgba(0, 0, 0, 0)", "rgb(1, 2, 3"] {
            assert_eq!(color(answer), None, "{answer}");
        }
    }
}
