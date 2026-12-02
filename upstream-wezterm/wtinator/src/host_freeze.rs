// wtinator::host_freeze — patch 0214.
//
// The host's watchdog: notices, on a thread of its own, that the main thread
// stopped answering, and writes to `freeze.log` when it began (while it
// lasts), what was running, how the PC was, and when it ended. It reads
// atomics (`promise::busy`) and system counters only: no lock of the mux, no
// suspended thread, no stack capture. Nothing here changes what the host does.

#![allow(unsafe_code)]

use crate::freeze_log::{describe, note, stamp_ago, Clock};
use promise::busy::{self, Done, Open, TaskState, Times};
use std::collections::{HashMap, VecDeque};
use std::sync::mpsc::{sync_channel, Receiver, RecvTimeoutError, SyncSender};
use std::sync::OnceLock;
use std::time::{Duration, Instant};

const ROLE: &str = "host";
/// The main thread, or a step that can block, is late after this.
const STALL_MS: u64 = 500;
const TICK: Duration = Duration::from_millis(200);
const PING_EVERY: Duration = Duration::from_secs(1);
/// While it lasts: again after 2 s, 4 s, 8 s, ... then every minute.
const FIRST_REPEAT_MS: u64 = 2_000;
const MAX_REPEAT_MS: u64 = 60_000;

static ENDED: OnceLock<SyncSender<Done>> = OnceLock::new();

fn on_done(done: Done) {
    if let Some(tx) = ENDED.get() {
        let _ = tx.try_send(done);
    }
}

/// Called once, on the main thread.
pub fn start() {
    let (tx, rx) = sync_channel(256);
    let _ = ENDED.set(tx);
    #[cfg(windows)]
    native::remember_main_thread();
    busy::this_is_the_main_thread();
    busy::enable(STALL_MS, on_done);
    let _ = std::thread::Builder::new()
        .name("bethstudio-host-ping".into())
        .spawn(|| loop {
            std::thread::sleep(PING_EVERY);
            if promise::spawn::is_scheduler_configured() {
                crate::host_diag::ping_main_thread();
            }
        });
    let sampler = start_sampler();
    let _ = std::thread::Builder::new()
        .name("bethstudio-host-watch".into())
        .spawn(move || watch(rx, sampler));
    #[cfg(feature = "freeze-test")]
    test_hook();
}

/// Only in a build with `--features freeze-test`, never in a release: a file
/// `freeze-test` in the data folder with `main <ms>`, `lento <ms>` or
/// `fila <ms>` provokes that pause. `cria <ms>` makes every new terminal take
/// that much longer, `escreve <pane> <ms>` every write to that pane, until 0.
/// `processo <pid> <ms>` (patch 0219): every `OpenProcess` of that pid.
#[cfg(feature = "freeze-test")]
fn test_hook() {
    use promise::busy::{section, Op};
    use promise::spawn::spawn_into_main_thread;
    fn pause(text: &str) -> Duration {
        Duration::from_millis(text.trim().parse().unwrap_or(0))
    }
    std::thread::spawn(|| loop {
        std::thread::sleep(Duration::from_millis(100));
        let Ok(dir) = crate::session::session_dir() else {
            continue;
        };
        let path = dir.join("freeze-test");
        let Ok(text) = std::fs::read_to_string(&path) else {
            continue;
        };
        let _ = std::fs::remove_file(&path);
        if let Some(ms) = text.strip_prefix("cria ") {
            promise::busy::TEST_CREATE_MS.store(
                pause(ms).as_millis() as u64,
                std::sync::atomic::Ordering::SeqCst,
            );
        } else if let Some((pane, ms)) = text
            .strip_prefix("escreve ")
            .and_then(|rest| rest.trim().split_once(' '))
        {
            use std::sync::atomic::Ordering::SeqCst;
            promise::busy::TEST_WRITE_MS.store(pause(ms).as_millis() as u64, SeqCst);
            promise::busy::TEST_WRITE_PANE.store(pane.parse().map_or(0, |p: u64| p + 1), SeqCst);
        } else if let Some((pid, ms)) = text
            .strip_prefix("processo ")
            .and_then(|rest| rest.trim().split_once(' '))
        {
            // Patch 0219: every OpenProcess of this pid takes that long.
            use std::sync::atomic::Ordering::SeqCst;
            procinfo::TEST_SLOW_MS.store(pause(ms).as_millis() as u64, SeqCst);
            procinfo::TEST_SLOW_PID.store(pid.parse().unwrap_or(0), SeqCst);
        } else if let Some(ms) = text.strip_prefix("main ") {
            let ms = pause(ms);
            spawn_into_main_thread(async move {
                let _s = section(Op::Test, Some(77), 5);
                std::thread::sleep(ms);
            })
            .detach();
        } else if let Some(ms) = text.strip_prefix("lento ") {
            let _s = section(Op::Test, Some(78), 6);
            std::thread::sleep(pause(ms));
        } else if let Some(ms) = text.strip_prefix("fila ") {
            for _ in 0..pause(ms).as_millis() / 10 {
                spawn_into_main_thread(async {
                    std::thread::sleep(Duration::from_millis(10));
                })
                .detach();
            }
        }
    });
}

