//! Beth Studio (patch 0171): `bethstudio cli bridge` — a long-lived mux client
//! that speaks JSON lines on stdin/stdout, for the web front end
//! (`bethstudio-web`, Go + React). One request per stdin line, one event
//! per stdout line.
//!
//! Requests:
//!   {"op":"list"}
//!   {"op":"watch","pane_id":N}      screen events for N (replaces the set)
//!   {"op":"watch","pane_ids":[N,M]} several panes
//!   {"op":"send","pane_id":N,"data":"..."}   raw bytes to the PTY
//!   {"op":"paste","pane_id":N,"data":"..."}  bracketed paste
//!   {"op":"spawn_tool","kind":"ssh"|"serial","id":"<16 hex>","window_id":W?,
//!    "request_id":"..."?}   start `bethstudio-tool.exe --ssh|--serial <id>`
//!       from this exe's folder as a new terminal (patch 0184). The pane
//!       is created in workspace "beth-studio", not in the GUI's window
//!       (patch 0190); window_id is accepted and ignored.
//!   {"op":"shells"}                          the GUI's "new terminal" list
//!   {"op":"spawn","shell_id":"powershell","window_id":W?,"cwd":"..."?,
//!    "request_id":"..."?}   start a terminal in the host (patch 0176);
//!       with window_id it becomes a new tab of that host window
//!   {"op":"separate","pane_id":N}   move the pane out of its host split
//!       into a new tab of the same host window (patch 0182), so the web
//!       UI may resize it; answers {"ev":"separated",...}
//!   {"op":"kill","pane_id":N}   close the terminal in the host (patch
//!       0180); the front end must have asked the user to confirm
//!   {"op":"resize","pane_id":N,"cols":C,"rows":R}   resize the host pane
//!       (patch 0178); refused unless the pane is alone in its host tab
//!   {"op":"scrollback","pane_id":N,"request_id":"..."?}  full scrollback
//!       + viewport as plain text (patch 0188); answers
//!       {"ev":"scrollback","request_id":"...","pane_id":N,"text":"..."}
//!   {"op":"clear_scrollback","pane_id":N,"viewport":B?,"request_id":"..."?}
//!       erase the host scrollback (and the screen except the cursor line
//!       when viewport is true), like ClearScrollback in the GUI (patch
//!       0210); answers {"ev":"cleared","request_id":"...","pane_id":N}
//!   {"op":"palette","pane_id":N,"background":"#fff","foreground":"#111",
//!    "cursor":"#..."?,"ansi":["#000",...16]?}  Studio theme → OSC 10/11
//!       (patch 0189) so Codex/Cursor detect light themes
//!
//! Events:
//!   {"ev":"list","panes":[...same items as `cli list --format json`...]}
//!   {"ev":"screen","pane_id":N,"cols":C,"rows":R,"cursor_x":X,
//!    "cursor_y":Y,"cursor_visible":B,"offset":K,"scrollback":S,
//!    "text":"<escapes>","images":[{"col":C,"row":R,"cols":W,"rows":H,
//!    "z":Z,"mime":"image/png","data":"<base64>"}]?}
//!   `offset` is the scroll offset actually shown (clamped); `scrollback`
//!   is how many lines exist above the live screen. `images` carries
//!   Kitty/iTerm placements (Ghostty-style) for the web terminal overlay.
//!   {"ev":"agent","pane_id":N,"waiting":B,"reason":"bell|toast|user_var",
//!    "detail":"..."}   an agent in the pane waits for the user (patch 0175)
//!   {"ev":"shells","shells":[{"id":"powershell","label":"PowerShell 5.1"}]}
//!   {"ev":"spawned","request_id":"...","pane_id":N,"tab_id":T,"window_id":W}
//!   {"ev":"pane_gone","pane_id":N}   a watched pane no longer exists
//!       (closed); it is dropped from the watched set (patch 0179)
//!   {"ev":"scrollback","request_id":"...","pane_id":N,"text":"..."}
//!       plain-text dump of scrollback+viewport (patch 0188)
//!   {"ev":"error","message":"..."}
//!   {"op":"mouse","pane_id":N,"kind":"press|release|move","button":
//!    "left|middle|right|wheel_up|wheel_down|none","x":X,"y":Y,
//!    "shift":B?,"ctrl":B?,"alt":B?}   mouse for a program that grabbed it
//!       (patch 0204); the screen event carries "mouse":B
//!   {"ev":"clipboard","pane_id":N,"text":"..."}  OSC 52 copy (patch 0204)
//!
//! The bridge always connects to the host (`--prefer-mux` is implied), so
//! a GUI restart does not affect it. If the host connection is lost it
//! exits with a non-zero code; the front end should start a new one.
//!
//! `text` is the visible screen as SGR escapes, rows joined by CRLF,
//! without a trailing newline: write "\x1b[H\x1b[2J" + text, then move
//! the cursor. A screen event is sent only when the pane changed.

use clap::Parser;
use super::bridge_trace;
use mux::pane::PaneId;
use promise::busy::{self, Op};
use serde::{Deserialize, Serialize};
use std::collections::{BTreeSet, HashMap};
use std::hash::{Hash, Hasher};
use std::io::{BufRead, Write};
use std::time::Duration;
use termwiz::surface::CursorVisibility;
use termwiz_funcs::lines_to_escapes;
use wezterm_client::client::Client;
use wezterm_term::StableRowIndex;

/// How often the watched panes are checked for changes.
const POLL: Duration = Duration::from_millis(30);
/// While a key waits for its echo, poll faster so the echo latency meter
/// (patch 0177) and the user both see it sooner.
const POLL_ECHO: Duration = Duration::from_millis(4);
/// Patch 0208: one background pane is checked every BG_STEP (round robin).
/// 15 agents in other tabs: each one every ~0.9 s, and a key never waits
/// behind a sweep of all of them (measured 2026-11-29: echo p50 7.5 ms with
/// one pane watched, 77 ms with 15 busy agent panes in the 30 ms sweep).
const BG_STEP: Duration = Duration::from_millis(60);
/// A key with no screen change after this long counts as this long. It is a
/// ceiling on "the screen did not change", not a measured delay: a key with no
/// echo (a password, an arrow at the end of a line) also shows as `max=3000`.
/// The check runs at the end of the loop, so a bridge that waits for the host
/// meanwhile reports the real, longer time instead (patch 0214: freeze.log
/// says which of the two it was).
const ECHO_GIVE_UP: Duration = Duration::from_secs(3);
/// One summary per pane per minute of typing.
const ECHO_REPORT_EVERY: Duration = Duration::from_secs(30);

/// Patch 0177: key -> visible screen change, per pane, measured at the
/// bridge (so it covers host + PTY/ConPTY + the program itself, and
/// nothing of the GUI or the browser). `host_rpc_max` covers the screen reads
/// only, not the write of the key, a paste, a resize or the pane list: those
/// are in freeze.log when they take 250 ms or more (patch 0214).
#[derive(Default)]
struct EchoMeter {
    pending: HashMap<PaneId, std::time::Instant>,
    samples: HashMap<PaneId, Vec<u32>>,
    rpc_max_ms: u32,
    since: Option<std::time::Instant>,
    titles: HashMap<PaneId, String>,
}

impl EchoMeter {
    fn key_sent(&mut self, pane_id: PaneId) {
        self.pending
            .entry(pane_id)
            .or_insert_with(std::time::Instant::now);
        self.since.get_or_insert_with(std::time::Instant::now);
    }

    fn screen_changed(&mut self, pane_id: PaneId) {
        if let Some(at) = self.pending.remove(&pane_id) {
            self.samples
                .entry(pane_id)
                .or_default()
                .push(at.elapsed().as_millis() as u32);
        }
    }

    fn expire(&mut self) {
        let expired: Vec<PaneId> = self
            .pending
            .iter()
            .filter(|(_, at)| at.elapsed() >= ECHO_GIVE_UP)
            .map(|(id, _)| *id)
            .collect();
        for id in expired {
            self.pending.remove(&id);
            self.samples
                .entry(id)
                .or_default()
                .push(ECHO_GIVE_UP.as_millis() as u32);
        }
    }

    fn report_if_due(&mut self) {
        let Some(since) = self.since else { return };
        if since.elapsed() < ECHO_REPORT_EVERY {
            return;
        }
        self.report_now();
    }

    /// Write what was measured so far (also on exit, so a short session
    /// is not lost).
    fn report_now(&mut self) {
        self.since = None;
        let rpc_max = std::mem::take(&mut self.rpc_max_ms);
        let mut lines = String::new();
        let stamp = chrono::Local::now().format("%Y-%m-%d %H:%M:%S%.3f");
        for (pane_id, mut v) in self.samples.drain() {
            if v.is_empty() {
                continue;
            }
            v.sort_unstable();
            let pick = |q: f64| v[((v.len() - 1) as f64 * q).round() as usize];
            let slow = v.iter().filter(|&&x| x >= 100).count();
            // Patch 0201: a fixed label, never the free-text title.
            let prog = program_label(self.titles.get(&pane_id).map(|s| s.as_str()).unwrap_or(""));
            lines.push_str(&format!(
                "{stamp} pid={} pane={pane_id} keys={} echo[p50={} p95={} max={} >=100ms={slow}] host_rpc_max={rpc_max} prog={prog}
",
                std::process::id(),
                v.len(),
                pick(0.5),
                pick(0.95),
                v[v.len() - 1],
            ));
        }
        if lines.is_empty() {
            return;
        }
        let Ok(dir) = wtinator::session::session_dir() else {
            return;
        };
        scrub_old_titles(&dir);
        let path = dir.join("bridge-latency.log");
        if std::fs::metadata(&path).map_or(false, |m| m.len() > 1024 * 1024) {
            let _ = std::fs::rename(&path, dir.join("bridge-latency.1.log"));
        }
        if let Ok(mut f) = std::fs::OpenOptions::new().create(true).append(true).open(&path) {
            let _ = f.write_all(lines.as_bytes());
        }
    }
}
/// Patch 0201: what the latency log says about a pane's program. A terminal
/// title is free text (it can carry what the user typed, even a password), so
/// the log keeps only one of these fixed labels.
fn program_label(title: &str) -> &'static str {
    const KNOWN: [&str; 14] = [
        "claude", "grok", "cursor", "codex", "gemini", "kimi", "opencode", "aider", "powershell", "pwsh", "wsl", "ssh",
        "cmd.exe", "bash",
    ];
    let t = title.to_lowercase();
    KNOWN.iter().copied().find(|k| t.contains(*k)).unwrap_or("other")
}

