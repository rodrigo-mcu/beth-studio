//! Beth Studio (patch 0214): what the process is doing right now, kept in
//! atomics so a watchdog thread can read it while the main thread is stuck,
//! without any lock the main thread may hold.
//!
//! * a *task* is one item of the main thread's queue (`SimpleExecutor`),
//!   known by the source line that spawned it and, for a client request, by
//!   its PDU, pane and byte count;
//! * a *section* is a step that can block (a pipe write, a resize, ...), on
//!   any thread.
//!
//! Nothing here holds terminal contents: only names, ids and counts. Until
//! `enable` is called everything costs one atomic load.

use std::cell::Cell;
use std::panic::Location;
use std::sync::atomic::{AtomicBool, AtomicPtr, AtomicU32, AtomicU64, Ordering::*};
use std::sync::OnceLock;
use std::time::Instant;

macro_rules! ops {
    ($($name:ident => $text:literal,)*) => {
        #[derive(Clone, Copy, Debug, PartialEq, Eq)]
        #[repr(u8)]
        pub enum Op { $($name,)* }
        const OPS: &[(Op, &str)] = &[$((Op::$name, $text),)*];
    };
}

ops! {
    None => "nenhum",
    // requests (PDUs)
    OtherPdu => "outro_pedido",
    WriteToPane => "WriteToPane",
    SendPaste => "SendPaste",
    SendKeyDown => "SendKeyDown",
    SendMouseEvent => "SendMouseEvent",
    Resize => "Resize",
    ListPanes => "ListPanes",
    GetLines => "GetLines",
    GetPaneRenderChanges => "GetPaneRenderChanges",
    GetDimensions => "GetPaneRenderableDimensions",
    GetImageCell => "GetImageCell",
    SearchScrollback => "SearchScrollback",
    EraseScrollback => "EraseScrollback",
    KillPane => "KillPane",
    Spawn => "SpawnV2",
    SplitPane => "SplitPane",
    SetPalette => "SetPalette",
    // steps inside the host
    PtyWriteLock => "espera_mutex_pty",
    PtyQueue => "fila_pty",
    PtyWriteFile => "WriteFile_pty",
    Push => "push_mudancas",
    TermLock => "espera_lock_terminal",
    PerformActions => "aplica_saida",
    PtyResizeLock => "espera_lock_pty",
    ConPtyResize => "ResizePseudoConsole",
    ConPtyCreate => "CreatePseudoConsole",
    CreateProcess => "CreateProcess",
    ProcList => "lista_processos",
    ProcListLock => "espera_lista_processos",
    ThreadSpawn => "cria_thread",
    PushTitle => "titulo",
    PushFolder => "pasta",
    PushLines => "linhas",
    KillTree => "encerra_arvore",
    // patch 0219: off the main thread, on the process watcher
    ProcRefresh => "atualiza_processos",
    ProcSnapshot => "foto_processos",
    ProcRead => "le_processo",
    ParserPipe => "saida_para_parser",
    ClientWrite => "escreve_no_cliente",
    ClientQueue => "fila_do_cliente",
    // the bridge
    BridgeScreen => "tela",
    BridgeStdout => "escreve_para_studio",
    BridgeMove => "move_pane_to_new_tab",
    BridgeScrollback => "scrollback",
    // tests only
    Test => "teste",
}

impl Op {
    pub fn name(self) -> &'static str {
        OPS[self as usize].1
    }
    fn from_u8(n: u8) -> Op {
        OPS.get(n as usize).map_or(Op::None, |(op, _)| *op)
    }
}

static ENABLED: AtomicBool = AtomicBool::new(false);
/// Sections at least this long report their end through the hook.
static SLOW_US: AtomicU64 = AtomicU64::new(u64::MAX);
static HOOK: OnceLock<fn(Done)> = OnceLock::new();

thread_local! {
    static IS_MAIN: Cell<bool> = const { Cell::new(false) };
    static TAG: Cell<Tag> = const { Cell::new(Tag::NONE) };
}