/// What is read at each tick, to have numbers from just before a pause.
struct Sample {
    at: Instant,
    cpu_ms: u64,
    faults: u64,
    times: Times,
    started: u64,
}

impl Sample {
    fn take(task: &TaskState) -> Self {
        #[cfg(windows)]
        let (cpu_ms, faults) = (native::main_thread_cpu_ms(), native::page_faults());
        #[cfg(not(windows))]
        let (cpu_ms, faults) = (0, 0);
        Sample {
            at: Instant::now(),
            cpu_ms,
            faults,
            times: busy::times(),
            started: task.started,
        }
    }
}

struct Stall {
    id: u64,
    began: Instant,
    began_stamp: String,
    next_ms: u64,
    base: Sample,
}

fn watch(rx: Receiver<Done>, sampler: SyncSender<String>) {
    let mut clock = Clock::new();
    let mut ring: VecDeque<Sample> = VecDeque::new();
    let mut stall: Option<Stall> = None;
    let mut next_id = 1;
    let mut open_seen: HashMap<u64, ()> = HashMap::new();
    let mut late_until = Instant::now();
    let mut repeats = Repeats::default();
    loop {
        // Ended sections are drained before the tick, so an end never shows
        // up before its beginning.
        let deadline = Instant::now() + TICK;
        let mut ended = vec![];
        loop {
            let left = deadline.saturating_duration_since(Instant::now());
            match rx.recv_timeout(left) {
                Ok(done) => ended.push(done),
                Err(RecvTimeoutError::Timeout) => break,
                Err(RecvTimeoutError::Disconnected) => return,
            }
        }
        let (late, asleep) = clock.late(TICK);
        if asleep >= Duration::from_secs(1) {
            note(
                ROLE,
                format!(
                    "SUSPENSO inicio={} ms={} (o PC dormiu; não é travamento)",
                    stamp_ago(late),
                    late.as_millis()
                ),
            );
            // What was open "for hours" was asleep.
            ring.clear();
            stall = None;
            late_until = Instant::now() + Duration::from_secs(5);
            continue;
        }
        if late.as_millis() as u64 >= STALL_MS {
            note(
                ROLE,
                format!(
                    "VIGIA ATRASADO inicio={} ms={} (nem a vigia rodou: o processo ou o PC \
                     inteiro parou)",
                    stamp_ago(late),
                    late.as_millis()
                ),
            );
            let _ = sampler.try_send("vigia".into());
        }
        if Instant::now() < late_until {
            continue;
        }

        let now_us = busy::now_us();
        let task = busy::task_state();
        let open = busy::open_sections(0);
        let task_ms = match task.since_us {
            0 => 0,
            since => now_us.saturating_sub(since) / 1000,
        };
        let lag_ms = task_ms.max(crate::host_diag::ping_waiting_ms());

        if stall.is_none() && lag_ms >= STALL_MS {
            let began = Instant::now() - Duration::from_millis(lag_ms);
            // The newest sample from before the pause began.
            let mut base = None;
            while ring.front().is_some_and(|s| s.at <= began) {
                base = ring.pop_front();
            }
            let base = base
                .or_else(|| ring.pop_front())
                .unwrap_or_else(|| Sample::take(&task));
            let s = Stall {
                id: next_id,
                began,
                began_stamp: stamp_ago(Duration::from_millis(lag_ms)),
                next_ms: FIRST_REPEAT_MS,
                base,
            };
            next_id += 1;
            note(
                ROLE,
                format!(
                    "PARADA INICIO id={} inicio={} ms={lag_ms} {}",
                    s.id,
                    s.began_stamp,
                    state(&s, &task, task_ms, &open)
                ),
            );
            let _ = sampler.try_send(format!("id={}", s.id));
            stall = Some(s);
        } else if let Some(s) = &mut stall {
            let ms = s.began.elapsed().as_millis() as u64;
            if lag_ms < STALL_MS {
                note(
                    ROLE,
                    format!(
                        "PARADA FIM id={} inicio={} ms={} tarefas={} {}gasto=[{}]",
                        s.id,
                        s.began_stamp,
                        // It ended at some point of the last tick.
                        ms,
                        task.started.saturating_sub(s.base.started),
                        cpu(s),
                        spent(s)
                    ),
                );
                stall = None;
            } else if ms >= s.next_ms {
                s.next_ms = ms + s.next_ms.min(MAX_REPEAT_MS);
                note(
                    ROLE,
                    format!(
                        "PARADA SEGUE id={} inicio={} ms={ms} {}gasto=[{}]",
                        s.id,
                        s.began_stamp,
                        state(s, &task, task_ms, &open),
                        spent(s)
                    ),
                );
                let _ = sampler.try_send(format!("id={}", s.id));
            }
        }

        for o in &open {
            let ms = now_us.saturating_sub(o.since_us) / 1000;
            if o.main || ms < STALL_MS || open_seen.contains_key(&o.gen) {
                continue;
            }
            open_seen.insert(o.gen, ());
            note(
                ROLE,
                format!(
                    "LENTO INICIO inicio={} ms={ms} {}",
                    stamp_ago(Duration::from_millis(ms)),
                    describe("etapa", &o.tag)
                ),
            );
        }
        for done in ended {
            open_seen.remove(&done.gen);
            for line in repeats.add(&done, Instant::now()) {
                note(ROLE, line);
            }
        }
        for line in repeats.expired(Instant::now()) {
            note(ROLE, line);
        }
        open_seen.retain(|gen, _| open.iter().any(|o| o.gen == *gen));

        if stall.is_none() {
            ring.push_back(Sample::take(&task));
            if ring.len() > 12 {
                ring.pop_front();
            }
        }
    }
}