/// Patch 0201: logs written before this patch carry `title=` lines. Delete
/// them once per process; the file is only a diagnostic, nothing reads it back.
fn scrub_old_titles(dir: &std::path::Path) {
    static ONCE: std::sync::Once = std::sync::Once::new();
    ONCE.call_once(|| {
        for name in ["bridge-latency.log", "bridge-latency.1.log"] {
            let path = dir.join(name);
            if let Ok(bytes) = std::fs::read(&path) {
                if bytes.windows(7).any(|w| w == b" title=") {
                    let _ = std::fs::remove_file(&path);
                }
            }
        }
    });
}

/// The pane list is re-sent at most this often when it changes.
const LIST_EVERY: Duration = Duration::from_secs(2);

#[derive(Debug, Parser, Clone)]
pub struct Bridge {}

#[derive(Deserialize)]
#[serde(tag = "op", rename_all = "snake_case")]
enum Request {
    List,
    Watch {
        #[serde(default)]
        pane_id: Option<PaneId>,
        #[serde(default)]
        pane_ids: Vec<PaneId>,
        /// Patch 0208: the subset of `pane_ids` nobody sees (agents in other
        /// tabs, watched only for the "working/ready" state). Checked one at
        /// a time, every BG_STEP, never in the fast echo ticks.
        #[serde(default)]
        background_ids: Vec<PaneId>,
    },
    Send {
        pane_id: PaneId,
        data: String,
    },
    Paste {
        pane_id: PaneId,
        data: String,
    },
    Scroll {
        pane_id: PaneId,
        offset: usize,
    },
    /// Patch 0188: plain-text scrollback + viewport for Studio save/copy.
    Scrollback {
        pane_id: PaneId,
        #[serde(default)]
        request_id: Option<String>,
    },
    /// Patch 0189: push the Studio theme so agents (Codex, Cursor) see
    /// light themes via OSC 10/11. The host stores this as the client palette.
    Palette {
        pane_id: PaneId,
        background: String,
        foreground: String,
        #[serde(default)]
        cursor: String,
        /// ANSI 0–15, same order as the Studio theme.
        #[serde(default)]
        ansi: Vec<String>,
    },
    Resize {
        pane_id: PaneId,
        cols: usize,
        rows: usize,
    },
    Kill {
        pane_id: PaneId,
    },
    /// Patch 0210: erase the host scrollback of a pane ("Limpar histórico").
    ClearScrollback {
        pane_id: PaneId,
        #[serde(default)]
        viewport: bool,
        #[serde(default)]
        request_id: Option<String>,
    },
    /// Patch 0204: a mouse event for a program that grabbed the mouse.
    Mouse {
        pane_id: PaneId,
        kind: String,
        button: String,
        x: usize,
        y: i64,
        #[serde(default)]
        shift: bool,
        #[serde(default)]
        ctrl: bool,
        #[serde(default)]
        alt: bool,
    },
    Separate {
        pane_id: PaneId,
    },
    Shells,
    /// Patch 0184: start a companion tool (SSH or serial session) that
    /// lives next to this exe, as `bethstudio-tool.exe --ssh|--serial <id>`.
    SpawnTool {
        kind: String,
        id: String,
        #[serde(default)]
        window_id: Option<mux::window::WindowId>,
        #[serde(default)]
        request_id: Option<String>,
    },
    Spawn {
        shell_id: String,
        #[serde(default)]
        window_id: Option<mux::window::WindowId>,
        #[serde(default)]
        cwd: Option<String>,
        /// Patch 0197: WSL distro for `wsl.exe` shells (`-d <distro>`).
        #[serde(default)]
        distro: Option<String>,
        #[serde(default)]
        request_id: Option<String>,
    },
}

#[derive(Serialize)]
struct ShellInfo {
    id: String,
    label: String,
}

#[derive(Serialize)]
#[serde(tag = "ev", rename_all = "snake_case")]
enum Event<'a> {
    List {
        panes: &'a [super::list::CliListResultItem],
    },
    Screen {
        pane_id: PaneId,
        cols: usize,
        rows: usize,
        cursor_x: usize,
        cursor_y: i64,
        cursor_visible: bool,
        offset: usize,
        scrollback: usize,
        /// Patch 0204: the program asked for mouse reports.
        mouse: bool,
        text: &'a str,
        /// Kitty / iTerm2 inline images in the viewport (Beth Studio web).
        #[serde(skip_serializing_if = "slice_is_empty")]
        images: &'a [ScreenImage],
    },
    /// Patch 0204: OSC 52 copy from the program in the pane.
    Clipboard {
        pane_id: PaneId,
        text: &'a str,
    },
    Error {
        message: &'a str,
    },
    PaneGone {
        pane_id: PaneId,
    },
    Separated {
        pane_id: PaneId,
        tab_id: mux::tab::TabId,
        window_id: mux::window::WindowId,
    },
    Shells {
        shells: &'a [ShellInfo],
    },
    Spawned {
        request_id: &'a str,
        pane_id: PaneId,
        tab_id: mux::tab::TabId,
        window_id: mux::window::WindowId,
    },
    /// Patch 0210: the host erased the scrollback of the pane.
    Cleared {
        request_id: &'a str,
        pane_id: PaneId,
    },
    /// Beth Studio (patch 0188): full scrollback as plain text.
    Scrollback {
        request_id: &'a str,
        pane_id: PaneId,
        text: &'a str,
    },
    /// Beth Studio (patch 0175): an agent in the pane waits (or stopped
    /// waiting) for the user. Same rule as the GUI tab bar (patch 0152).
    Agent {
        pane_id: PaneId,
        waiting: bool,
        reason: &'a str,
        detail: &'a str,
    },
}

/// Alerts from the host, forwarded by the client's unilateral hook.
fn alert_channel() -> &'static (
    smol::channel::Sender<(PaneId, wezterm_term::Alert)>,
    smol::channel::Receiver<(PaneId, wezterm_term::Alert)>,
) {
    static CHANNEL: std::sync::OnceLock<(
        smol::channel::Sender<(PaneId, wezterm_term::Alert)>,
        smol::channel::Receiver<(PaneId, wezterm_term::Alert)>,
    )> = std::sync::OnceLock::new();
    CHANNEL.get_or_init(smol::channel::unbounded)
}

/// Patch 0204: panes whose program asked for mouse reports (DECSET
/// 1000/1002/1003). The host pushes this in every render-changes PDU.
fn mouse_grabbed() -> &'static std::sync::Mutex<HashMap<PaneId, bool>> {
    static GRABBED: std::sync::OnceLock<std::sync::Mutex<HashMap<PaneId, bool>>> =
        std::sync::OnceLock::new();
    GRABBED.get_or_init(Default::default)
}

fn is_mouse_grabbed(pane_id: PaneId) -> bool {
    mouse_grabbed()
        .lock()
        .map(|m| m.get(&pane_id).copied().unwrap_or(false))
        .unwrap_or(false)
}

/// Patch 0204: OSC 52 "copy to clipboard" from a program in a pane.
fn clipboard_channel() -> &'static (
    smol::channel::Sender<(PaneId, String)>,
    smol::channel::Receiver<(PaneId, String)>,
) {
    static CHANNEL: std::sync::OnceLock<(
        smol::channel::Sender<(PaneId, String)>,
        smol::channel::Receiver<(PaneId, String)>,
    )> = std::sync::OnceLock::new();
    CHANNEL.get_or_init(smol::channel::unbounded)
}

/// Larger OSC 52 payloads are dropped (a program dumping megabytes into the
/// clipboard is not a copy the user asked for).
const CLIPBOARD_MAX: usize = 1024 * 1024;

fn on_unilateral(pdu: &codec::Pdu) {
    match pdu {
        codec::Pdu::NotifyAlert(codec::NotifyAlert { pane_id, alert }) => {
            let _ = alert_channel().0.try_send((*pane_id, alert.clone()));
        }
        codec::Pdu::GetPaneRenderChangesResponse(r) => {
            if let Ok(mut m) = mouse_grabbed().lock() {
                m.insert(r.pane_id, r.mouse_grabbed);
            }
        }
        codec::Pdu::SetClipboard(codec::SetClipboard {
            pane_id,
            clipboard: Some(text),
            selection: wezterm_term::ClipboardSelection::Clipboard,
        }) if !text.is_empty() && text.len() <= CLIPBOARD_MAX => {
            let _ = clipboard_channel().0.try_send((*pane_id, text.clone()));
        }
        _ => {}
    }
}

/// Patch 0204: a mouse event from the Studio, in the program's cells
/// (0-based). The host encodes it the way the program asked (X10, SGR...).
fn mouse_event_of(
    kind: &str,
    button: &str,
    x: usize,
    y: i64,
    shift: bool,
    ctrl: bool,
    alt: bool,
) -> anyhow::Result<wezterm_term::MouseEvent> {
    use wezterm_term::{KeyModifiers, MouseButton, MouseEventKind};
    let kind = match kind {
        "press" => MouseEventKind::Press,
        "release" => MouseEventKind::Release,
        "move" => MouseEventKind::Move,
        _ => anyhow::bail!("mouse: kind inválido {kind:?}"),
    };
    let button = match button {
        "left" => MouseButton::Left,
        "middle" => MouseButton::Middle,
        "right" => MouseButton::Right,
        "wheel_up" => MouseButton::WheelUp(1),
        "wheel_down" => MouseButton::WheelDown(1),
        "wheel_left" => MouseButton::WheelLeft(1),
        "wheel_right" => MouseButton::WheelRight(1),
        "none" => MouseButton::None,
        _ => anyhow::bail!("mouse: button inválido {button:?}"),
    };
    anyhow::ensure!(x < 1000 && (0..1000).contains(&y), "mouse: fora da tela");
    let mut modifiers = KeyModifiers::NONE;
    if shift {
        modifiers |= KeyModifiers::SHIFT;
    }
    if ctrl {
        modifiers |= KeyModifiers::CTRL;
    }
    if alt {
        modifiers |= KeyModifiers::ALT;
    }
    Ok(wezterm_term::MouseEvent {
        kind,
        x,
        y,
        x_pixel_offset: 0,
        y_pixel_offset: 0,
        button,
        modifiers,
    })
}