/// Start recording. `hook` must not block: it runs where the section ended.
pub fn enable(slow_ms: u64, hook: fn(Done)) {
    let _ = HOOK.set(hook);
    now_us();
    SLOW_US.store(slow_ms * 1000, Relaxed);
    ENABLED.store(true, Release);
}

/// The calling thread is the one that runs the task queue.
pub fn this_is_the_main_thread() {
    IS_MAIN.with(|m| m.set(true));
}

#[inline]
pub fn enabled() -> bool {
    ENABLED.load(Relaxed)
}

/// Microseconds since the first call in this process; never 0.
pub fn now_us() -> u64 {
    static T0: OnceLock<Instant> = OnceLock::new();
    T0.get_or_init(Instant::now).elapsed().as_micros() as u64 + 1
}

// --- what a task works for ---------------------------------------------------

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct Tag {
    pub op: Op,
    pub pane: Option<u64>,
    pub bytes: u64,
}

impl Tag {
    pub const NONE: Tag = Tag {
        op: Op::None,
        pane: None,
        bytes: 0,
    };
    pub fn new(op: Op, pane: Option<usize>, bytes: usize) -> Tag {
        Tag {
            op,
            pane: pane.map(|p| p as u64),
            bytes: bytes as u64,
        }
    }
}

/// Tasks spawned by this thread until the guard drops carry this tag.
#[must_use]
pub fn tag(op: Op, pane: Option<usize>, bytes: usize) -> TagGuard {
    TagGuard(TAG.with(|t| t.replace(Tag::new(op, pane, bytes))))
}

pub struct TagGuard(Tag);

impl Drop for TagGuard {
    fn drop(&mut self) {
        TAG.with(|t| t.set(self.0));
    }
}

const NO_PANE: u64 = (1 << 56) - 1;

fn pack(op: Op, pane: Option<u64>) -> u64 {
    (op as u64) << 56 | pane.map_or(NO_PANE, |p| p.min(NO_PANE - 1))
}

fn unpack(n: u64) -> (Op, Option<u64>) {
    let pane = n & NO_PANE;
    (
        Op::from_u8((n >> 56) as u8),
        (pane != NO_PANE).then_some(pane),
    )
}

// --- tasks of the main thread ------------------------------------------------

static QUEUED: AtomicU64 = AtomicU64::new(0);
static STARTED: AtomicU64 = AtomicU64::new(0);
static TASK_SINCE: AtomicU64 = AtomicU64::new(0);
static TASK_LOC: AtomicPtr<Location<'static>> = AtomicPtr::new(std::ptr::null_mut());
static TASK_OP: AtomicU64 = AtomicU64::new(0);
static TASK_BYTES: AtomicU64 = AtomicU64::new(0);

pub(crate) fn task_queued() {
    QUEUED.fetch_add(1, Relaxed);
}

/// Around one item of the queue. Only the main thread calls it.
pub(crate) struct TaskRun(u64);

impl TaskRun {
    pub(crate) fn begin() -> Self {
        STARTED.fetch_add(1, Relaxed);
        if !enabled() {
            return TaskRun(0);
        }
        let now = now_us();
        TASK_LOC.store(std::ptr::null_mut(), Relaxed);
        TASK_OP.store(pack(Op::None, None), Relaxed);
        TASK_BYTES.store(0, Relaxed);
        TASK_SINCE.store(now, Release);
        TaskRun(now)
    }
}

impl Drop for TaskRun {
    fn drop(&mut self) {
        if self.0 != 0 {
            TASK_SINCE.store(0, Release);
            account(
                TASK_LOC.load(Relaxed),
                now_us().saturating_sub(self.0),
            );
        }
    }
}

/// Where a future was spawned from, and for what.
#[derive(Clone, Copy)]
pub(crate) struct Origin {
    loc: &'static Location<'static>,
    tag: Tag,
}

impl Origin {
    pub(crate) fn new(loc: &'static Location<'static>) -> Self {
        Origin {
            loc,
            tag: TAG.with(|t| t.get()),
        }
    }

