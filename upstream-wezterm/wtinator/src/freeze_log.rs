//! Beth Studio (patch 0214): `freeze.log`, one file for the pauses the host,
//! the bridge, the Studio and the page notice (the last two write from Go, in
//! `bethstudio-web/freeze_log.go`, with the same line format and limits).
//!
//! A note is stamped when it happens and written by a thread of its own, so a
//! stuck disk or a stuck main thread does not stop the one that noticed.
//! Notes carry names, ids, counts and times only.

use std::collections::VecDeque;
use std::path::Path;
use std::sync::mpsc::{sync_channel, SyncSender};
use std::sync::atomic::{AtomicU64, Ordering};
use std::sync::OnceLock;
use std::time::{Duration, Instant};

pub const FILE: &str = "freeze.log";
const OLD: &str = "freeze.1.log";
const MAX_BYTES: u64 = 512 * 1024;
/// Per process. What does not fit is counted.
const MAX_PER_MINUTE: usize = 120;

static QUEUE: OnceLock<SyncSender<(String, String)>> = OnceLock::new();
static LOST: AtomicU64 = AtomicU64::new(0);

/// Queue a line; never blocks. `role` is fixed by the first call.
pub fn note(role: &'static str, message: String) {
    let tx = QUEUE.get_or_init(|| {
        let (tx, rx) = sync_channel::<(String, String)>(256);
        let _ = std::thread::Builder::new()
            .name("bethstudio-freeze-log".into())
            .spawn(move || {
                let mut limit = Limit::default();
                while let Ok(first) = rx.recv() {
                    let mut lines = vec![first];
                    while let Ok(more) = rx.try_recv() {
                        lines.push(more);
                    }
                    let lost = LOST.swap(0, Ordering::Relaxed);
                    let text = limit.text(role, lines, lost, Instant::now());
                    let started = Instant::now();
                    if let Ok(dir) = crate::session::session_dir() {
                        append(&dir, &text);
                        // The write itself being slow is a sign too.
                        let ms = started.elapsed().as_millis();
                        if ms >= 500 {
                            let line = line(
                                role,
                                &crate::host::life_stamp(),
                                &format!("LENTO FIM etapa=grava_freeze_log ms={ms}"),
                            );
                            append(&dir, &line);
                        }
                    }
                }
            });
        tx
    });
    if tx
        .try_send((crate::host::life_stamp(), message))
        .is_err()
    {
        LOST.fetch_add(1, Ordering::Relaxed);
    }
}

fn line(role: &str, stamp: &str, message: &str) -> String {
    format!(
        "{stamp} pid={} host_id={} {role} {}{message}\n",
        std::process::id(),
        crate::host::id_label(),
        session()
    )
}

/// `sessao=<id> ` of the Studio that started this bridge (patch 0214); the
/// host outlives its Studio and has none.
fn session() -> &'static str {
    SESSION.get().map_or("", |s| s.as_str())
}

static SESSION: OnceLock<String> = OnceLock::new();

/// Bridge only, before its first spawn: terminals inherit the environment of
/// the bridge, and this id is not for them.
pub fn adopt_session() {
    const NAME: &str = "BETHSTUDIO_SESSION";
    let id = std::env::var(NAME).unwrap_or_default();
    std::env::remove_var(NAME);
    if id.len() == 8 && id.bytes().all(|b| b.is_ascii_hexdigit()) {
        let _ = SESSION.set(format!("sessao={id} "));
    }
}

#[derive(Default)]
struct Limit {
    recent: VecDeque<Instant>,
    dropped: u64,
}

impl Limit {
    fn text(
        &mut self,
        role: &str,
        lines: Vec<(String, String)>,
        lost: u64,
        now: Instant,
    ) -> String {
        self.dropped += lost;
        let mut out = String::new();
        for (stamp, message) in lines {
            while self
                .recent
                .front()
                .is_some_and(|t| now.duration_since(*t) > Duration::from_secs(60))
            {
                self.recent.pop_front();
            }
            if self.recent.len() >= MAX_PER_MINUTE {
                self.dropped += 1;
                continue;
            }
            self.recent.push_back(now);
            if self.dropped > 0 {
                let n = std::mem::take(&mut self.dropped);
                out.push_str(&line(role, &stamp, &format!("SUPRIMIDAS linhas={n}")));
            }
            out.push_str(&line(role, &stamp, &message));
        }
        out
    }
}