/// `LENTO FIM` lines: the first of a kind at once, the ones like it in the
/// next 5 s as a count and the worst of them. A flood of output makes
/// thousands of late messages to a client (measured: 320 thousand in a minute).
#[derive(Default)]
struct Repeats(HashMap<(&'static str, Option<u64>, bool), Repeat>);

struct Repeat {
    until: Instant,
    n: u32,
    worst_ms: u64,
    worst: String,
}

impl Repeats {
    fn add(&mut self, done: &Done, now: Instant) -> Option<String> {
        let ms = done.us / 1000;
        let line = || {
            format!(
                "LENTO FIM inicio={} ms={ms} {} main={}",
                stamp_ago(Duration::from_micros(
                    done.us + busy::now_us().saturating_sub(done.end_us)
                )),
                describe("etapa", &done.tag),
                if done.main { "sim" } else { "nao" }
            )
        };
        let key = (done.tag.op.name(), done.tag.pane, done.main);
        match self.0.get_mut(&key) {
            Some(r) => {
                r.n += 1;
                if ms > r.worst_ms {
                    r.worst_ms = ms;
                    r.worst = line();
                }
                None
            }
            None => {
                let r = Repeat {
                    until: now + Duration::from_secs(5),
                    n: 0,
                    worst_ms: 0,
                    worst: String::new(),
                };
                self.0.insert(key, r);
                Some(line())
            }
        }
    }

    fn expired(&mut self, now: Instant) -> Vec<String> {
        let mut out = vec![];
        self.0.retain(|_, r| {
            if r.until > now {
                return true;
            }
            if r.n > 0 {
                out.push(format!("{} vezes={} (a maior em 5 s)", r.worst, r.n));
            }
            false
        });
        out
    }
}

#[cfg(test)]
mod repeat_tests {
    use super::*;

    #[test]
    fn a_flood_is_two_lines() {
        let mut r = Repeats::default();
        let t = Instant::now();
        let done = |ms: u64| Done {
            gen: 0,
            tag: busy::Tag::new(busy::Op::ClientQueue, Some(2), 0),
            us: ms * 1000,
            end_us: busy::now_us(),
            main: false,
        };
        let first = r.add(&done(600), t).expect("logged at once");
        assert!(first.contains("ms=600 etapa=fila_do_cliente pane=2 main=nao"), "{first}");
        for ms in [700, 900, 800] {
            assert!(r.add(&done(ms), t).is_none());
        }
        assert!(r.expired(t + Duration::from_secs(4)).is_empty());
        let out = r.expired(t + Duration::from_secs(5));
        assert_eq!(out.len(), 1);
        assert!(out[0].contains("ms=900 ") && out[0].contains("vezes=3"), "{}", out[0]);
        assert!(r.expired(t + Duration::from_secs(9)).is_empty());
    }
}

/// What the main thread is on.
fn state(s: &Stall, task: &TaskState, task_ms: u64, open: &[Open]) -> String {
    let mut out = String::new();
    if task.since_us == 0 {
        out.push_str("tarefa=nenhuma ");
    } else {
        out.push_str(&format!(
            "tarefa={} {} tarefa_ms={task_ms} ",
            task.place,
            describe("pedido", &task.tag)
        ));
    }
    let now = busy::now_us();
    // Outermost to innermost; only what the current task opened.
    for (i, o) in open
        .iter()
        .filter(|o| o.main && task.since_us != 0 && o.since_us >= task.since_us)
        .enumerate()
        .take(4)
    {
        let name = if i == 0 { "etapa" } else { "dentro" };
        out.push_str(&format!(
            "{} etapa_ms={} ",
            describe(name, &o.tag),
            now.saturating_sub(o.since_us) / 1000
        ));
    }
    // Who else is inside something slow: the likely owner of a lock.
    for o in open
        .iter()
        .filter(|o| !o.main && now.saturating_sub(o.since_us) >= 200_000)
        .take(3)
    {
        out.push_str(&format!(
            "outra_thread=[{} ms={}] ",
            describe("etapa", &o.tag),
            now.saturating_sub(o.since_us) / 1000
        ));
    }
    out.push_str(&format!(
        "fila={} rodou={} {}",
        task.queued,
        task.started.saturating_sub(s.base.started),
        cpu(s)
    ));
    out
}

/// Processor time of the main thread since just before the pause, and page
/// faults of the process.
fn cpu(s: &Stall) -> String {
    #[cfg(windows)]
    {
        let used = native::main_thread_cpu_ms().saturating_sub(s.base.cpu_ms);
        let wall = s.base.at.elapsed().as_millis().max(1) as u64;
        let what = match used * 100 / wall {
            0..=15 => "esperando",
            16..=60 => "parte_do_tempo",
            _ => "girando",
        };
        format!(
            "cpu_main_ms={used}/{wall} ({what}) faltas_pag={} ",
            native::page_faults().saturating_sub(s.base.faults)
        )
    }
    #[cfg(not(windows))]
    {
        let _ = s.base.faults + s.base.cpu_ms;
        String::new()
    }
}

/// The finished tasks that used most of the pause. With one stuck task this
/// is empty until it ends; with a flood of short ones it names them.
fn spent(s: &Stall) -> String {
    busy::times()
        .top_since(&s.base.times, 5)
        .into_iter()
        .map(|(place, us, runs)| format!("{place} {}ms/{runs}x", us / 1000))
        .collect::<Vec<_>>()
        .join(", ")
}

/// The state of the PC, on demand: never more than once every 5 s nor 20
/// times in 10 minutes. On its own thread: opening the disk may block.
fn start_sampler() -> SyncSender<String> {
    let (tx, rx) = sync_channel::<String>(1);
    let _ = std::thread::Builder::new()
        .name("bethstudio-host-sample".into())
        .spawn(move || {
            let mut recent: VecDeque<Instant> = VecDeque::new();
            while let Ok(what) = rx.recv() {
                let now = Instant::now();
                while recent
                    .front()
                    .is_some_and(|t| now.duration_since(*t) > Duration::from_secs(600))
                {
                    recent.pop_front();
                }
                let close = recent
                    .back()
                    .is_some_and(|t| now.duration_since(*t) < Duration::from_secs(5));
                if close || recent.len() >= 20 {
                    continue;
                }
                recent.push_back(now);
                #[cfg(windows)]
                note(ROLE, format!("PARADA PC {what} {}", native::pc_state()));
                #[cfg(not(windows))]
                let _ = what;
            }
        });
    tx
}

#[cfg(windows)]
mod native {
    use ntapi::ntexapi::{
        NtQuerySystemInformation, SystemProcessInformation, SYSTEM_PROCESS_INFORMATION,
    };
    use std::collections::HashMap;
    use std::sync::atomic::{AtomicIsize, AtomicU32, Ordering};
    use std::time::{Duration, Instant};
    use windows_sys::Win32::Foundation::{CloseHandle, FILETIME, HANDLE, INVALID_HANDLE_VALUE};
    use windows_sys::Win32::Storage::FileSystem::{
        CreateFileW, FILE_SHARE_READ, FILE_SHARE_WRITE, OPEN_EXISTING,
    };
    use windows_sys::Win32::System::Ioctl::{DISK_PERFORMANCE, IOCTL_DISK_PERFORMANCE};
    use windows_sys::Win32::System::ProcessStatus::{
        K32GetPerformanceInfo, K32GetProcessMemoryInfo, PERFORMANCE_INFORMATION,
        PROCESS_MEMORY_COUNTERS,
    };
    use windows_sys::Win32::System::Threading::{
        GetCurrentProcess, GetCurrentThreadId, GetSystemTimes, GetThreadTimes, OpenThread,
        THREAD_QUERY_LIMITED_INFORMATION,
    };
    use windows_sys::Win32::System::IO::DeviceIoControl;

    static MAIN: AtomicIsize = AtomicIsize::new(0);
    static MAIN_TID: AtomicU32 = AtomicU32::new(0);

    pub fn remember_main_thread() {
        unsafe {
            let tid = GetCurrentThreadId();
            MAIN_TID.store(tid, Ordering::Relaxed);
            let h = OpenThread(THREAD_QUERY_LIMITED_INFORMATION, 0, tid);
            MAIN.store(h as isize, Ordering::Release);
        }
    }

    fn ticks(t: FILETIME) -> u64 {
        (t.dwHighDateTime as u64) << 32 | t.dwLowDateTime as u64
    }

    pub fn main_thread_cpu_ms() -> u64 {
        let h = MAIN.load(Ordering::Acquire);
        let mut t = [FILETIME::default(); 4];
        let [c, e, k, u] = &mut t;
        if h == 0 || unsafe { GetThreadTimes(h as HANDLE, c, e, k, u) } == 0 {
            return 0;
        }
        (ticks(t[2]) + ticks(t[3])) / 10_000
    }

    pub fn page_faults() -> u64 {
        let mut mem: PROCESS_MEMORY_COUNTERS = unsafe { std::mem::zeroed() };
        mem.cb = std::mem::size_of::<PROCESS_MEMORY_COUNTERS>() as u32;
        unsafe { K32GetProcessMemoryInfo(GetCurrentProcess(), &mut mem, mem.cb) };
        mem.PageFaultCount as u64
    }

    /// Idle and total time of all processors, 100 ns.
    fn system_times() -> (u64, u64) {
        let mut t = [FILETIME::default(); 3];
        let [i, k, u] = &mut t;
        unsafe { GetSystemTimes(i, k, u) };
        // kernel time includes idle time
        (ticks(t[0]), ticks(t[1]) + ticks(t[2]))
    }

    struct Disk(HANDLE);

    impl Disk {
        /// The system volume, with no access rights: enough for counters.
        fn open() -> Self {
            let drive = std::env::var("SystemDrive").unwrap_or_else(|_| "C:".into());
            let path: Vec<u16> = format!("\\\\.\\{drive}\0").encode_utf16().collect();
            Disk(unsafe {
                CreateFileW(
                    path.as_ptr(),
                    0,
                    FILE_SHARE_READ | FILE_SHARE_WRITE,
                    std::ptr::null(),
                    OPEN_EXISTING,
                    0,
                    std::ptr::null_mut(),
                )
            })
        }
        fn read(&self) -> Option<DISK_PERFORMANCE> {
            if self.0 == INVALID_HANDLE_VALUE {
                return None;
            }
            let mut p = DISK_PERFORMANCE::default();
            let mut n = 0;
            let ok = unsafe {
                DeviceIoControl(
                    self.0,
                    IOCTL_DISK_PERFORMANCE,
                    std::ptr::null(),
                    0,
                    &mut p as *mut _ as *mut _,
                    std::mem::size_of::<DISK_PERFORMANCE>() as u32,
                    &mut n,
                    std::ptr::null_mut(),
                )
            };
            (ok != 0).then_some(p)
        }
    }

    impl Drop for Disk {
        fn drop(&mut self) {
            if self.0 != INVALID_HANDLE_VALUE {
                unsafe { CloseHandle(self.0) };
            }
        }
    }

    struct Proc {
        name: String,
        cpu: u64,
        hard_faults: u32,
    }

    /// One call for every process; the state of our main thread comes along.
    fn processes() -> (HashMap<u32, Proc>, Option<(u32, u32)>) {
        let mut out = HashMap::new();
        let mut main = None;
        // u64 for the alignment of the structures
        let mut buf: Vec<u64> = vec![0; 256 * 1024];
        loop {
            let mut need = 0u32;
            let status = unsafe {
                NtQuerySystemInformation(
                    SystemProcessInformation,
                    buf.as_mut_ptr() as *mut _,
                    (buf.len() * 8) as u32,
                    &mut need,
                )
            };
            if status as u32 == 0xC000_0004 && buf.len() < 8 * 1024 * 1024 {
                let len = (need as usize / 8 + 16 * 1024).max(buf.len() * 2);
                buf = vec![0; len];
                continue;
            }
            if status < 0 {
                return (out, main);
            }
            break;
        }
        let (me, main_tid) = (std::process::id(), MAIN_TID.load(Ordering::Relaxed));
        let base = buf.as_ptr() as *const u8;
        let end = buf.len() * 8;
        let mut at = 0usize;
        while at + std::mem::size_of::<SYSTEM_PROCESS_INFORMATION>() <= end {
            let p = unsafe { &*(base.add(at) as *const SYSTEM_PROCESS_INFORMATION) };
            let pid = p.UniqueProcessId as usize as u32;
            let name = if p.ImageName.Buffer.is_null() {
                "Idle".to_string()
            } else {
                let len = p.ImageName.Length as usize / 2;
                String::from_utf16_lossy(unsafe {
                    std::slice::from_raw_parts(p.ImageName.Buffer, len)
                })
            };
            let cpu = unsafe { (*p.UserTime.QuadPart() + *p.KernelTime.QuadPart()) as u64 };
            if pid == me {
                let threads = unsafe {
                    std::slice::from_raw_parts(
                        p.Threads.as_ptr(),
                        (p.NumberOfThreads as usize).min(4096),
                    )
                };
                main = threads
                    .iter()
                    .find(|t| t.ClientId.UniqueThread as usize as u32 == main_tid)
                    .map(|t| (t.ThreadState, t.WaitReason));
            }
            out.insert(
                pid,
                Proc {
                    name,
                    cpu,
                    hard_faults: p.HardFaultCount,
                },
            );
            if p.NextEntryOffset == 0 {
                break;
            }
            at += p.NextEntryOffset as usize;
        }
        (out, main)
    }

    /// What Windows says the main thread is doing, without touching it.
    fn thread_state((state, reason): (u32, u32)) -> String {
        match state {
            1 => "pronta_sem_processador".into(),
            2 | 3 => "rodando".into(),
            5 => {
                let reason = match reason {
                    0 | 7 => "kernel_ou_pipe",
                    2 | 9 => "pagina_do_disco",
                    6 | 13 => "objeto_ou_lock",
                    4 | 11 => "sleep",
                    15 => "fila",
                    16 | 17 => "resposta_de_outro_processo",
                    18 => "memoria_virtual",
                    19 => "grava_pagina",
                    36 | 37 => "lock",
                    _ => "outro",
                };
                format!("esperando:{reason}")
            }
            n => format!("estado_{n}"),
        }
    }

    /// Half a second of the whole PC: names and pids only.
    pub fn pc_state() -> String {
        let t0 = Instant::now();
        let (procs0, main) = processes();
        let sys0 = system_times();
        std::thread::sleep(Duration::from_millis(400));
        let sys1 = system_times();
        let (procs1, main1) = processes();
        let took = t0.elapsed();

        let total = sys1.1.saturating_sub(sys0.1).max(1);
        let idle = sys1.0.saturating_sub(sys0.0).min(total);
        let mut top: Vec<(&Proc, u32, u64, u32)> = procs1
            .iter()
            .filter(|(pid, _)| **pid != 0)
            .filter_map(|(pid, p)| {
                let before = procs0.get(pid)?;
                let used = p.cpu.saturating_sub(before.cpu);
                let faults = p.hard_faults.saturating_sub(before.hard_faults);
                (used > 0 || faults > 0).then_some((p, *pid, used, faults))
            })
            .collect();
        top.sort_by(|a, b| b.2.cmp(&a.2));
        let list = top
            .iter()
            .filter(|t| t.2 * 100 / total > 0)
            .take(5)
            .map(|(p, pid, used, _)| format!("{}:{pid} {}%", p.name, used * 100 / total))
            .collect::<Vec<_>>()
            .join(", ");
        let faults: u64 = top.iter().map(|t| t.3 as u64).sum();

        let mut perf: PERFORMANCE_INFORMATION = unsafe { std::mem::zeroed() };
        perf.cb = std::mem::size_of::<PERFORMANCE_INFORMATION>() as u32;
        unsafe { K32GetPerformanceInfo(&mut perf, perf.cb) };
        let mb = |pages: usize| pages * perf.PageSize / (1024 * 1024);

        let mut out = format!(
            "main={}",
            main.map_or_else(|| "?".into(), thread_state)
        );
        if let Some(after) = main1.filter(|m| Some(*m) != main) {
            out.push_str(&format!("->{}", thread_state(after)));
        }
        out.push_str(&format!(
            " cpu_pc={}% ram_livre_mb={} commit_mb={}/{} faltas_disco={faults} procs={} top=[{list}] \
             coleta_ms={}",
            (total - idle) * 100 / total,
            mb(perf.PhysicalAvailable),
            mb(perf.CommitTotal),
            mb(perf.CommitLimit),
            procs1.len(),
            took.as_millis()
        ));
        // Last: opening the disk can block.
        let disk = Disk::open();
        if let Some(a) = disk.read() {
            std::thread::sleep(Duration::from_millis(200));
            if let Some(b) = disk.read() {
                let n = (b.ReadCount.wrapping_sub(a.ReadCount) as u64)
                    + (b.WriteCount.wrapping_sub(a.WriteCount) as u64);
                let t = (b.ReadTime - a.ReadTime) + (b.WriteTime - a.WriteTime);
                out.push_str(&format!(" disco_fila={} disco_ops={n}", b.QueueDepth));
                if n > 0 {
                    out.push_str(&format!(
                        " disco_ms_por_op={:.1}",
                        t.max(0) as f64 / 10_000.0 / n as f64
                    ));
                }
            }
        }
        out
    }

    #[cfg(test)]
    mod tests {
        use super::*;

        #[test]
        fn the_pc_state_is_filled() {
            remember_main_thread();
            let t = Instant::now();
            let s = pc_state();
            eprintln!("{s} ({:?})", t.elapsed());
            for key in ["main=", "cpu_pc=", "ram_livre_mb=", "commit_mb=", "top=["] {
                assert!(s.contains(key), "{key} in {s}");
            }
            assert!(!s.contains("main=?"), "{s}");
            assert!(!s.contains('\\'), "a path: {s}");
            let (procs, _) = processes();
            assert!(procs.contains_key(&std::process::id()));
            // Same test: the remembered thread is global.
            let before = main_thread_cpu_ms();
            let t = Instant::now();
            while main_thread_cpu_ms() == before && t.elapsed() < Duration::from_secs(10) {}
            assert!(main_thread_cpu_ms() > before);
            assert!(page_faults() > 0);
        }
    }
}