    /// The main thread is about to poll that future. Tasks it spawns while
    /// polled inherit the tag.
    pub(crate) fn enter(&self) -> Option<TagGuard> {
        if !enabled() || !IS_MAIN.with(|m| m.get()) {
            return None;
        }
        TASK_OP.store(pack(self.tag.op, self.tag.pane), Relaxed);
        TASK_BYTES.store(self.tag.bytes, Relaxed);
        TASK_LOC.store(self.loc as *const _ as *mut _, Relaxed);
        Some(TagGuard(TAG.with(|t| t.replace(self.tag))))
    }
}

pub struct TaskState {
    /// 0 when the main thread waits for work.
    pub since_us: u64,
    pub place: String,
    pub tag: Tag,
    /// Tasks started since the process began, and waiting now.
    pub started: u64,
    pub queued: u64,
}

pub fn task_state() -> TaskState {
    let started = STARTED.load(Relaxed);
    let (op, pane) = unpack(TASK_OP.load(Relaxed));
    TaskState {
        since_us: TASK_SINCE.load(Acquire),
        place: place(TASK_LOC.load(Relaxed)),
        tag: Tag {
            op,
            pane,
            bytes: TASK_BYTES.load(Relaxed),
        },
        started,
        queued: QUEUED.load(Relaxed).saturating_sub(started),
    }
}

/// `file.rs:line`, without folders (they can name the build machine's user).
fn place(loc: *const Location<'static>) -> String {
    // Only `&'static Location`s are ever stored.
    match unsafe { loc.as_ref() } {
        Some(l) => {
            let file = l.file().rsplit(['/', '\\']).next().unwrap_or("?");
            format!("{file}:{}", l.line())
        }
        None => "outra".to_string(),
    }
}

// --- time per origin ---------------------------------------------------------

const PLACES: usize = 128;

struct PlaceTime {
    loc: AtomicPtr<Location<'static>>,
    us: AtomicU64,
    runs: AtomicU64,
}

static TIMES: [PlaceTime; PLACES] = [const {
    PlaceTime {
        loc: AtomicPtr::new(std::ptr::null_mut()),
        us: AtomicU64::new(0),
        runs: AtomicU64::new(0),
    }
}; PLACES];

/// Written by the main thread only.
fn account(loc: *mut Location<'static>, us: u64) {
    if loc.is_null() {
        return;
    }
    let start = (loc as usize >> 3) % PLACES;
    for i in 0..8 {
        let slot = &TIMES[(start + i) % PLACES];
        let cur = slot.loc.load(Relaxed);
        if cur.is_null() {
            slot.loc.store(loc, Release);
        } else if cur != loc {
            continue;
        }
        slot.us.fetch_add(us, Relaxed);
        slot.runs.fetch_add(1, Relaxed);
        return;
    }
}

/// A copy of the totals per origin, to subtract later.
#[derive(Clone)]
pub struct Times(Vec<(u64, u64)>);

pub fn times() -> Times {
    Times(
        TIMES
            .iter()
            .map(|t| (t.us.load(Relaxed), t.runs.load(Relaxed)))
            .collect(),
    )
}

impl Times {
    /// The origins that used most time since `before`: place, microseconds,
    /// runs.
    pub fn top_since(&self, before: &Times, n: usize) -> Vec<(String, u64, u64)> {
        let mut v: Vec<_> = (0..PLACES)
            .map(|i| {
                (
                    i,
                    self.0[i].0.saturating_sub(before.0[i].0),
                    self.0[i].1.saturating_sub(before.0[i].1),
                )
            })
            .filter(|(_, us, _)| *us >= 1000)
            .collect();
        v.sort_by(|a, b| b.1.cmp(&a.1));
        v.truncate(n);
        v.into_iter()
            .map(|(i, us, runs)| (place(TIMES[i].loc.load(Acquire)), us, runs))
            .collect()
    }
}

// --- sections ----------------------------------------------------------------

const SLOTS: usize = 128;
const FILLING: u64 = 1;

struct Slot {
    /// 0 free, `FILLING` being filled, else the generation (always > 1).
    gen: AtomicU64,
    op: AtomicU64,
    bytes: AtomicU64,
    since: AtomicU64,
    main: AtomicBool,
}