fn append(dir: &Path, text: &str) {
    if text.is_empty() {
        return;
    }
    let path = dir.join(FILE);
    let len = std::fs::metadata(&path).map(|m| m.len()).unwrap_or(0);
    if len > MAX_BYTES {
        let _ = std::fs::rename(&path, dir.join(OLD));
    }
    if len > MAX_BYTES * 4 {
        // The rename keeps failing: stop growing.
        if std::fs::metadata(&path).map(|m| m.len()).unwrap_or(0) > MAX_BYTES * 4 {
            return;
        }
    }
    if let Ok(mut f) = std::fs::OpenOptions::new()
        .create(true)
        .append(true)
        .open(&path)
    {
        use std::io::Write;
        let _ = f.write_all(text.as_bytes());
    }
}

/// `YYYY-MM-DD HH:MM:SS.mmm` of `ago` before now.
pub fn stamp_ago(ago: Duration) -> String {
    (chrono::Local::now() - chrono::Duration::milliseconds(ago.as_millis() as i64))
        .format("%Y-%m-%d %H:%M:%S%.3f")
        .to_string()
}

/// `op=X pane=N bytes=N`, leaving out what is not known.
pub fn describe(name: &str, tag: &promise::busy::Tag) -> String {
    let mut out = format!("{name}={}", tag.op.name());
    if let Some(p) = tag.pane {
        out.push_str(&format!(" pane={p}"));
    }
    if tag.bytes > 0 {
        out.push_str(&format!(" bytes={}", tag.bytes));
    }
    out
}

/// Says when the watchdog itself was not running, and why. The caller calls
/// `late` right after a sleep of `expected`.
pub struct Clock {
    last: Instant,
    last_awake: Option<u64>,
}

impl Clock {
    pub fn new() -> Self {
        Clock {
            last: Instant::now(),
            last_awake: awake_100ns(),
        }
    }

    /// How much longer than `expected` passed, and how much of that the PC
    /// spent suspended.
    pub fn late(&mut self, expected: Duration) -> (Duration, Duration) {
        let now = Instant::now();
        let awake = awake_100ns();
        let total = now.duration_since(self.last);
        let asleep = match (self.last_awake, awake) {
            (Some(a), Some(b)) => {
                total.saturating_sub(Duration::from_nanos(b.saturating_sub(a) * 100))
            }
            _ => Duration::ZERO,
        };
        self.last = now;
        self.last_awake = awake;
        (total.saturating_sub(expected), asleep)
    }
}

/// Time the PC was not suspended, where the system tells.
#[allow(unsafe_code)]
fn awake_100ns() -> Option<u64> {
    #[cfg(windows)]
    {
        use windows_sys::Win32::System::WindowsProgramming::QueryUnbiasedInterruptTime;
        let mut t = 0u64;
        (unsafe { QueryUnbiasedInterruptTime(&mut t) } != 0).then_some(t)
    }
    #[cfg(not(windows))]
    {
        None
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn lines(n: usize) -> Vec<(String, String)> {
        (0..n).map(|i| ("T".to_string(), format!("m{i}"))).collect()
    }

    #[test]
    fn too_many_lines_are_counted_not_written() {
        let mut l = Limit::default();
        let t = Instant::now();
        let out = l.text("host", lines(MAX_PER_MINUTE + 30), 0, t);
        assert_eq!(out.lines().count(), MAX_PER_MINUTE);
        assert_eq!(l.text("host", lines(5), 2, t), "");
        let out = l.text("host", lines(1), 0, t + Duration::from_secs(61));
        assert_eq!(out.lines().count(), 2);
        assert!(out.contains("SUPRIMIDAS linhas=37"), "{out}");
    }

    #[test]
    fn the_file_rotates() {
        let dir = std::env::temp_dir().join(format!("bfl-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        append(&dir, &"x".repeat(MAX_BYTES as usize + 1));
        append(&dir, "novo\n");
        assert_eq!(std::fs::read_to_string(dir.join(FILE)).unwrap(), "novo\n");
        assert!(std::fs::metadata(dir.join(OLD)).unwrap().len() > MAX_BYTES);
        std::fs::remove_dir_all(&dir).unwrap();
    }

    #[test]
    fn the_clock_tells_a_late_wakeup() {
        let mut c = Clock::new();
        std::thread::sleep(Duration::from_millis(120));
        let (late, asleep) = c.late(Duration::from_millis(20));
        assert!(late >= Duration::from_millis(90), "{late:?}");
        assert!(asleep < Duration::from_millis(60), "{asleep:?}");
    }

    #[test]
    fn stamps_look_like_the_other_logs() {
        let a = stamp_ago(Duration::from_secs(3600));
        assert_eq!(a.len(), crate::host::life_stamp().len());
    }
}
