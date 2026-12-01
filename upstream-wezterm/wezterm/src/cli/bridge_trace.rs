//! Beth Studio (patch 0214): what the bridge writes to `freeze.log`.
//!
//! * `PEDIDO LENTO`: every request to the host above 250 ms, with its kind,
//!   pane and byte count; `PEDIDO PARADO` while one is still without answer
//!   after 1 s;
//! * `ECO LENTO`: a key whose echo takes more than 1 s, when it began, when
//!   it ended, and how far it got (received from the Studio, taken from the
//!   queue, answered by the host, screen read without a change).
//!
//! The bridge is one async loop: while it waits for the host nothing else in
//! it runs, so a thread of its own does the noticing.
//!
//! Only ids, counts and times: never the keys or the screen.

use mux::pane::PaneId;
use promise::busy::{self, Done};
use std::collections::HashMap;
use std::sync::{Mutex, OnceLock};
use std::time::{Duration, Instant};
use wtinator::freeze_log::{describe, note, stamp_ago, Clock};

const ROLE: &str = "ponte";
const SLOW_REQUEST_MS: u64 = 250;
const STUCK_MS: u64 = 1000;
const SLOW_ECHO: Duration = Duration::from_secs(1);
/// With the host answering and the screen still the same, the key simply has
/// no echo (a password, an arrow at the end of a line): stop waiting.
const NO_ECHO: Duration = Duration::from_secs(3);
/// Keys without echo are normal: one line per pane in this time.
const NO_ECHO_EVERY: Duration = Duration::from_secs(60);
const GIVE_UP: Duration = Duration::from_secs(120);

/// Start recording. Once per bridge.
pub fn start() {
    wtinator::freeze_log::adopt_session();
    busy::enable(SLOW_REQUEST_MS, on_done);
    let _ = std::thread::Builder::new()
        .name("bethstudio-bridge-watch".into())
        .spawn(watch);
}

fn on_done(done: Done) {
    let ms = done.us / 1000;
    note(
        ROLE,
        format!(
            "PEDIDO LENTO inicio={} ms={ms} {}",
            stamp_ago(Duration::from_millis(ms)),
            describe("op", &done.tag)
        ),
    );
}

#[derive(Clone)]
struct Key {
    /// Read from the Studio's pipe.
    received: Instant,
    /// Taken from the bridge's own queue and sent to the host.
    sent: Instant,
    /// The host answered the write.
    answered: Option<Instant>,
    /// Screens read since then, all without a change.
    reads: u32,
    announced: bool,
}

#[derive(Default)]
struct Keys {
    waiting: HashMap<PaneId, Key>,
    last_no_echo: HashMap<PaneId, Instant>,
}

static KEYS: OnceLock<Mutex<Keys>> = OnceLock::new();

fn with_keys<T>(f: impl FnOnce(&mut Keys) -> T) -> T {
    let keys = KEYS.get_or_init(Default::default);
    f(&mut keys.lock().unwrap_or_else(|e| e.into_inner()))
}

pub fn key_sent(pane: PaneId, received: Instant) {
    with_keys(|k| {
        k.waiting.entry(pane).or_insert_with(|| Key {
            received,
            sent: Instant::now(),
            answered: None,
            reads: 0,
            announced: false,
        });
    });
}

pub fn key_answered(pane: PaneId) {
    with_keys(|k| {
        if let Some(key) = k.waiting.get_mut(&pane) {
            key.answered.get_or_insert_with(Instant::now);
        }
    });
}

/// The screen of `pane` was read. `changed`: that is the echo.
pub fn screen_read(pane: PaneId, changed: bool) {
    let line = with_keys(|k| {
        if !changed {
            if let Some(key) = k.waiting.get_mut(&pane) {
                key.reads += 1;
            }
            return None;
        }
        let key = k.waiting.remove(&pane)?;
        (key.received.elapsed() >= SLOW_ECHO).then(|| end_line("FIM", pane, &key))
    });
    if let Some(line) = line {
        note(ROLE, line);
    }
}

pub fn pane_gone(pane: PaneId) {
    with_keys(|k| {
        k.waiting.remove(&pane);
        k.last_no_echo.remove(&pane);
    });
}

fn stage(key: &Key) -> &'static str {
    match (key.answered, key.reads) {
        (None, _) => "host_nao_respondeu_a_escrita",
        (Some(_), 0) => "host_respondeu_tela_nao_lida",
        (Some(_), _) => "tela_lida_sem_mudanca",
    }
}

fn end_line(what: &str, pane: PaneId, key: &Key) -> String {
    let queue = key.sent.duration_since(key.received).as_millis();
    let answer = match key.answered {
        Some(t) => t.duration_since(key.sent).as_millis().to_string(),
        None => format!("{}+", key.sent.elapsed().as_millis()),
    };
    format!(
        "ECO LENTO {what} pane={pane} inicio={} ms={} fila_ponte_ms={queue} \
         resposta_escrita_ms={answer} leituras_sem_mudanca={}",
        stamp_ago(key.received.elapsed()),
        key.received.elapsed().as_millis(),
        key.reads
    )
}