#[cfg(test)]
mod mouse_tests {
    use super::mouse_event_of;
    use wezterm_term::{KeyModifiers, MouseButton, MouseEventKind};

    #[test]
    fn press_left_with_ctrl() {
        let e = mouse_event_of("press", "left", 3, 4, false, true, false).unwrap();
        assert_eq!(e.kind, MouseEventKind::Press);
        assert_eq!(e.button, MouseButton::Left);
        assert_eq!((e.x, e.y), (3, 4));
        assert_eq!(e.modifiers, KeyModifiers::CTRL);
    }

    #[test]
    fn wheel_and_move() {
        let e = mouse_event_of("press", "wheel_down", 0, 0, false, false, false).unwrap();
        assert_eq!(e.button, MouseButton::WheelDown(1));
        let e = mouse_event_of("move", "none", 1, 1, false, false, false).unwrap();
        assert_eq!(e.kind, MouseEventKind::Move);
    }

    #[test]
    fn rejects_garbage() {
        assert!(mouse_event_of("click", "left", 0, 0, false, false, false).is_err());
        assert!(mouse_event_of("press", "x", 0, 0, false, false, false).is_err());
        assert!(mouse_event_of("press", "left", 0, -1, false, false, false).is_err());
        assert!(mouse_event_of("press", "left", 5000, 0, false, false, false).is_err());
    }
}

/// Map a host alert to (waiting, reason, detail); None = not about waiting.
fn waiting_from_alert(alert: &wezterm_term::Alert) -> Option<(bool, &'static str, String)> {
    use wezterm_term::Alert;
    match alert {
        Alert::Bell => Some((true, "bell", String::new())),
        Alert::ToastNotification { title, body, .. } => Some((
            true,
            "toast",
            match title {
                Some(t) if !t.is_empty() => format!("{t}: {body}"),
                _ => body.clone(),
            },
        )),
        Alert::SetUserVar { name, value } => {
            let lname = name.to_ascii_lowercase();
            let is_agent_var = lname == "claude_status"
                || lname.ends_with("_status")
                || lname.ends_with("_waiting");
            if !is_agent_var {
                return None;
            }
            let waiting = wtinator::agent_wait::user_var_is_waiting(name, value);
            Some((waiting, "user_var", format!("{name}={value}")))
        }
        _ => None,
    }
}

fn emit(ev: &Event) {
    // Patch 0214: blocks when the Studio does not read the pipe.
    let _busy = busy::section(Op::BridgeStdout, None, 0);
    let mut out = std::io::stdout().lock();
    if serde_json::to_writer(&mut out, ev).is_ok() {
        let _ = out.write_all(b"\n");
        let _ = out.flush();
    }
}

fn emit_error(message: &str) {
    emit(&Event::Error { message });
}

/// How an opened terminal, or one that could not be opened, is told to the
/// front end. `what` starts the error text; the Studio reads the request id
/// after it.
fn report_spawn(what: &str, request_id: &str, result: anyhow::Result<codec::SpawnResponse>) {
    match result {
        Ok(spawned) => emit(&Event::Spawned {
            request_id,
            pane_id: spawned.pane_id,
            tab_id: spawned.tab_id,
            window_id: spawned.window_id,
        }),
        Err(err) => emit_error(&format!("{what} (request {request_id}): {err:#}")),
    }
}

impl Bridge {
    pub async fn run(self, client: Client) -> anyhow::Result<()> {
        // Patch 0217: requests that may take long run beside the loop, on the
        // same thread.
        let executor = std::rc::Rc::new(smol::LocalExecutor::new());
        let for_loop = std::rc::Rc::clone(&executor);
        // Boxed: inline, it is copied into `executor.run` and the main thread's
        // stack (1 MB on Windows) overflows, in every `cli` command.
        let run_loop: std::pin::Pin<Box<dyn std::future::Future<Output = _>>> =
            Box::pin(self.run_loop(client, for_loop));
        executor.run(run_loop).await
    }

