//! Beth Studio (patch 0219): every question about the processes of a pane
//! (snapshot, `OpenProcess`, PEB, folder, name, children) runs here, on one
//! thread of its own, never on the host main thread.
//!
//! On 2026-12-01 `ListPanes` took 1.2 s on an idle PC with 38 panes, and
//! `OpenProcess` of one process took 4.5 s at times (antivirus suspected).
//! Before this patch the first list of each pane, the folder of a new split
//! (`FetchImmediate`) and the tree of a closed pane (`kill_tree`) were read on
//! the main thread, and every later refresh created a thread from there.
//!
//! - `refresh`: one thread runs the jobs in order. The panes answer from their
//!   cache (at most `REFRESH_AFTER` old when someone keeps asking) and queue a
//!   job; nobody waits for it.
//! - `read_process` (Windows): each process is read by a reader thread with
//!   `READ_DEADLINE`. One that does not answer in time is skipped: its last
//!   known values (or what the snapshot says) are used, the reader is left to
//!   finish on its own, a new one takes over, and that pid is not opened again
//!   for `SLOW_FOR`. At most `MAX_STUCK` readers may be stuck at once; past
//!   that, nothing is opened until one of them returns.
//! - `kill`: the tree of a closed pane is ended on a thread of its own, so a
//!   slow refresh never delays it and it never delays the main thread.

use std::sync::mpsc::{channel, Sender};
use std::sync::{Mutex, OnceLock};
use std::time::Duration;

/// A pane's list is refreshed when it is asked for and older than this.
pub(crate) const REFRESH_AFTER: Duration = Duration::from_millis(1000);

type Job = Box<dyn FnOnce() + Send>;

struct Worker {
    name: &'static str,
    tx: OnceLock<Mutex<Option<Sender<Job>>>>,
}

impl Worker {
    const fn new(name: &'static str) -> Self {
        Self {
            name,
            tx: OnceLock::new(),
        }
    }

    /// Never blocks for long: the lock only guards the sender.
    fn send(&self, job: Job) -> bool {
        let slot = self.tx.get_or_init(|| Mutex::new(None));
        let mut tx = slot.lock().unwrap_or_else(|e| e.into_inner());
        if let Some(t) = tx.as_ref() {
            match t.send(job) {
                Ok(()) => return true,
                // the thread died (a job panicked): start another one
                Err(e) => {
                    *tx = None;
                    return self.start(&mut tx, e.0);
                }
            }
        }
        self.start(&mut tx, job)
    }

    fn start(&self, slot: &mut Option<Sender<Job>>, first: Job) -> bool {
        let (t, rx) = channel::<Job>();
        let _ = t.send(first);
        let name = self.name;
        let spawned = std::thread::Builder::new()
            .name(name.into())
            .spawn(move || {
                for job in rx {
                    if std::panic::catch_unwind(std::panic::AssertUnwindSafe(job)).is_err() {
                        log::error!("{name}: a job panicked; going on");
                    }
                }
            });
        match spawned {
            Ok(_) => {
                *slot = Some(t);
                true
            }
            Err(err) => {
                log::error!("{name}: cannot start the thread: {err:#}");
                false
            }
        }
    }
}

static REFRESH: Worker = Worker::new("bethstudio-proc-watch");
static KILL: Worker = Worker::new("bethstudio-proc-kill");

/// Queue a refresh job. False when no thread could run it (the job was
/// dropped; the caller must clear its "refreshing" flag).
pub(crate) fn refresh(job: impl FnOnce() + Send + 'static) -> bool {
    REFRESH.send(Box::new(job))
}

/// Queue the end of a process tree.
pub(crate) fn kill(job: impl FnOnce() + Send + 'static) -> bool {
    KILL.send(Box::new(job))
}

#[cfg(windows)]
pub(crate) use reader::read_process;

#[cfg(windows)]
mod reader {
    use procinfo::{LocalProcessInfo, SnapshotEntry};
    use std::collections::BTreeMap;
    use std::sync::atomic::{AtomicBool, Ordering};
    use std::sync::mpsc::{channel, sync_channel, Sender, SyncSender};
    use std::sync::{Arc, Mutex};
    use std::time::{Duration, Instant};

    /// How long one process may take to be read.
    pub(crate) const READ_DEADLINE: Duration = Duration::from_millis(500);
    /// A process that took longer is not opened again for this long.
    const SLOW_FOR: Duration = Duration::from_secs(30);
    /// Readers that may be stuck inside Windows at the same time.
    const MAX_STUCK: usize = 4;

    type Req = (SnapshotEntry, SyncSender<LocalProcessInfo>);