static TABLE: [Slot; SLOTS] = [const {
    Slot {
        gen: AtomicU64::new(0),
        op: AtomicU64::new(0),
        bytes: AtomicU64::new(0),
        since: AtomicU64::new(0),
        main: AtomicBool::new(false),
    }
}; SLOTS];
static GEN: AtomicU64 = AtomicU64::new(FILLING + 1);
static HINT: AtomicU32 = AtomicU32::new(0);

/// Ends when dropped.
#[must_use]
pub struct Section {
    slot: usize,
    gen: u64,
    since: u64,
    tag: Tag,
    main: bool,
}

/// A finished section that took at least the limit given to `enable`.
pub struct Done {
    /// 0 when it never was a section (see `report_if_slow`).
    pub gen: u64,
    pub tag: Tag,
    pub us: u64,
    /// When it ended (`now_us`).
    pub end_us: u64,
    pub main: bool,
}

/// Test builds only (`freeze-test`, never in a release): how long creating a
/// terminal and each write to one pane take, set by `host_freeze::test_hook`.
#[cfg(feature = "freeze-test")]
pub static TEST_CREATE_MS: AtomicU64 = AtomicU64::new(0);
#[cfg(feature = "freeze-test")]
pub static TEST_WRITE_MS: AtomicU64 = AtomicU64::new(0);
/// Pane id + 1; 0 is none.
#[cfg(feature = "freeze-test")]
pub static TEST_WRITE_PANE: AtomicU64 = AtomicU64::new(0);

#[cfg(not(feature = "freeze-test"))]
#[inline(always)]
pub fn test_delay(_op: Op, _pane: Option<usize>) {}

#[cfg(feature = "freeze-test")]
pub fn test_delay(op: Op, pane: Option<usize>) {
    let ms = match op {
        Op::ConPtyCreate => TEST_CREATE_MS.load(SeqCst),
        Op::PtyWriteFile if pane.map(|p| p as u64 + 1) == Some(TEST_WRITE_PANE.load(SeqCst)) => {
            TEST_WRITE_MS.load(SeqCst)
        }
        _ => 0,
    };
    if ms > 0 {
        std::thread::sleep(std::time::Duration::from_millis(ms));
    }
}

/// A step that may block this thread.
pub fn section(op: Op, pane: Option<usize>, bytes: usize) -> Section {
    start(op, pane, bytes, IS_MAIN.with(|m| m.get()))
}

/// A step that awaits: the thread goes on with other work meanwhile.
pub fn async_section(op: Op, pane: Option<usize>, bytes: usize) -> Section {
    start(op, pane, bytes, false)
}

fn start(op: Op, pane: Option<usize>, bytes: usize, main: bool) -> Section {
    let tag = Tag::new(op, pane, bytes);
    let mut s = Section {
        slot: SLOTS,
        gen: 0,
        since: 0,
        tag,
        main,
    };
    if !enabled() {
        return s;
    }
    s.since = now_us();
    let first = HINT.fetch_add(1, Relaxed) as usize;
    for i in 0..SLOTS {
        let at = first.wrapping_add(i) % SLOTS;
        let slot = &TABLE[at];
        if slot.gen.load(Relaxed) == 0
            && slot
                .gen
                .compare_exchange(0, FILLING, Acquire, Relaxed)
                .is_ok()
        {
            s.slot = at;
            s.gen = GEN.fetch_add(1, Relaxed);
            slot.op.store(pack(op, tag.pane), Relaxed);
            slot.bytes.store(tag.bytes, Relaxed);
            slot.since.store(s.since, Relaxed);
            slot.main.store(main, Relaxed);
            slot.gen.store(s.gen, Release);
            break;
        }
    }
    s
}

impl Drop for Section {
    fn drop(&mut self) {
        if let Some(slot) = TABLE.get(self.slot) {
            slot.gen.store(0, Release);
        }
        if self.since == 0 {
            return;
        }
        let us = now_us().saturating_sub(self.since);
        if us >= SLOW_US.load(Relaxed) {
            report(self.gen, self.tag, us, self.main);
        }
    }
}

fn report(gen: u64, tag: Tag, us: u64, main: bool) {
    if let Some(hook) = HOOK.get() {
        hook(Done {
            gen,
            tag,
            us,
            end_us: now_us(),
            main,
        });
    }
}