    async fn run_loop(
        self,
        client: Client,
        executor: std::rc::Rc<smol::LocalExecutor<'static>>,
    ) -> anyhow::Result<()> {
        let _ = wezterm_client::client::BETHSTUDIO_UNILATERAL.set(on_unilateral);
        let alerts = alert_channel().1.clone();
        // Panes with an agent waiting: reason + detail, re-sent on `list`.
        let mut waiting: HashMap<PaneId, (&'static str, String)> = HashMap::new();
        bridge_trace::start();
        // Each line with the time it was read (patch 0214).
        let (tx, rx) =
            smol::channel::unbounded::<Option<(std::time::Instant, String)>>();
        std::thread::Builder::new()
            .name("bethstudio-bridge-stdin".into())
            .spawn(move || {
                let stdin = std::io::stdin();
                for line in stdin.lock().lines() {
                    match line {
                        Ok(line) => {
                            let line = (std::time::Instant::now(), line);
                            if tx.send_blocking(Some(line)).is_err() {
                                return;
                            }
                        }
                        Err(_) => break,
                    }
                }
                // stdin closed: the front end went away.
                let _ = tx.send_blocking(None);
            })?;

        let mut watched: BTreeSet<PaneId> = BTreeSet::new();
        // Patch 0208: watched panes nobody sees, polled round robin.
        let mut background: BTreeSet<PaneId> = BTreeSet::new();
        let mut bg_cursor: Option<PaneId> = None;
        let mut bg_due = std::time::Instant::now();
        // Cheap screen fingerprint (line seqnos + image cells + cursor).
        // Skips lines_to_escapes / image encode when the pane is quiescent.
        let mut last_screen: HashMap<PaneId, u64> = HashMap::new();
        // Encoded Kitty/iTerm payloads by content hash — reused across polls
        // so agent TUIs do not re-base64 the same image every 30 ms (Win pipes).
        let mut image_b64_cache: HashMap<[u8; 32], (String, String)> = HashMap::new();
        // Desired lines-above-live from the last scroll op; consumed on the
        // next screen fetch to (re)pin `anchors`.
        let mut pending_scroll: HashMap<PaneId, usize> = HashMap::new();
        // Pinned top stable row while the user is scrolled back. Keeps the
        // same history lines on screen when the live pane dumps new frames
        // into scrollback (fullscreen TUIs like Claude Code).
        let mut anchors: HashMap<PaneId, StableRowIndex> = HashMap::new();
        let mut last_list: Option<u64> = None;
        let mut list_due = std::time::Instant::now();
        let mut echo = EchoMeter::default();
        // pane -> (host tab, panes in that tab), from the last list.
        let mut tab_of: HashMap<PaneId, (mux::tab::TabId, usize)> = HashMap::new();

        let (opened_tx, opened_rx) = smol::channel::unbounded::<()>();
        // Patch 0220: when the last full sweep of the visible panes ran.
        let mut last_sweep: Option<std::time::Instant> = None;

        'main: loop {
            let poll = if echo.pending.is_empty() { POLL } else { POLL_ECHO };
            let mut next = smol::future::or(async { Some(rx.recv().await.ok().flatten()) }, async {
                smol::Timer::after(poll).await;
                None
            })
            .await;

            // Patch 0220: every line already waiting is handled before the
            // next screen read, so a burst of keys does not wait one sweep
            // per key.
            loop {
                match next {
                    // stdin closed
                    Some(None) => {
                        echo.expire();
                        echo.report_now();
                        return Ok(());
                    }
                    Some(Some((received, line))) => {
                        let line = line.trim();
                        if line.is_empty() {
                            continue 'main;
                        }
                        match serde_json::from_str::<Request>(line) {
                            Err(err) => emit_error(&format!("bad request: {err}")),
                            Ok(Request::List) => {
                                last_list = None;
                                list_due = std::time::Instant::now();
                                for (pane_id, (reason, detail)) in &waiting {
                                    emit(&Event::Agent {
                                        pane_id: *pane_id,
                                        waiting: true,
                                        reason,
                                        detail,
                                    });
                                }
                            }
                            Ok(Request::Watch {
                                pane_id,
                                pane_ids,
                                background_ids,
                            }) => {
                                watched = pane_ids.into_iter().chain(pane_id).collect();
                                background = background_ids
                                    .into_iter()
                                    .filter(|id| watched.contains(id))
                                    .collect();
                                // Force a fresh screen for every watched pane.
                                last_screen.clear();
                                image_b64_cache.clear();
                                // Patch 0204: ask the host for render changes once,
                                // so the mouse state of an idle pane arrives too.
                                for &id in &watched {
                                    let _busy =
                                        busy::async_section(Op::GetPaneRenderChanges, Some(id), 0);
                                    let _ = client
                                        .get_pane_render_changes(codec::GetPaneRenderChanges { pane_id: id })
                                        .await;
                                }
                            }
                            Ok(Request::Shells) => {
                                let shells: Vec<ShellInfo> = wtinator::shells::default_shells()
                                    .into_iter()
                                    .map(|s| ShellInfo {
                                        id: s.id,
                                        label: s.label,
                                    })
                                    .collect();
                                emit(&Event::Shells { shells: &shells });
                            }
                            Ok(Request::SpawnTool {
                                kind,
                                id,
                                window_id,
                                request_id,
                            }) => {
                                // Patch 0217: opening may take many seconds; the
                                // keys of the other panes do not wait for it.
                                let client = client.clone();
                                let opened = opened_tx.clone();
                                executor
                                    .spawn(async move {
                                        let result = {
                                            let _busy = busy::async_section(Op::Spawn, None, 0);
                                            spawn_tool(&client, &kind, &id, window_id).await
                                        };
                                        report_spawn(
                                            &format!("spawn_tool {kind}"),
                                            &request_id.unwrap_or_default(),
                                            result,
                                        );
                                        let _ = opened.try_send(());
                                    })
                                    .detach();
                            }
                            Ok(Request::Spawn {
                                shell_id,
                                window_id,
                                cwd,
                                distro,
                                request_id,
                            }) => {
                                let client = client.clone();
                                let opened = opened_tx.clone();
                                executor
                                    .spawn(async move {
                                        let result = {
                                            let _busy = busy::async_section(Op::Spawn, None, 0);
                                            spawn_shell(&client, &shell_id, window_id, cwd, distro)
                                                .await
                                        };
                                        report_spawn(
                                            &format!("spawn {shell_id}"),
                                            &request_id.unwrap_or_default(),
                                            result,
                                        );
                                        let _ = opened.try_send(());
                                    })
                                    .detach();
                            }
                            Ok(Request::Separate { pane_id }) => {
                                match tab_of.get(&pane_id) {
                                    None => emit_error(&format!("separate: unknown pane {pane_id}")),
                                    Some((_, 1)) => emit_error(&format!(
                                        "separate: pane {pane_id} is already alone in its Beth Studio tab"
                                    )),
                                    Some(_) => {
                                        let _busy =
                                            busy::async_section(Op::BridgeMove, Some(pane_id), 0);
                                        let window_id = super::list::collect_items(&client)
                                            .await
                                            .ok()
                                            .and_then(|items| {
                                                items
                                                    .into_iter()
                                                    .find(|i| i.pane_id == pane_id)
                                                    .map(|i| i.window_id)
                                            });
                                        match client
                                            .move_pane_to_new_tab(codec::MovePaneToNewTab {
                                                pane_id,
                                                window_id,
                                                workspace_for_new_window: None,
                                            })
                                            .await
                                        {
                                            Ok(r) => emit(&Event::Separated {
                                                pane_id,
                                                tab_id: r.tab_id,
                                                window_id: r.window_id,
                                            }),
                                            Err(err) => emit_error(&format!(
                                                "separate pane {pane_id}: {err:#}"
                                            )),
                                        }
                                        last_list = None;
                                        list_due = std::time::Instant::now();
                                    }
                                }
                            }
                            Ok(Request::Mouse {
                                pane_id,
                                kind,
                                button,
                                x,
                                y,
                                shift,
                                ctrl,
                                alt,
                            }) => {
                                // Scrolled back, the cells shown are history, not
                                // the program's screen: drop the event.
                                let scrolled = anchors.contains_key(&pane_id)
                                    || pending_scroll.contains_key(&pane_id);
                                match mouse_event_of(&kind, &button, x, y, shift, ctrl, alt) {
                                    Ok(_) if scrolled => {}
                                    Ok(event) => {
                                        let _busy = busy::async_section(
                                            Op::SendMouseEvent,
                                            Some(pane_id),
                                            0,
                                        );
                                        if let Err(err) = client
                                            .mouse_event(codec::SendMouseEvent { pane_id, event })
                                            .await
                                        {
                                            emit_error(&format!("mouse to pane {pane_id}: {err:#}"));
                                        }
                                    }
                                    Err(err) => emit_error(&format!("{err:#}")),
                                }
                            }
                            Ok(Request::Kill { pane_id }) => {
                                let _busy = busy::async_section(Op::KillPane, Some(pane_id), 0);
                                if let Err(err) =
                                    client.kill_pane(codec::KillPane { pane_id }).await
                                {
                                    emit_error(&format!("kill pane {pane_id}: {err:#}"));
                                }
                                // The pane disappears from the next list; watch
                                // reports `pane_gone` (patch 0179).
                                last_list = None;
                                list_due = std::time::Instant::now();
                            }
                            Ok(Request::ClearScrollback {
                                pane_id,
                                viewport,
                                request_id,
                            }) => {
                                let request_id = request_id.unwrap_or_default();
                                let erase_mode = if viewport {
                                    config::keyassignment::ScrollbackEraseMode::ScrollbackAndViewport
                                } else {
                                    config::keyassignment::ScrollbackEraseMode::ScrollbackOnly
                                };
                                let _busy =
                                    busy::async_section(Op::EraseScrollback, Some(pane_id), 0);
                                match client
                                    .erase_scrollback(codec::EraseScrollbackRequest {
                                        pane_id,
                                        erase_mode,
                                    })
                                    .await
                                {
                                    Ok(_) => emit(&Event::Cleared {
                                        request_id: &request_id,
                                        pane_id,
                                    }),
                                    Err(err) => emit_error(&format!(
                                        "clear_scrollback pane {pane_id} (request {request_id}): {err:#}"
                                    )),
                                }
                                last_screen.remove(&pane_id);
                            }
                            Ok(Request::Resize {
                                pane_id,
                                cols,
                                rows,
                            }) => match tab_of.get(&pane_id) {
                                None => emit_error(&format!("resize: unknown pane {pane_id}")),
                                // Resizing one pane of a host split re-lays the
                                // host tree and can squeeze its neighbours (see
                                // patches 0163/0172): refuse.
                                Some((_, n)) if *n > 1 => emit_error(&format!(
                                    "resize: pane {pane_id} shares its Beth Studio tab with {} other pane(s)",
                                    n - 1
                                )),
                                Some((tab_id, _)) => {
                                    let cols = cols.clamp(10, 500);
                                    let rows = rows.clamp(4, 300);
                                    let _busy =
                                        busy::async_section(Op::Resize, Some(pane_id), 0);
                                    if let Err(err) = resize_pane(&client, pane_id, *tab_id, cols, rows).await
                                    {
                                        emit_error(&format!("resize pane {pane_id}: {err:#}"));
                                    }
                                    last_screen.remove(&pane_id);
                                }
                            },
                            Ok(Request::Scroll { pane_id, offset }) => {
                                if offset == 0 {
                                    pending_scroll.remove(&pane_id);
                                    anchors.remove(&pane_id);
                                } else {
                                    pending_scroll.insert(pane_id, offset);
                                }
                                last_screen.remove(&pane_id);
                            }
                            Ok(Request::Scrollback {
                                pane_id,
                                request_id,
                            }) => {
                                let request_id = request_id.unwrap_or_default();
                                let _busy =
                                    busy::async_section(Op::BridgeScrollback, Some(pane_id), 0);
                                match scrollback_text(&client, pane_id).await {
                                    Ok(text) => emit(&Event::Scrollback {
                                        request_id: &request_id,
                                        pane_id,
                                        text: &text,
                                    }),
                                    Err(err) => emit_error(&format!(
                                        "scrollback pane {pane_id} (request {request_id}): {err:#}"
                                    )),
                                }
                            }
                            Ok(Request::Palette {
                                pane_id,
                                background,
                                foreground,
                                cursor,
                                ansi,
                            }) => {
                                let _busy =
                                    busy::async_section(Op::SetPalette, Some(pane_id), 0);
                                if let Err(err) = apply_agent_palette(
                                    &client,
                                    pane_id,
                                    &background,
                                    &foreground,
                                    &cursor,
                                    &ansi,
                                )
                                .await
                                {
                                    emit_error(&format!("palette pane {pane_id}: {err:#}"));
                                }
                            }
                            Ok(Request::Send { pane_id, data }) => {
                                if pending_scroll.remove(&pane_id).is_some()
                                    || anchors.remove(&pane_id).is_some()
                                {
                                    last_screen.remove(&pane_id);
                                }
                                // The user answered: like focusing the pane in the GUI.
                                if waiting.remove(&pane_id).is_some() {
                                    emit(&Event::Agent {
                                        pane_id,
                                        waiting: false,
                                        reason: "input",
                                        detail: "",
                                    });
                                }
                                if watched.contains(&pane_id) {
                                    echo.key_sent(pane_id);
                                    bridge_trace::key_sent(pane_id, received);
                                }
                                let busy =
                                    busy::async_section(Op::WriteToPane, Some(pane_id), data.len());
                                if let Err(err) = host_deadline(
                                    "send",
                                    client.write_to_pane(codec::WriteToPane {
                                        pane_id,
                                        data: data.into_bytes(),
                                    }),
                                )
                                .await?
                                {
                                    emit_error(&format!("send to pane {pane_id}: {err:#}"));
                                }
                                drop(busy);
                                bridge_trace::key_answered(pane_id);
                            }
                            Ok(Request::Paste { pane_id, data }) => {
                                if pending_scroll.remove(&pane_id).is_some()
                                    || anchors.remove(&pane_id).is_some()
                                {
                                    last_screen.remove(&pane_id);
                                }
                                let _busy =
                                    busy::async_section(Op::SendPaste, Some(pane_id), data.len());
                                if let Err(err) =
                                    client.send_paste(codec::SendPaste { pane_id, data }).await
                                {
                                    emit_error(&format!("paste to pane {pane_id}: {err:#}"));
                                }
                            }
                        }
                    }
                    // poll tick
                    None => {}
                }
                match rx.try_recv() {
                    Ok(more) => next = Some(more),
                    Err(_) => break,
                }
            }

            // Patch 0217: a terminal was opened (or not): show it right away.
            while opened_rx.try_recv().is_ok() {
                last_list = None;
                list_due = std::time::Instant::now();
            }

            while let Ok((pane_id, text)) = clipboard_channel().1.try_recv() {
                emit(&Event::Clipboard {
                    pane_id,
                    text: &text,
                });
            }

            while let Ok((pane_id, alert)) = alerts.try_recv() {
                let Some((is_waiting, reason, detail)) = waiting_from_alert(&alert) else {
                    continue;
                };
                let changed = if is_waiting {
                    waiting.insert(pane_id, (reason, detail.clone())).is_none()
                        || reason == "toast"
                } else {
                    waiting.remove(&pane_id).is_some()
                };
                if changed {
                    emit(&Event::Agent {
                        pane_id,
                        waiting: is_waiting,
                        reason,
                        detail: &detail,
                    });
                }
            }

            if std::time::Instant::now() >= list_due {
                list_due = std::time::Instant::now() + LIST_EVERY;
                let busy = busy::async_section(Op::ListPanes, None, 0);
                let listed = host_deadline("list", super::list::collect_items(&client)).await?;
                drop(busy);
                match listed {
                    Ok(items) => {
                        echo.titles = items
                            .iter()
                            .map(|i| (i.pane_id, i.title.clone()))
                            .collect();
                        let mut per_tab: HashMap<mux::tab::TabId, usize> = HashMap::new();
                        for i in &items {
                            *per_tab.entry(i.tab_id).or_default() += 1;
                        }
                        tab_of = items
                            .iter()
                            .map(|i| (i.pane_id, (i.tab_id, per_tab[&i.tab_id])))
                            .collect();
                        // Patch 0181: a bell/toast only says "look here"; Claude
                        // rings when a turn ends even while its background
                        // agents keep working. When the title shows the agent
                        // is working again (spinner glyph), clear that wait.
                        // User-var waits (`claude_status=...`) are left alone:
                        // the hook sets them back explicitly.
                        for i in &items {
                            let working = i
                                .title
                                .trim_start()
                                .starts_with(['◐', '◑', '◒', '◓']);
                            let soft = matches!(
                                waiting.get(&i.pane_id),
                                Some((reason, _)) if *reason == "bell" || *reason == "toast"
                            );
                            if working && soft {
                                waiting.remove(&i.pane_id);
                                emit(&Event::Agent {
                                    pane_id: i.pane_id,
                                    waiting: false,
                                    reason: "working",
                                    detail: "",
                                });
                            }
                        }
                        let json = serde_json::to_string(&items).unwrap_or_default();
                        let h = hash_of(&json);
                        if last_list != Some(h) {
                            last_list = Some(h);
                            emit(&Event::List { panes: &items });
                        }
                    }
                    Err(err) => {
                        // The mux connection is gone (host restarted, socket
                        // closed): exit non-zero so the front end respawns us.
                        emit_error(&format!("list: {err:#}"));
                        anyhow::bail!("lost the mux connection: {err:#}");
                    }
                }
            }

            let mut gone: Vec<PaneId> = Vec::new();
            let bg_pick = if !background.is_empty() && std::time::Instant::now() >= bg_due {
                bg_due = std::time::Instant::now() + BG_STEP;
                let next = next_background(&background, bg_cursor);
                bg_cursor = next;
                next
            } else {
                None
            };
            // Patch 0220: a full sweep of the visible panes at most every POLL.
            // In between (the loop wakes every POLL_ECHO while a key waits for
            // its echo, and on every request line) only the panes that need it
            // now: a key without its echo yet, or a screen to re-send (watch,
            // scroll, resize). Typing in one pane no longer reads every busy
            // pane on the screen after each key.
            let now = std::time::Instant::now();
            let full = last_sweep.map_or(true, |at| now.duration_since(at) >= POLL);
            if full {
                last_sweep = Some(now);
            }
            let targets = sweep_targets(&watched, &background, full, bg_pick, |id| {
                echo.pending.contains_key(&id)
                    || !last_screen.contains_key(&id)
                    || pending_scroll.contains_key(&id)
            });
            for pane_id in targets {
                let want = pending_scroll.remove(&pane_id);
                let pin = anchors.get(&pane_id).copied();
                let prior_fp = last_screen.get(&pane_id).copied();
                let rpc_start = std::time::Instant::now();
                let busy = busy::async_section(Op::BridgeScreen, Some(pane_id), 0);
                let result =
                    host_deadline(
                        "screen",
                        screen_of(&client, pane_id, want, pin, prior_fp, &mut image_b64_cache),
                    )
                    .await?;
                drop(busy);
                echo.rpc_max_ms = echo
                    .rpc_max_ms
                    .max(rpc_start.elapsed().as_millis() as u32);
                match result {
                    Ok((fp, maybe)) => {
                        last_screen.insert(pane_id, fp);
                        bridge_trace::screen_read(pane_id, maybe.is_some());
                        let Some(screen) = maybe else {
                            // Fingerprint match: pane quiescent — keep anchors.
                            continue;
                        };
                        if screen.offset == 0 {
                            anchors.remove(&pane_id);
                        } else {
                            anchors.insert(pane_id, screen.top);
                        }
                        echo.screen_changed(pane_id);
                        emit(&Event::Screen {
                            pane_id,
                            cols: screen.cols,
                            rows: screen.rows,
                            cursor_x: screen.cursor_x,
                            cursor_y: screen.cursor_y,
                            cursor_visible: screen.cursor_visible,
                            offset: screen.offset,
                            scrollback: screen.scrollback,
                            mouse: screen.mouse,
                            text: &screen.text,
                            images: &screen.images,
                        });
                    }
                    Err(err) => {
                        // A closed pane is not an error (patch 0179): the
                        // host answers "no such pane"; stop watching it.
                        if format!("{err:#}").contains("no such pane") {
                            gone.push(pane_id);
                        } else if last_screen.insert(pane_id, 0) != Some(0) {
                            // Report once per failure streak.
                            emit_error(&format!("screen of pane {pane_id}: {err:#}"));
                        }
                    }
                }
            }
            for pane_id in gone {
                watched.remove(&pane_id);
                background.remove(&pane_id);
                last_screen.remove(&pane_id);
                pending_scroll.remove(&pane_id);
                anchors.remove(&pane_id);
                echo.pending.remove(&pane_id);
                bridge_trace::pane_gone(pane_id);
                emit(&Event::PaneGone { pane_id });
                // Refresh the list now so the front end drops it too.
                last_list = None;
                list_due = std::time::Instant::now();
            }
            echo.expire();
            echo.report_if_due();
        }
    }
}