    struct State {
        tx: Option<(Sender<Req>, Arc<AtomicBool>)>,
        stuck: usize,
        slow: BTreeMap<u32, Instant>,
    }

    static STATE: Mutex<State> = Mutex::new(State {
        tx: None,
        stuck: 0,
        slow: BTreeMap::new(),
    });

    fn state() -> std::sync::MutexGuard<'static, State> {
        STATE.lock().unwrap_or_else(|e| e.into_inner())
    }

    /// Without its children: what was known before, when it is the same
    /// process, or else only what the snapshot says.
    fn fallback(e: &SnapshotEntry, before: Option<&LocalProcessInfo>) -> LocalProcessInfo {
        match before {
            Some(b) if b.pid == e.pid && b.ppid == e.ppid => {
                let mut b = b.clone();
                b.children.clear();
                b
            }
            _ => LocalProcessInfo::unread_snapshot_entry(e),
        }
    }

    fn start_reader() -> Option<(Sender<Req>, Arc<AtomicBool>)> {
        let (tx, rx) = channel::<Req>();
        let gone = Arc::new(AtomicBool::new(false));
        let gone2 = Arc::clone(&gone);
        std::thread::Builder::new()
            .name("bethstudio-proc-read".into())
            .spawn(move || {
                for (e, reply) in rx {
                    let busy =
                        promise::busy::section(promise::busy::Op::ProcRead, None, 0);
                    let info = LocalProcessInfo::read_snapshot_entry(&e);
                    drop(busy);
                    let _ = reply.send(info);
                }
                // Left behind after a deadline; the next one took over.
                if gone2.load(Ordering::Acquire) {
                    let mut st = state();
                    st.stuck = st.stuck.saturating_sub(1);
                }
            })
            .ok()?;
        Some((tx, gone))
    }

    /// Reads one process with a deadline; see the module comment.
    pub(crate) fn read_process(
        e: &SnapshotEntry,
        before: Option<&LocalProcessInfo>,
    ) -> LocalProcessInfo {
        read_with(e, before, READ_DEADLINE)
    }

    pub(super) fn read_with(
        e: &SnapshotEntry,
        before: Option<&LocalProcessInfo>,
        deadline: Duration,
    ) -> LocalProcessInfo {
        let (tx, gone) = {
            let mut st = state();
            let now = Instant::now();
            st.slow.retain(|_, until| *until > now);
            if st.slow.contains_key(&e.pid) || st.stuck >= MAX_STUCK {
                return fallback(e, before);
            }
            if st.tx.is_none() {
                st.tx = start_reader();
            }
            match &st.tx {
                Some((tx, gone)) => (tx.clone(), Arc::clone(gone)),
                None => return fallback(e, before),
            }
        };
        let (reply_tx, reply_rx) = sync_channel(1);
        if tx.send((e.clone(), reply_tx)).is_err() {
            state().tx = None;
            return fallback(e, before);
        }
        match reply_rx.recv_timeout(deadline) {
            Ok(info) => info,
            Err(_) => {
                let mut st = state();
                if st
                    .tx
                    .as_ref()
                    .map_or(false, |(_, g)| Arc::ptr_eq(g, &gone))
                {
                    gone.store(true, Ordering::Release);
                    st.tx = None;
                    st.stuck += 1;
                }
                st.slow.insert(e.pid, Instant::now() + SLOW_FOR);
                let stuck = st.stuck;
                drop(st);
                let (pid, name) = (e.pid, e.exe_file.clone());
                crate::lifelog::note(|| {
                    format!(
                        "process list: {name} pid {pid} did not answer in {} ms; \
                         skipped for {} s ({stuck} reader(s) stuck)",
                        deadline.as_millis(),
                        SLOW_FOR.as_secs()
                    )
                });
                fallback(e, before)
            }
        }
    }

    #[cfg(test)]
    pub(super) fn stuck() -> usize {
        state().stuck
    }

    #[cfg(test)]
    pub(super) fn forget_slow() {
        state().slow.clear();
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::atomic::{AtomicUsize, Ordering};
    use std::sync::Arc;
    use std::time::Instant;

    #[test]
    fn jobs_run_in_order_off_the_caller() {
        let seen = Arc::new(Mutex::new(vec![]));
        let (done_tx, done_rx) = channel();
        let caller = std::thread::current().id();
        for i in 0..5 {
            let seen = Arc::clone(&seen);
            let done_tx = done_tx.clone();
            assert!(refresh(move || {
                assert_ne!(std::thread::current().id(), caller);
                seen.lock().unwrap().push(i);
                if i == 4 {
                    done_tx.send(()).unwrap();
                }
            }));
        }
        done_rx.recv_timeout(Duration::from_secs(10)).unwrap();
        assert_eq!(*seen.lock().unwrap(), vec![0, 1, 2, 3, 4]);
    }

    #[test]
    fn a_slow_job_does_not_hold_the_caller_and_a_panic_does_not_stop_the_thread() {
        let t0 = Instant::now();
        assert!(refresh(|| std::thread::sleep(Duration::from_millis(1500))));
        assert!(refresh(|| panic!("job panic, expected by the test")));
        assert!(t0.elapsed() < Duration::from_millis(200));
        let n = Arc::new(AtomicUsize::new(0));
        let (tx, rx) = channel();
        let n2 = Arc::clone(&n);
        assert!(refresh(move || {
            n2.fetch_add(1, Ordering::SeqCst);
            tx.send(()).unwrap();
        }));
        rx.recv_timeout(Duration::from_secs(20)).unwrap();
        assert_eq!(n.load(Ordering::SeqCst), 1);
    }

    #[test]
    fn kill_jobs_have_their_own_thread() {
        // a refresh stuck for 3 s does not hold a kill
        assert!(refresh(|| std::thread::sleep(Duration::from_secs(3))));
        let (tx, rx) = channel();
        let t0 = Instant::now();
        assert!(kill(move || tx.send(Instant::now()).unwrap()));
        let ran = rx.recv_timeout(Duration::from_secs(10)).unwrap();
        assert!(ran.duration_since(t0) < Duration::from_millis(1000));
    }

    /// A process that takes longer than the deadline is skipped, keeps its
    /// last known values, is not opened again, and does not hold the next
    /// process. Needs `freeze-test` to slow one pid down.
    #[cfg(all(windows, feature = "freeze-test"))]
    #[test]
    fn slow_process_is_skipped_and_does_not_hold_the_others() {
        use procinfo::{LocalProcessInfo, SnapshotEntry};
        use std::sync::atomic::Ordering::SeqCst;
        let mut kid = std::process::Command::new("cmd.exe")
            .args(["/c", "pause"])
            .stdin(std::process::Stdio::piped())
            .stdout(std::process::Stdio::null())
            .spawn()
            .unwrap();
        let mut other = std::process::Command::new("cmd.exe")
            .args(["/c", "pause"])
            .stdin(std::process::Stdio::piped())
            .stdout(std::process::Stdio::null())
            .spawn()
            .unwrap();
        let e = |p: &std::process::Child| SnapshotEntry {
            pid: p.id(),
            ppid: std::process::id(),
            exe_file: "cmd.exe".into(),
        };
        let (slow, fast) = (e(&kid), e(&other));
        reader::forget_slow();
        let before = reader::read_with(&slow, None, Duration::from_secs(5));
        assert!(before.start_time > 0 && !before.cwd.as_os_str().is_empty());

        procinfo::TEST_SLOW_MS.store(3000, SeqCst);
        procinfo::TEST_SLOW_PID.store(slow.pid, SeqCst);
        let stuck0 = reader::stuck();
        let t0 = Instant::now();
        let got = reader::read_with(&slow, Some(&before), Duration::from_millis(300));
        assert!(t0.elapsed() < Duration::from_millis(1500), "{:?}", t0.elapsed());
        assert_eq!(got.start_time, before.start_time, "last known values kept");
        assert_eq!(got.cwd, before.cwd);
        assert_eq!(reader::stuck(), stuck0 + 1);

        // the next process does not wait for the stuck reader
        let t1 = Instant::now();
        let f = reader::read_with(&fast, None, Duration::from_millis(2000));
        assert!(t1.elapsed() < Duration::from_millis(1000), "{:?}", t1.elapsed());
        assert!(f.start_time > 0);

        // the slow one is not opened again for a while: answered at once
        let t2 = Instant::now();
        let again = reader::read_with(&slow, None, Duration::from_millis(300));
        assert!(t2.elapsed() < Duration::from_millis(100));
        assert_eq!(again.start_time, 0, "unknown: only the snapshot");
        assert_eq!(again.name, "cmd.exe");

        procinfo::TEST_SLOW_PID.store(0, SeqCst);
        // the stuck reader returns and is counted out
        let t3 = Instant::now();
        while reader::stuck() > stuck0 && t3.elapsed() < Duration::from_secs(10) {
            std::thread::sleep(Duration::from_millis(50));
        }
        assert_eq!(reader::stuck(), stuck0);
        reader::forget_slow();
        let _ = LocalProcessInfo::snapshot();
        kid.kill().unwrap();
        other.kill().unwrap();
        let _ = kid.wait();
        let _ = other.wait();
    }
}