/// Lines for the keys still waiting, at this moment.
fn check(k: &mut Keys) -> Vec<String> {
    let mut out = vec![];
    let mut done = vec![];
    for (&pane, key) in k.waiting.iter_mut() {
        let age = key.received.elapsed();
        let no_echo = key.answered.is_some() && key.reads >= 3;
        if no_echo && age >= NO_ECHO {
            if key.announced {
                out.push(end_line("SEM_ECO", pane, key));
            }
            done.push(pane);
            continue;
        }
        if age >= GIVE_UP {
            out.push(end_line("DESISTIU", pane, key));
            done.push(pane);
            continue;
        }
        if age < SLOW_ECHO || key.announced {
            continue;
        }
        if no_echo {
            let last = k.last_no_echo.get(&pane);
            if last.map_or(false, |t| t.elapsed() < NO_ECHO_EVERY) {
                continue;
            }
            k.last_no_echo.insert(pane, Instant::now());
        }
        key.announced = true;
        out.push(format!(
            "ECO LENTO INICIO pane={pane} inicio={} ms={} etapa={} fila_ponte_ms={}",
            stamp_ago(age),
            age.as_millis(),
            stage(key),
            key.sent.duration_since(key.received).as_millis()
        ));
    }
    for pane in done {
        k.waiting.remove(&pane);
    }
    out
}

fn watch() {
    const TICK: Duration = Duration::from_millis(250);
    let mut clock = Clock::new();
    let mut seen: Vec<u64> = vec![];
    loop {
        std::thread::sleep(TICK);
        let (late, asleep) = clock.late(TICK);
        if asleep >= Duration::from_secs(1) {
            // Suspended: the ages below mean nothing.
            with_keys(|k| k.waiting.clear());
            continue;
        }
        if late >= Duration::from_secs(1) {
            note(
                ROLE,
                format!(
                    "VIGIA ATRASADO inicio={} ms={} (a ponte ou o PC inteiro parou)",
                    stamp_ago(late),
                    late.as_millis()
                ),
            );
        }
        for line in with_keys(check) {
            note(ROLE, line);
        }
        let open = busy::open_sections(STUCK_MS * 1000);
        for o in &open {
            if !seen.contains(&o.gen) {
                let ms = busy::now_us().saturating_sub(o.since_us) / 1000;
                note(
                    ROLE,
                    format!(
                        "PEDIDO PARADO inicio={} ms={ms} {}",
                        stamp_ago(Duration::from_millis(ms)),
                        describe("op", &o.tag)
                    ),
                );
            }
        }
        seen = open.iter().map(|o| o.gen).collect();
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn key(age_ms: u64, answered: bool, reads: u32) -> Key {
        let received = Instant::now() - Duration::from_millis(age_ms);
        Key {
            received,
            sent: received + Duration::from_millis(1),
            answered: answered.then(|| received + Duration::from_millis(5)),
            reads,
            announced: false,
        }
    }

    #[test]
    fn a_key_the_host_never_took_is_announced_once() {
        let mut k = Keys::default();
        k.waiting.insert(2, key(900, false, 0));
        assert!(check(&mut k).is_empty());
        k.waiting.insert(2, key(1500, false, 0));
        let out = check(&mut k);
        assert_eq!(out.len(), 1);
        assert!(out[0].contains("ECO LENTO INICIO pane=2 "), "{}", out[0]);
        assert!(out[0].contains("host_nao_respondeu_a_escrita"), "{}", out[0]);
        assert!(check(&mut k).is_empty());
        // It is kept well past the 3 s of a key without echo.
        k.waiting.get_mut(&2).unwrap().received -= Duration::from_secs(60);
        assert!(check(&mut k).is_empty());
        assert!(k.waiting.contains_key(&2));
        k.waiting.get_mut(&2).unwrap().received -= Duration::from_secs(61);
        assert!(check(&mut k)[0].contains("DESISTIU"));
        assert!(k.waiting.is_empty());
    }

    #[test]
    fn keys_without_echo_do_not_flood() {
        let mut k = Keys::default();
        k.waiting.insert(2, key(1500, true, 200));
        assert!(check(&mut k)[0].contains("tela_lida_sem_mudanca"));
        k.waiting.get_mut(&2).unwrap().received -= Duration::from_secs(2);
        assert!(check(&mut k)[0].contains("SEM_ECO"));
        assert!(k.waiting.is_empty());
        for _ in 0..5 {
            k.waiting.insert(2, key(1500, true, 200));
            assert!(check(&mut k).is_empty());
            k.waiting.get_mut(&2).unwrap().received -= Duration::from_secs(2);
            assert!(check(&mut k).is_empty());
        }
        // Another pane has its own line.
        k.waiting.insert(3, key(1500, true, 200));
        assert_eq!(check(&mut k).len(), 1);
    }
}