/// Patch 0220: no answer from the host for this long ends the bridge (exit
/// code 1); the Studio starts a new one. Seen 2026-12-15: the mux client
/// thread was writing a request while the host was writing to it, both socket
/// buffers full, and neither read again: the bridge waited for a screen for
/// 6 minutes (`PEDIDO PARADO op=tela`, host `LENTO etapa=escreve_no_cliente
/// ms=365850`) and the Studio showed nothing new. A new connection ends it.
const HOST_DEADLINE: Duration = Duration::from_secs(15);

async fn host_deadline<T>(
    what: &str,
    fut: impl std::future::Future<Output = T>,
) -> anyhow::Result<T> {
    smol::future::or(async { Ok(fut.await) }, async {
        smol::Timer::after(HOST_DEADLINE).await;
        Err(anyhow::anyhow!(
            "the host did not answer {what} in {}s; restarting the bridge",
            HOST_DEADLINE.as_secs()
        ))
    })
    .await
    .map_err(|err| {
        emit_error(&format!("{err:#}"));
        err
    })
}

/// Patch 0220: the panes read in this pass. Urgent visible panes (a key
/// waiting for its echo, a screen to re-send) always, and first; the other
/// visible panes only on a full sweep; the background pick (patch 0208) on
/// its own clock.
fn sweep_targets(
    watched: &BTreeSet<PaneId>,
    background: &BTreeSet<PaneId>,
    full: bool,
    bg_pick: Option<PaneId>,
    urgent: impl Fn(PaneId) -> bool,
) -> Vec<PaneId> {
    let visible = || watched.iter().copied().filter(|id| !background.contains(id));
    let mut out: Vec<PaneId> = visible().filter(|id| urgent(*id)).collect();
    if full {
        out.extend(visible().filter(|id| !urgent(*id)));
    }
    out.extend(bg_pick);
    out
}

/// Patch 0208: the background pane after `cursor`, wrapping around.
fn next_background(background: &BTreeSet<PaneId>, cursor: Option<PaneId>) -> Option<PaneId> {
    use std::ops::Bound::{Excluded, Unbounded};
    match cursor {
        Some(c) => background
            .range((Excluded(c), Unbounded))
            .next()
            .or_else(|| background.iter().next())
            .copied(),
        None => background.iter().next().copied(),
    }
}

#[cfg(test)]
mod background_poll_tests {
    use super::*;

    #[test]
    fn typed_pane_first_and_alone_between_sweeps() {
        let watched: BTreeSet<PaneId> = [1, 2, 3, 4, 9].iter().copied().collect();
        let background: BTreeSet<PaneId> = [9].iter().copied().collect();
        let typed = |id: PaneId| id == 3;
        assert_eq!(sweep_targets(&watched, &background, false, None, typed), vec![3]);
        assert_eq!(
            sweep_targets(&watched, &background, true, Some(9), typed),
            vec![3, 1, 2, 4, 9]
        );
        assert_eq!(
            sweep_targets(&watched, &background, false, Some(9), |_| false),
            vec![9]
        );
    }

    #[test]
    fn round_robin_wraps_and_survives_removed_cursor() {
        let bg: BTreeSet<PaneId> = [3, 7, 9].iter().copied().collect();
        assert_eq!(next_background(&bg, None), Some(3));
        assert_eq!(next_background(&bg, Some(3)), Some(7));
        assert_eq!(next_background(&bg, Some(9)), Some(3));
        // cursor pane left the set: continue after where it was
        assert_eq!(next_background(&bg, Some(5)), Some(7));
        assert_eq!(next_background(&BTreeSet::new(), Some(5)), None);
    }