/// A delay measured elsewhere (time waiting in a queue, say).
pub fn report_if_slow(op: Op, pane: Option<usize>, bytes: usize, us: u64) {
    if enabled() && us >= SLOW_US.load(Relaxed) {
        report(0, Tag::new(op, pane, bytes), us, false);
    }
}

/// A section still open.
pub struct Open {
    pub gen: u64,
    pub tag: Tag,
    pub since_us: u64,
    pub main: bool,
}

/// Sections open for at least `min_us`, oldest first.
pub fn open_sections(min_us: u64) -> Vec<Open> {
    let now = now_us();
    let mut out = vec![];
    for slot in &TABLE {
        let gen = slot.gen.load(Acquire);
        if gen <= FILLING {
            continue;
        }
        let since_us = slot.since.load(Relaxed);
        let (op, pane) = unpack(slot.op.load(Relaxed));
        let bytes = slot.bytes.load(Relaxed);
        let main = slot.main.load(Relaxed);
        std::sync::atomic::fence(Acquire);
        if slot.gen.load(Relaxed) == gen && now.saturating_sub(since_us) >= min_us {
            out.push(Open {
                gen,
                tag: Tag { op, pane, bytes },
                since_us,
                main,
            });
        }
    }
    out.sort_by_key(|o| o.since_us);
    out
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::Mutex;
    use std::time::Duration;

    static DONE: Mutex<Vec<(Op, Option<u64>, u64, bool)>> = Mutex::new(Vec::new());

    fn hook(d: Done) {
        DONE.lock()
            .unwrap()
            .push((d.tag.op, d.tag.pane, d.us, d.main));
    }

    #[test]
    fn names_and_packing() {
        for (i, (op, _)) in OPS.iter().enumerate() {
            assert_eq!(*op as usize, i);
            assert_eq!(unpack(pack(*op, Some(7))), (*op, Some(7)));
        }
        assert_eq!(unpack(pack(Op::Resize, None)), (Op::Resize, None));
        assert_eq!(unpack(pack(Op::Resize, Some(0))), (Op::Resize, Some(0)));
        assert_eq!(unpack(pack(Op::Resize, Some(1))), (Op::Resize, Some(1)));
    }

    // One test: the state is global.
    #[test]
    fn a_stuck_task_is_visible_while_it_runs() {
        enable(50, hook);
        let exec = crate::spawn::SimpleExecutor::new();
        let seen = std::thread::spawn(|| {
            for _ in 0..400 {
                let t = task_state();
                let open = open_sections(20_000);
                if let (true, Some(step)) = (t.since_us != 0, open.iter().filter(|o| o.main).last())
                {
                    return (t.place, t.tag, step.tag.op);
                }
                std::thread::sleep(Duration::from_millis(5));
            }
            panic!("never seen");
        });
        this_is_the_main_thread();
        let before = times();
        {
            let _t = tag(Op::WriteToPane, Some(3), 42);
            crate::spawn::spawn_into_main_thread(async {
                let _s = section(Op::PtyWriteFile, Some(3), 42);
                std::thread::sleep(Duration::from_millis(300));
            })
            .detach();
        }
        assert_eq!(task_state().queued, 1);
        exec.tick().unwrap();
        let (place, tag, step) = seen.join().unwrap();
        assert!(place.starts_with("busy.rs:"), "{}", place);
        assert_eq!(tag, Tag::new(Op::WriteToPane, Some(3), 42));
        assert_eq!(step, Op::PtyWriteFile);
        assert_eq!(task_state().since_us, 0);
        assert_eq!(task_state().queued, 0);
        assert!(open_sections(0).is_empty());
        let top = times().top_since(&before, 3);
        assert!(top[0].0.starts_with("busy.rs:") && top[0].1 >= 290_000 && top[0].2 == 1);
        assert!(DONE
            .lock()
            .unwrap()
            .iter()
            .any(|d| d.0 == Op::PtyWriteFile && d.1 == Some(3) && d.2 >= 290_000 && d.3));
    }
}
