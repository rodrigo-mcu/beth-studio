//! Beth Studio (patch 0212): lets `mux`, its domains and the mux server
//! report events to the host's life log without knowing about `wtinator`.
//! With no sink set (CLI, tests) a note costs one atomic load.
//!
//! Notes never carry terminal contents, keys, command lines, environment
//! variables or tokens: error texts go through `redact`.

use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::OnceLock;

static SINK: OnceLock<fn(String)> = OnceLock::new();

/// Clients connected now, and connections accepted since the last read.
pub static CLIENTS: AtomicUsize = AtomicUsize::new(0);
pub static ACCEPTED: AtomicUsize = AtomicUsize::new(0);

/// `sink` must not block: notes come from the main thread too.
pub fn set_sink(sink: fn(String)) {
    let _ = SINK.set(sink);
}

pub fn note(message: impl FnOnce() -> String) {
    if let Some(sink) = SINK.get() {
        sink(message());
    }
}

/// Counts a client connection while it is alive.
pub struct ClientGuard;

impl ClientGuard {
    pub fn new() -> Self {
        CLIENTS.fetch_add(1, Ordering::Relaxed);
        ACCEPTED.fetch_add(1, Ordering::Relaxed);
        Self
    }
}

impl Drop for ClientGuard {
    fn drop(&mut self) {
        CLIENTS.fetch_sub(1, Ordering::Relaxed);
    }
}

/// An error or panic text without what it quotes: everything between the
/// first and the last back quote or double quote becomes `…` (that is where
/// command lines, paths and slices of terminal text show up). One line, at
/// most 240 characters.
pub fn redact(text: &str) -> String {
    let is_quote = |c: char| c == '`' || c == '"';
    let cut = match (text.find(is_quote), text.rfind(is_quote)) {
        (Some(a), Some(b)) if a < b => format!("{}`…`{}", &text[..a], &text[b + 1..]),
        (Some(a), _) => format!("{}`…", &text[..a]),
        _ => text.to_string(),
    };
    let mut out: String = cut
        .chars()
        .map(|c| if c.is_control() { ' ' } else { c })
        .take(240)
        .collect();
    if cut.chars().count() > 240 {
        out.push('…');
    }
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn redact_drops_quoted_text() {
        assert_eq!(
            redact("CreateProcessW `\"x.exe --token `abc\"` in cwd `Some(\"C:\\\\s\")` failed: not found"),
            "CreateProcessW `…` failed: not found"
        );
        assert_eq!(redact("byte 3 of `senha secreta\n"), "byte 3 of `…");
        assert_eq!(redact("a\nb"), "a b");
        assert_eq!(redact("ponteiro é nulo"), "ponteiro é nulo");
        assert_eq!(redact(&"x".repeat(5000)).chars().count(), 241);
    }

    #[test]
    fn client_guard_counts() {
        let before = CLIENTS.load(Ordering::Relaxed);
        let guard = ClientGuard::new();
        assert_eq!(CLIENTS.load(Ordering::Relaxed), before + 1);
        drop(guard);
        assert_eq!(CLIENTS.load(Ordering::Relaxed), before);
    }
}