    #[test]
    fn watch_without_background_ids_still_parses() {
        let r: Request = serde_json::from_str(r#"{"op":"watch","pane_ids":[1,2]}"#).unwrap();
        match r {
            Request::Watch { background_ids, pane_ids, .. } => {
                assert!(background_ids.is_empty());
                assert_eq!(pane_ids, vec![1, 2]);
            }
            _ => panic!("not watch"),
        }
    }

    #[test]
    fn clear_scrollback_parses() {
        let r: Request =
            serde_json::from_str(r#"{"op":"clear_scrollback","pane_id":3,"viewport":true,"request_id":"c1"}"#)
                .unwrap();
        match r {
            Request::ClearScrollback { pane_id, viewport, request_id } => {
                assert_eq!(pane_id, 3);
                assert!(viewport);
                assert_eq!(request_id.as_deref(), Some("c1"));
            }
            _ => panic!("not clear_scrollback"),
        }
        let r: Request = serde_json::from_str(r#"{"op":"clear_scrollback","pane_id":4}"#).unwrap();
        assert!(matches!(r, Request::ClearScrollback { viewport: false, request_id: None, .. }));
    }
}

/// Resize a host pane that is alone in its tab (patch 0178). Pixel sizes
/// keep the pane's current cell size.
async fn resize_pane(
    client: &Client,
    pane_id: PaneId,
    tab_id: mux::tab::TabId,
    cols: usize,
    rows: usize,
) -> anyhow::Result<()> {
    let dims = client
        .get_dimensions(codec::GetPaneRenderableDimensions { pane_id })
        .await?
        .dimensions;
    let cell_w = dims.pixel_width.checked_div(dims.cols).unwrap_or(8).max(1);
    let cell_h = dims
        .pixel_height
        .checked_div(dims.viewport_rows)
        .unwrap_or(16)
        .max(1);
    client
        .resize(codec::Resize {
            containing_tab_id: tab_id,
            pane_id,
            size: wezterm_term::TerminalSize {
                cols,
                rows,
                pixel_width: cols * cell_w,
                pixel_height: rows * cell_h,
                dpi: dims.dpi,
            },
        })
        .await?;
    Ok(())
}

/// Start one of the GUI's shells in the host (patch 0176).
/// Patch 0184: the fixed flag for each tool kind; anything else is refused.
fn tool_flag(kind: &str) -> Option<&'static str> {
    match kind {
        "ssh" => Some("--ssh"),
        "serial" => Some("--serial"),
        _ => None,
    }
}

/// A saved-profile id: exactly 16 lowercase hex digits.
fn valid_tool_id(id: &str) -> bool {
    id.len() == 16 && id.bytes().all(|b| b.is_ascii_digit() || (b'a'..=b'f').contains(&b))
}

/// Workspace for SSH/serial panes. The GUI only opens a window for mux
/// windows in its active workspace (`default`). Beth Studio lists every
/// pane, so the session still shows there. The tray icon belongs to the
/// GUI process and is not involved.
const STUDIO_WORKSPACE: &str = "beth-studio";

/// Start `bethstudio-tool.exe --ssh|--serial <id>` (next to this exe) as a
/// new terminal in the host. The command line is built here from a fixed
/// table; the client only chooses the kind and a validated profile id.
///
/// `window_id` is ignored (patch 0190): a Studio split used to pass the
/// source pane's window, which is a visible GUI window, so the SSH tab
/// appeared there too.
async fn spawn_tool(
    client: &Client,
    kind: &str,
    id: &str,
    _window_id: Option<mux::window::WindowId>,
) -> anyhow::Result<codec::SpawnResponse> {
    let flag = tool_flag(kind).ok_or_else(|| anyhow::anyhow!("unknown tool kind {kind:?}"))?;
    anyhow::ensure!(valid_tool_id(id), "invalid profile id");
    let dir = std::env::current_exe()?
        .parent()
        .ok_or_else(|| anyhow::anyhow!("exe has no parent dir"))?
        .to_path_buf();
    let tool = dir.join("bethstudio-tool.exe");
    anyhow::ensure!(
        tool.is_file(),
        "bethstudio-tool.exe não encontrado em {}",
        dir.display()
    );
    let config = config::configuration();
    client
        .spawn_v2(codec::SpawnV2 {
            domain: config::keyassignment::SpawnTabDomain::DefaultDomain,
            window_id: None,
            command: Some(portable_pty::cmdbuilder::CommandBuilder::from_argv(vec![
                tool.into_os_string(),
                flag.into(),
                id.into(),
            ])),
            command_dir: None,
            size: config.initial_size(0, None),
            workspace: STUDIO_WORKSPACE.to_string(),
        })
        .await
}

#[cfg(test)]
mod tool_tests {
    use super::{tool_flag, valid_tool_id};

    #[test]
    fn only_known_kinds_and_hex_ids() {
        assert_eq!(tool_flag("ssh"), Some("--ssh"));
        assert_eq!(tool_flag("serial"), Some("--serial"));
        assert_eq!(tool_flag("cmd"), None);
        assert!(valid_tool_id("0123456789abcdef"));
        assert!(!valid_tool_id("0123456789ABCDEF"));
        assert!(!valid_tool_id("0123456789abcde"));
        assert!(!valid_tool_id("../../x&calc.exe"));
    }
}

/// Patch 0197 + 0207: how a shell is started for the Studio.
///
/// For `wsl.exe` shells a Linux folder (`/home/x`, `/mnt/d/y`, `~`) becomes
/// `--cd <folder>` and is NOT used as the Windows working directory (that
/// directory does not exist, the host dropped it, and the terminal opened in
/// the wrong place), and a requested distro becomes `-d <distro>`.
///
/// For Apple `container exec|run` a Linux folder becomes `--workdir`.
/// Any other shell keeps its argv and gets `cwd` as the working directory.
fn container_or_wsl_spawn_args(
    args: &[String],
    distro: Option<&str>,
    cwd: Option<&str>,
) -> anyhow::Result<(Vec<String>, Option<String>)> {
    let cwd = cwd.filter(|c| !c.is_empty());
    if is_apple_container_argv(args) {
        return apple_container_spawn_args(args, cwd);
    }
    wsl_spawn_args(args, distro, cwd)
}

fn is_apple_container_argv(args: &[String]) -> bool {
    args.first()
        .map(|a| {
            let a = a.replace('\\', "/").to_ascii_lowercase();
            a == "container" || a.ends_with("/container")
        })
        .unwrap_or(false)
        && args
            .get(1)
            .map(|a| a == "exec" || a == "run")
            .unwrap_or(false)
}

fn apple_container_spawn_args(
    args: &[String],
    cwd: Option<&str>,
) -> anyhow::Result<(Vec<String>, Option<String>)> {
    let linux_cwd = cwd.filter(|c| c.starts_with('/') || *c == "~");
    if linux_cwd.is_none() {
        return Ok((args.to_vec(), cwd.map(String::from)));
    }
    let cwd = linux_cwd.unwrap();
    // Drop a previous --workdir / -w and inject ours after exec|run flags.
    let mut out = Vec::with_capacity(args.len() + 2);
    let mut it = args.iter();
    out.push(it.next().cloned().unwrap_or_default()); // container
    out.push(it.next().cloned().unwrap_or_default()); // exec|run
    while let Some(a) = it.next() {
        if a == "--workdir" || a == "-w" || a == "--cwd" {
            it.next();
            continue;
        }
        out.push(a.clone());
    }
    // Insert after the subcommand (and keep -it/--rm before workdir).
    let mut insert_at = 2;
    while insert_at < out.len() && out[insert_at].starts_with('-') {
        insert_at += 1;
    }
    out.insert(insert_at, "--workdir".into());
    out.insert(insert_at + 1, cwd.to_string());
    Ok((out, None))
}

fn wsl_spawn_args(
    args: &[String],
    distro: Option<&str>,
    cwd: Option<&str>,
) -> anyhow::Result<(Vec<String>, Option<String>)> {
    let cwd = cwd.filter(|c| !c.is_empty());
    let is_wsl = args
        .first()
        .map(|a| {
            let a = a.replace('\\', "/").to_ascii_lowercase();
            a == "wsl.exe" || a == "wsl" || a.ends_with("/wsl.exe")
        })
        .unwrap_or(false);
    if !is_wsl {
        return Ok((args.to_vec(), cwd.map(String::from)));
    }
    let distro = distro.filter(|d| !d.is_empty());
    if let Some(d) = distro {
        let ok = d.len() <= 64
            && d.chars()
                .all(|c| c.is_ascii_alphanumeric() || c == '.' || c == '_' || c == '-');
        anyhow::ensure!(ok, "invalid WSL distro name {d:?}");
    }
    let linux_cwd = cwd.filter(|c| c.starts_with('/') || *c == "~");
    let mut out = vec![args[0].clone()];
    let mut rest = args[1..].iter();
    while let Some(a) = rest.next() {
        let drop_value = (distro.is_some() && (a == "-d" || a == "--distribution"))
            || (linux_cwd.is_some() && a == "--cd");
        if drop_value {
            rest.next(); // the value that followed
            continue;
        }
        out.push(a.clone());
    }
    let mut head = Vec::new();
    if let Some(d) = distro {
        head.push("-d".to_string());
        head.push(d.to_string());
    }
    if let Some(c) = linux_cwd {
        head.push("--cd".to_string());
        head.push(c.to_string());
    }
    out.splice(1..1, head);
    let command_dir = if linux_cwd.is_some() {
        None
    } else {
        cwd.map(String::from)
    };
    Ok((out, command_dir))
}

#[cfg(test)]
mod wsl_spawn_tests {
    use super::{apple_container_spawn_args, container_or_wsl_spawn_args, wsl_spawn_args};

    fn v(a: &[&str]) -> Vec<String> {
        a.iter().map(|s| s.to_string()).collect()
    }

    #[test]
    fn other_shells_keep_argv_and_use_cwd_as_directory() {
        let (a, d) = wsl_spawn_args(&v(&["pwsh.exe", "-NoLogo"]), Some("Debian"), Some("C:\\work")).unwrap();
        assert_eq!(a, v(&["pwsh.exe", "-NoLogo"]));
        assert_eq!(d.as_deref(), Some("C:\\work"));
    }

    #[test]
    fn apple_container_linux_cwd_becomes_workdir() {
        let (a, d) = apple_container_spawn_args(
            &v(&["/usr/local/bin/container", "exec", "-it", "web", "/bin/sh"]),
            Some("/content"),
        )
        .unwrap();
        assert_eq!(
            a,
            v(&[
                "/usr/local/bin/container",
                "exec",
                "-it",
                "--workdir",
                "/content",
                "web",
                "/bin/sh"
            ])
        );
        assert!(d.is_none());
        let (a2, d2) = container_or_wsl_spawn_args(
            &v(&["container", "run", "--rm", "-it", "ubuntu:latest", "/bin/sh"]),
            None,
            Some("/home/u"),
        )
        .unwrap();
        assert_eq!(
            a2,
            v(&[
                "container",
                "run",
                "--rm",
                "-it",
                "--workdir",
                "/home/u",
                "ubuntu:latest",
                "/bin/sh"
            ])
        );
        assert!(d2.is_none());
    }

    #[test]
    fn wsl_linux_folder_becomes_cd_and_no_windows_directory() {
        let (a, d) = wsl_spawn_args(&v(&["wsl.exe"]), None, Some("/home/dev/proj")).unwrap();
        assert_eq!(a, v(&["wsl.exe", "--cd", "/home/dev/proj"]));
        assert_eq!(d, None);
    }

    #[test]
    fn wsl_distro_and_folder() {
        let (a, d) = wsl_spawn_args(&v(&["wsl.exe"]), Some("Debian"), Some("/mnt/data")).unwrap();
        assert_eq!(a, v(&["wsl.exe", "-d", "Debian", "--cd", "/mnt/data"]));
        assert_eq!(d, None);
    }

    #[test]
    fn requested_distro_replaces_the_one_in_argv() {
        let (a, _) = wsl_spawn_args(&v(&["wsl.exe", "-d", "Ubuntu"]), Some("Debian"), None).unwrap();
        assert_eq!(a, v(&["wsl.exe", "-d", "Debian"]));
        let (a, _) = wsl_spawn_args(&v(&["wsl.exe", "-d", "Ubuntu"]), None, Some("/x")).unwrap();
        assert_eq!(a, v(&["wsl.exe", "--cd", "/x", "-d", "Ubuntu"]));
    }

    #[test]
    fn existing_cd_is_replaced() {
        let (a, _) = wsl_spawn_args(&v(&["wsl.exe", "--cd", "/old"]), None, Some("/new")).unwrap();
        assert_eq!(a, v(&["wsl.exe", "--cd", "/new"]));
    }

    #[test]
    fn home_tilde_is_a_linux_folder() {
        let (a, d) = wsl_spawn_args(&v(&["wsl.exe"]), None, Some("~")).unwrap();
        assert_eq!(a, v(&["wsl.exe", "--cd", "~"]));
        assert_eq!(d, None);
    }

    #[test]
    fn windows_folder_with_wsl_stays_a_directory() {
        let (a, d) = wsl_spawn_args(&v(&["wsl.exe"]), None, Some("C:\\Users\\dev")).unwrap();
        assert_eq!(a, v(&["wsl.exe"]));
        assert_eq!(d.as_deref(), Some("C:\\Users\\dev"));
    }

    #[test]
    fn empty_cwd_is_nothing() {
        let (a, d) = wsl_spawn_args(&v(&["wsl.exe"]), None, Some("")).unwrap();
        assert_eq!(a, v(&["wsl.exe"]));
        assert_eq!(d, None);
    }

    #[test]
    fn invalid_distro_is_rejected() {
        assert!(wsl_spawn_args(&v(&["wsl.exe"]), Some("a b; calc"), None).is_err());
        assert!(wsl_spawn_args(&v(&["wsl.exe"]), Some("../x"), None).is_err());
        assert!(wsl_spawn_args(&v(&["wsl.exe"]), Some(&"a".repeat(65)), None).is_err());
    }
}

async fn spawn_shell(
    client: &Client,
    shell_id: &str,
    window_id: Option<mux::window::WindowId>,
    cwd: Option<String>,
    distro: Option<String>,
) -> anyhow::Result<codec::SpawnResponse> {
    let shell = wtinator::shells::default_shells()
        .into_iter()
        .find(|s| s.id == shell_id)
        .ok_or_else(|| anyhow::anyhow!("unknown shell id {shell_id:?}"))?;
    let (argv, command_dir) = container_or_wsl_spawn_args(&shell.args, distro.as_deref(), cwd.as_deref())?;
    let config = config::configuration();
    let workspace = config
        .default_workspace
        .as_deref()
        .unwrap_or(mux::DEFAULT_WORKSPACE)
        .to_string();
    client
        .spawn_v2(codec::SpawnV2 {
            domain: config::keyassignment::SpawnTabDomain::DefaultDomain,
            window_id,
            command: Some(portable_pty::cmdbuilder::CommandBuilder::from_argv(
                argv.iter().map(Into::into).collect(),
            )),
            command_dir,
            size: config.initial_size(0, None),
            workspace,
        })
        .await
}

fn slice_is_empty<T>(s: &&[T]) -> bool {
    s.is_empty()
}

/// One image placement in the viewport (Kitty / iTerm2), for the web UI.
/// Same path on macOS (PTY) and Windows (ConPTY): the mux already parses
/// the protocols; we only forward placements to the Studio page.
#[derive(Clone, Serialize)]
struct ScreenImage {
    /// Column of the top-left cell (0-based, in the viewport).
    col: usize,
    /// Row of the top-left cell (0-based, in the viewport).
    row: usize,
    /// Width in cells.
    cols: usize,
    /// Height in cells.
    rows: usize,
    z: i32,
    mime: String,
    /// Base64 of the encoded image bytes (png/jpeg/gif/…).
    data: String,
    /// Hex of content hash — stable key for the web overlay (no re-decode).
    #[serde(skip_serializing_if = "String::is_empty")]
    hash: String,
    /// Content hash — for change detection without hashing the payload.
    #[serde(skip)]
    content_hash: [u8; 32],
}

impl Hash for ScreenImage {
    fn hash<H: Hasher>(&self, state: &mut H) {
        self.col.hash(state);
        self.row.hash(state);
        self.cols.hash(state);
        self.rows.hash(state);
        self.z.hash(state);
        self.mime.hash(state);
        self.content_hash.hash(state);
    }
}

#[derive(Hash)]
struct Screen {
    cols: usize,
    rows: usize,
    cursor_x: usize,
    cursor_y: i64,
    cursor_visible: bool,
    offset: usize,
    scrollback: usize,
    /// Absolute top row shown (for pinning scrollback while scrolled).
    top: StableRowIndex,
    /// Patch 0204: the program grabbed the mouse.
    mouse: bool,
    text: String,
    images: Vec<ScreenImage>,
}

/// Cap how many inline images we ship per screen (agents can spam).
/// Kept modest so the JSON line stays safe on Windows named pipes too.
const SCREEN_IMAGES_MAX: usize = 8;
/// Cap decoded payload per image (bytes before base64).
const SCREEN_IMAGE_MAX_BYTES: usize = 900_000;
/// Max cached encoded images across panes (evict all when exceeded).
const IMAGE_B64_CACHE_MAX: usize = 24;

fn hex_hash(h: &[u8; 32]) -> String {
    const HEX: &[u8; 16] = b"0123456789abcdef";
    let mut out = String::with_capacity(64);
    for b in h {
        out.push(HEX[(b >> 4) as usize] as char);
        out.push(HEX[(b & 0xf) as usize] as char);
    }
    out
}

fn sniff_image_mime(bytes: &[u8]) -> &'static str {
    if bytes.starts_with(&[0x89, b'P', b'N', b'G']) {
        "image/png"
    } else if bytes.starts_with(&[0xFF, 0xD8, 0xFF]) {
        "image/jpeg"
    } else if bytes.starts_with(b"GIF8") {
        "image/gif"
    } else if bytes.len() > 12 && &bytes[0..4] == b"RIFF" && &bytes[8..12] == b"WEBP" {
        "image/webp"
    } else {
        "image/png"
    }
}

/// Returns (mime, bytes, content_hash). Works for both Unix PTY and Windows ConPTY
/// image cells the host already decoded.
fn image_bytes(data: &termwiz::image::ImageData) -> Option<(String, Vec<u8>, [u8; 32])> {
    use termwiz::image::ImageDataType;
    let hash = data.hash();
    let guard = data.data();
    match &*guard {
        ImageDataType::EncodedFile(bytes) => {
            if bytes.len() > SCREEN_IMAGE_MAX_BYTES {
                return None;
            }
            Some((sniff_image_mime(bytes).to_string(), bytes.clone(), hash))
        }
        ImageDataType::EncodedLease(lease) => {
            let bytes = lease.get_data().ok()?;
            if bytes.len() > SCREEN_IMAGE_MAX_BYTES {
                return None;
            }
            Some((sniff_image_mime(&bytes).to_string(), bytes, hash))
        }
        ImageDataType::Rgba8 {
            data: rgba,
            width,
            height,
            ..
        } => {
            if (*width as usize) * (*height as usize) * 4 > SCREEN_IMAGE_MAX_BYTES {
                return None;
            }
            let mut png = Vec::new();
            let enc = image::codecs::png::PngEncoder::new(&mut png);
            use image::ImageEncoder;
            enc.write_image(
                rgba,
                *width,
                *height,
                image::ExtendedColorType::Rgba8,
            )
            .ok()?;
            Some(("image/png".to_string(), png, hash))
        }
        ImageDataType::AnimRgba8 { frames, width, height, .. } => {
            // First frame only (animation would need gif/apng) — same on Win/Mac.
            let rgba = frames.first()?;
            if (*width as usize) * (*height as usize) * 4 > SCREEN_IMAGE_MAX_BYTES {
                return None;
            }
            let mut png = Vec::new();
            let enc = image::codecs::png::PngEncoder::new(&mut png);
            use image::ImageEncoder;
            enc.write_image(
                rgba,
                *width,
                *height,
                image::ExtendedColorType::Rgba8,
            )
            .ok()?;
            Some(("image/png".to_string(), png, hash))
        }
    }
}

fn hash_of<T: Hash + ?Sized>(v: &T) -> u64 {
    let mut h = std::collections::hash_map::DefaultHasher::new();
    v.hash(&mut h);
    h.finish()
}

/// `want_offset`: fresh scroll request (lines above live). `pin`: previously
/// pinned top row. Prefer pin so new scrollback does not slide the view.
///
/// Returns `(fingerprint, Some(screen))` when the pane changed, or
/// `(fingerprint, None)` when the cheap fingerprint matches `prior_fp`
/// (skip escape conversion and image encode — same on Win ConPTY / Mac PTY).
async fn screen_of(
    client: &Client,
    pane_id: PaneId,
    want_offset: Option<usize>,
    pin: Option<StableRowIndex>,
    prior_fp: Option<u64>,
    image_cache: &mut HashMap<[u8; 32], (String, String)>,
) -> anyhow::Result<(u64, Option<Screen>)> {
    let info = client
        .get_dimensions(codec::GetPaneRenderableDimensions { pane_id })
        .await?;
    let dims = info.dimensions;
    let rows = dims.viewport_rows;
    let scrollback = (dims.physical_top - dims.scrollback_top).max(0) as usize;
    let top = if let Some(offset) = want_offset {
        let offset = offset.min(scrollback);
        dims.physical_top - offset as StableRowIndex
    } else if let Some(a) = pin {
        a.max(dims.scrollback_top).min(dims.physical_top)
    } else {
        dims.physical_top
    };
    let offset = (dims.physical_top - top).max(0) as usize;
    let lines_msg = client
        .get_lines(codec::GetLines {
            pane_id,
            lines: vec![top..top + rows as StableRowIndex],
        })
        .await?;
    let (line_pairs, image_cells) = lines_msg.lines.extract_data();
    let cursor = info.cursor_position;
    let cursor_x = cursor.x;
    let cursor_y = (cursor.y - top) as i64;
    // Scrolled back, the cursor row may be off screen: hide it.
    let cursor_visible = offset == 0 && cursor.visibility == CursorVisibility::Visible;
    let mouse = is_mouse_grabbed(pane_id);

    // Fingerprint before lines_to_escapes / get_image_cell (hot path).
    let fp = {
        let mut h = std::collections::hash_map::DefaultHasher::new();
        dims.cols.hash(&mut h);
        rows.hash(&mut h);
        cursor_x.hash(&mut h);
        cursor_y.hash(&mut h);
        cursor_visible.hash(&mut h);
        offset.hash(&mut h);
        scrollback.hash(&mut h);
        top.hash(&mut h);
        mouse.hash(&mut h);
        for (_idx, line) in &line_pairs {
            line.current_seqno().hash(&mut h);
        }
        for im in &image_cells {
            im.line_idx.hash(&mut h);
            im.cell_idx.hash(&mut h);
            im.data_hash.hash(&mut h);
            im.z_index.hash(&mut h);
            im.image_id.hash(&mut h);
            im.placement_id.hash(&mut h);
        }
        h.finish()
    };
    if prior_fp == Some(fp) {
        return Ok((fp, None));
    }

    let lines: Vec<_> = line_pairs.into_iter().map(|(_idx, line)| line).collect();
    let mut text = lines_to_escapes(lines)?;
    // Drop the CRLF after the last row so the client does not scroll.
    if let Some(pos) = text.rfind("\r\n") {
        text.replace_range(pos..pos + 2, "");
    }

    // Group Kitty/iTerm placements → one overlay per (hash, placement).
    let mut images = Vec::new();
    if !image_cells.is_empty() {
        use std::collections::BTreeMap;
        struct Place {
            line_idx: StableRowIndex,
            cell_idx: usize,
            min_row: i64,
            max_row: i64,
            min_col: usize,
            max_col: usize,
            z: i32,
            data_hash: [u8; 32],
        }
        let mut places: BTreeMap<(u32, Option<u32>, [u8; 32]), Place> = BTreeMap::new();
        for im in &image_cells {
            let key = (
                im.image_id.unwrap_or(0),
                im.placement_id,
                im.data_hash,
            );
            let view_row = (im.line_idx - top) as i64;
            if view_row < 0 || view_row as usize >= rows {
                continue;
            }
            let e = places.entry(key).or_insert_with(|| Place {
                line_idx: im.line_idx,
                cell_idx: im.cell_idx,
                min_row: view_row,
                max_row: view_row,
                min_col: im.cell_idx,
                max_col: im.cell_idx,
                z: im.z_index,
                data_hash: im.data_hash,
            });
            e.min_row = e.min_row.min(view_row);
            e.max_row = e.max_row.max(view_row);
            e.min_col = e.min_col.min(im.cell_idx);
            e.max_col = e.max_col.max(im.cell_idx);
        }
        for (_k, p) in places.into_iter().take(SCREEN_IMAGES_MAX) {
            if !image_cache.contains_key(&p.data_hash) {
                let got = match client
                    .get_image_cell(codec::GetImageCell {
                        pane_id,
                        line_idx: p.line_idx,
                        cell_idx: p.cell_idx,
                        data_hash: p.data_hash,
                    })
                    .await
                {
                    Ok(codec::GetImageCellResponse {
                        data: Some(data), ..
                    }) => image_bytes(&data).map(|(mime, bytes, _hash)| {
                        (
                            mime,
                            base64::Engine::encode(
                                &base64::engine::general_purpose::STANDARD,
                                bytes,
                            ),
                        )
                    }),
                    _ => None,
                };
                if let Some(pair) = got {
                    if image_cache.len() >= IMAGE_B64_CACHE_MAX {
                        image_cache.clear();
                    }
                    image_cache.insert(p.data_hash, pair);
                }
            }
            if let Some((mime, b64)) = image_cache.get(&p.data_hash) {
                images.push(ScreenImage {
                    col: p.min_col,
                    row: p.min_row.max(0) as usize,
                    cols: (p.max_col - p.min_col + 1).max(1),
                    rows: ((p.max_row - p.min_row + 1).max(1)) as usize,
                    z: p.z,
                    mime: mime.clone(),
                    data: b64.clone(),
                    hash: hex_hash(&p.data_hash),
                    content_hash: p.data_hash,
                });
            }
        }
    }

    Ok((
        fp,
        Some(Screen {
            cols: dims.cols,
            rows,
            cursor_x,
            cursor_y,
            cursor_visible,
            offset,
            scrollback,
            top,
            mouse,
            text,
            images,
        }),
    ))
}

/// Cap how many physical rows we dump at once (very large scrollbacks).
const SCROLLBACK_MAX_ROWS: StableRowIndex = 100_000;

/// Full scrollback + viewport as plain text (patch 0188).
async fn scrollback_text(client: &Client, pane_id: PaneId) -> anyhow::Result<String> {
    let info = client
        .get_dimensions(codec::GetPaneRenderableDimensions { pane_id })
        .await?;
    let dims = info.dimensions;
    let end = dims.physical_top + dims.viewport_rows as StableRowIndex;
    let mut start = dims.scrollback_top;
    if end.saturating_sub(start) > SCROLLBACK_MAX_ROWS {
        start = end - SCROLLBACK_MAX_ROWS;
    }
    if start >= end {
        return Ok(String::new());
    }
    let lines = client
        .get_lines(codec::GetLines {
            pane_id,
            lines: vec![start..end],
        })
        .await?;
    let lines = lines.lines.extract_data().0;
    let mut out = String::new();
    for (i, (_idx, line)) in lines.into_iter().enumerate() {
        if i > 0 {
            out.push('\n');
        }
        out.push_str(&line.as_str());
    }
    Ok(out)
}

/// Tell the host pane the colours Beth Studio is showing so OSC 10/11
/// (and OSC 4) queries from Codex, Cursor, and similar CLIs match that
/// theme. Light themes were invisible because the host palette stayed dark.
async fn apply_agent_palette(
    client: &Client,
    pane_id: PaneId,
    background: &str,
    foreground: &str,
    cursor: &str,
    ansi: &[String],
) -> anyhow::Result<()> {
    let bg = parse_hex_color(background).ok_or_else(|| anyhow::anyhow!("background inválido"))?;
    let fg = parse_hex_color(foreground).ok_or_else(|| anyhow::anyhow!("foreground inválido"))?;
    let mut palette = wezterm_term::color::ColorPalette::default();
    palette.background = bg;
    palette.foreground = fg;
    palette.cursor_fg = bg;
    palette.cursor_bg = fg;
    palette.cursor_border = fg;
    if let Some(c) = parse_hex_color(cursor) {
        palette.cursor_bg = c;
        palette.cursor_border = c;
        palette.cursor_fg = bg;
    }
    if ansi.len() == 16 {
        for (i, hex) in ansi.iter().enumerate() {
            if let Some(c) = parse_hex_color(hex) {
                palette.colors.0[i] = c;
            }
        }
    }
    client
        .set_configured_palette_for_pane(codec::SetPalette { pane_id, palette })
        .await?;
    Ok(())
}

fn parse_hex_color(s: &str) -> Option<wezterm_term::color::SrgbaTuple> {
    let s = s.trim().trim_start_matches('#');
    let (r, g, b) = match s.len() {
        3 => {
            let d = |i: usize| u8::from_str_radix(&s[i..i + 1], 16).ok().map(|n| n * 17);
            (d(0)?, d(1)?, d(2)?)
        }
        6 => {
            let d = |i: usize| u8::from_str_radix(&s[i..i + 2], 16).ok();
            (d(0)?, d(2)?, d(4)?)
        }
        _ => return None,
    };
    Some(wezterm_term::color::RgbColor::new_8bpc(r, g, b).into())
}

#[cfg(test)]
mod latency_log_privacy_tests {
    use super::{program_label, scrub_old_titles};

    #[test]
    fn label_never_echoes_the_title() {
        assert_eq!(program_label("\u{2819} - Thinking - acessa o pc root@10.0.0.1 senha mcu - grok"), "grok");
        assert_eq!(program_label("\u{2733} Claude Code"), "claude");
        assert_eq!(
            program_label(r"C:\Windows\System32\WindowsPowerShell\v1.0\powershell.exe"),
            "powershell"
        );
        assert_eq!(program_label("minha senha 1234"), "other");
        assert_eq!(program_label(""), "other");
    }

    #[test]
    fn scrub_removes_old_logs_with_titles_and_keeps_new_ones() {
        let dir = std::env::temp_dir().join(format!("bs-scrub-{}", std::process::id()));
        std::fs::create_dir_all(&dir).unwrap();
        let old = dir.join("bridge-latency.log");
        let new = dir.join("bridge-latency.1.log");
        std::fs::write(&old, "2026-10-16 12:49:54 pid=1 pane=1 keys=2 echo[p50=1] host_rpc_max=1 title=\"x\"\n").unwrap();
        std::fs::write(&new, "2026-10-24 12:49:54 pid=1 pane=1 keys=2 echo[p50=1] host_rpc_max=1 prog=grok\n").unwrap();
        scrub_old_titles(&dir);
        assert!(!old.exists(), "log with title= must be deleted");
        assert!(new.exists(), "log without titles must stay");
        let _ = std::fs::remove_dir_all(&dir);
    }
}
