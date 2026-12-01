// wtinator::host_diag — patch 0212.
//
// What the host records about itself, so that a host that disappears leaves a
// reason: exits, native faults, session end, panics, a heartbeat with
// resources, and the notes of `mux::lifelog`. Everything goes to
// `host-life.log`. Nothing here changes what the host does.

#![allow(unsafe_code)]

use crate::host::{life_stamp, note_life, write_life};
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::mpsc::{sync_channel, SyncSender};
use std::sync::OnceLock;
use std::time::{Duration, Instant};

static QUEUE: OnceLock<SyncSender<(String, String)>> = OnceLock::new();
static DROPPED: AtomicU64 = AtomicU64::new(0);
static MAIN_LAG_MAX_MS: AtomicU64 = AtomicU64::new(0);
static MAIN_PING_OUT: AtomicBool = AtomicBool::new(false);
static PING_SENT_MS: AtomicU64 = AtomicU64::new(0);
/// Patch 0213: when `start` ran, for the uptime in the exit line.
static STARTED: OnceLock<Instant> = OnceLock::new();

/// Start everything. Called once, right after the host becomes the owner.
pub fn start() {
    let _ = STARTED.set(Instant::now());
    let (tx, rx) = sync_channel::<(String, String)>(1024);
    let _ = QUEUE.set(tx);
    // The disk is touched here only: the main thread just queues.
    let _ = std::thread::Builder::new()
        .name("bethstudio-host-log".into())
        .spawn(move || {
            while let Ok(first) = rx.recv() {
                let mut lines = vec![first];
                while lines.len() < 256 {
                    match rx.try_recv() {
                        Ok(line) => lines.push(line),
                        Err(_) => break,
                    }
                }
                let lost = DROPPED.swap(0, Ordering::Relaxed);
                if lost > 0 {
                    lines.push((
                        life_stamp(),
                        format!("log queue was full; {lost} note(s) lost"),
                    ));
                }
                write_life(&lines);
            }
        });
    mux::lifelog::set_sink(queue_note);
    set_panic_hook();
    #[cfg(windows)]
    native::start();
    // Patch 0214: freeze.log.
    crate::host_freeze::start();
}

/// Queue a line; never blocks.
fn queue_note(message: String) {
    if let Some(tx) = QUEUE.get() {
        if tx.try_send((life_stamp(), message)).is_err() {
            DROPPED.fetch_add(1, Ordering::Relaxed);
        }
    }
}

/// The host is about to end through a known path.
pub fn note_exit(reason: &str) {
    let up = STARTED.get().map(|t| t.elapsed());
    let dropped = DROPPED.load(Ordering::Relaxed);
    note_life(&format!("host exiting: {reason}{}", exit_suffix(up, dropped)));
    exit_explained();
}

/// Patch 0213: uptime and notes still lost when the host ends.
fn exit_suffix(up: Option<Duration>, dropped: u64) -> String {
    let mut out = String::new();
    if let Some(up) = up {
        let secs = up.as_secs();
        out.push_str(&format!(
            " (up {}h{:02}m{:02}s",
            secs / 3600,
            (secs / 60) % 60,
            secs % 60
        ));
        if dropped > 0 {
            out.push_str(&format!(", {dropped} note(s) lost"));
        }
        out.push(')');
    }
    out
}

/// The reason is already in the log.
pub fn exit_explained() {
    #[cfg(windows)]
    native::exit_explained();
}

fn set_panic_hook() {
    let prev = std::panic::take_hook();
    std::panic::set_hook(Box::new(move |info| {
        static PANICS: AtomicU64 = AtomicU64::new(0);
        let n = PANICS.fetch_add(1, Ordering::Relaxed);
        let text = info
            .payload()
            .downcast_ref::<&str>()
            .map(|s| s.to_string())
            .or_else(|| info.payload().downcast_ref::<String>().cloned())
            .unwrap_or_else(|| "(no message)".to_string());
        let place = info
            .location()
            .map(|l| format!("{}:{}:{}", l.file(), l.line(), l.column()))
            .unwrap_or_default();
        let thread = std::thread::current();
        note_life(&format!(
            "panic: thread '{}' at {place}: {}",
            thread.name().unwrap_or("?"),
            mux::lifelog::redact(&text)
        ));
        // A loop of panics must not turn into a loop of stack walks.
        if n < 20 {
            note_life(&format!("panic backtrace: {}", short_backtrace()));
        }
        prev(info);
    }));
}

/// Return addresses as `module+offset`, which do not depend on ASLR.
fn short_backtrace() -> String {
    #[cfg(windows)]
    {
        native::backtrace_here()
    }
    #[cfg(not(windows))]
    {
        let text = std::backtrace::Backtrace::force_capture().to_string();
        let names: Vec<_> = text
            .lines()
            .map(str::trim)
            .filter(|l| !l.starts_with("at "))
            .take(32)
            .collect();
        names.join(" | ")
    }
}

/// Every second (patch 0214): how long the main thread takes to run an empty
/// task. Sent by a thread that does nothing else.
pub(crate) fn ping_main_thread() {
    if MAIN_PING_OUT.load(Ordering::Acquire) {
        return;
    }
    let sent = now_ms();
    PING_SENT_MS.store(sent, Ordering::Relaxed);
    MAIN_PING_OUT.store(true, Ordering::Release);
    promise::spawn::spawn_into_main_thread(async move {
        MAIN_LAG_MAX_MS.fetch_max(now_ms().saturating_sub(sent), Ordering::Relaxed);
        MAIN_PING_OUT.store(false, Ordering::Release);
    })
    .detach();
}

/// Patch 0214: how long the ping now out has been waiting.
pub(crate) fn ping_waiting_ms() -> u64 {
    let sent = PING_SENT_MS.load(Ordering::Relaxed);
    if MAIN_PING_OUT.load(Ordering::Acquire) {
        now_ms().saturating_sub(sent)
    } else {
        0
    }
}

fn now_ms() -> u64 {
    static T0: OnceLock<Instant> = OnceLock::new();
    T0.get_or_init(Instant::now).elapsed().as_millis() as u64
}

/// Largest delay since the last call; a ping still waiting counts too.
fn take_main_lag() -> String {
    let max = MAIN_LAG_MAX_MS.swap(0, Ordering::Relaxed);
    if MAIN_PING_OUT.load(Ordering::Acquire) {
        let waiting = now_ms().saturating_sub(PING_SENT_MS.load(Ordering::Relaxed));
        if waiting > max.max(50) {
            return format!("{waiting}+");
        }
    }
    max.to_string()
}

/// The heartbeat thread body: one line a minute, as before, with resources.
pub fn heartbeat_loop() {
    loop {
        std::thread::sleep(Duration::from_secs(60));
        // Patch 0214: the list may be locked by a stuck main thread; the
        // heartbeat goes on and says so.
        let wait = Duration::from_millis(500);
        let panes = match mux::Mux::try_get_within(wait).map(|m| m.count_panes_within(wait)) {
            Some(Some(n)) => n.to_string(),
            _ => "? (lista travada)".to_string(),
        };
        #[cfg(windows)]
        let res = native::resources();
        #[cfg(not(windows))]
        let res = "";
        note_life(&format!(
            "alive panes={panes} main_lag_ms={} clients={} connects={}{res}",
            take_main_lag(),
            mux::lifelog::CLIENTS.load(Ordering::Relaxed),
            mux::lifelog::ACCEPTED.swap(0, Ordering::Relaxed),
        ));
        #[cfg(windows)]
        native::refresh();
    }
}

#[cfg(windows)]
pub(crate) mod native {
    use super::*;
    use std::sync::atomic::{AtomicIsize, AtomicPtr, AtomicU32, AtomicUsize};
    use windows_sys::Win32::Foundation::{
        CloseHandle, HANDLE, HMODULE, HWND, INVALID_HANDLE_VALUE, LPARAM, LRESULT, WPARAM,
    };
    use windows_sys::Win32::Storage::FileSystem::{
        CreateFileW, WriteFile, FILE_APPEND_DATA, FILE_ATTRIBUTE_NORMAL, FILE_SHARE_DELETE,
        FILE_SHARE_READ, FILE_SHARE_WRITE, OPEN_ALWAYS,
    };
    use windows_sys::Win32::System::Console::SetConsoleCtrlHandler;
    use windows_sys::Win32::System::Diagnostics::Debug::{
        RtlCaptureStackBackTrace, SetUnhandledExceptionFilter, CONTEXT, EXCEPTION_POINTERS,
    };
    use windows_sys::Win32::System::Diagnostics::ToolHelp::{
        CreateToolhelp32Snapshot, Process32FirstW, Process32NextW, PROCESSENTRY32W,
        TH32CS_SNAPPROCESS,
    };
    use windows_sys::Win32::System::LibraryLoader::GetModuleHandleW;
    use windows_sys::Win32::System::Memory::{VirtualQuery, MEMORY_BASIC_INFORMATION};
    use windows_sys::Win32::System::ProcessStatus::{
        K32EnumProcessModules, K32GetModuleBaseNameW, K32GetPerformanceInfo,
        K32GetProcessMemoryInfo, PERFORMANCE_INFORMATION, PROCESS_MEMORY_COUNTERS,
        PROCESS_MEMORY_COUNTERS_EX,
    };
    use windows_sys::Win32::System::Threading::{
        GetCurrentProcess, GetCurrentProcessId, GetCurrentThreadId, GetGuiResources,
        GetProcessHandleCount,
    };
    use windows_sys::Win32::UI::WindowsAndMessaging::{
        CreateWindowExW, DefWindowProcW, DispatchMessageW, GetMessageW, RegisterClassW, MSG,
        WM_ENDSESSION, WM_QUERYENDSESSION, WNDCLASSW, WS_POPUP,
    };

    pub fn start() {
        refresh();
        unsafe {
            let prev = SetUnhandledExceptionFilter(Some(on_unhandled));
            PREV_FILTER.store(prev.map(|f| f as usize).unwrap_or(0), Ordering::Release);
            SetConsoleCtrlHandler(Some(on_console), 1);
        }
        ARMED.store(true, Ordering::Release);
        let _ = std::thread::Builder::new()
            .name("bethstudio-host-session".into())
            .spawn(session_window);
    }

    // --- raw log line -----------------------------------------------------
    //
    // Used when the process may be broken: no allocation, no lock, no path
    // lookup. The handle is opened ahead of time and reopened every minute,
    // after a possible rotation of the file.

    static LOG: AtomicIsize = AtomicIsize::new(0);
    static ARMED: AtomicBool = AtomicBool::new(false);
    static EXPLAINED: AtomicBool = AtomicBool::new(false);

    pub fn exit_explained() {
        EXPLAINED.store(true, Ordering::Release);
    }

    pub fn refresh() {
        if let Some(path) = crate::host::life_log_path() {
            let wide: Vec<u16> = path
                .to_string_lossy()
                .encode_utf16()
                .chain(std::iter::once(0))
                .collect();
            let h = unsafe {
                CreateFileW(
                    wide.as_ptr(),
                    FILE_APPEND_DATA,
                    FILE_SHARE_READ | FILE_SHARE_WRITE | FILE_SHARE_DELETE,
                    std::ptr::null(),
                    OPEN_ALWAYS,
                    FILE_ATTRIBUTE_NORMAL,
                    std::ptr::null_mut(),
                )
            };
            if h != INVALID_HANDLE_VALUE {
                let old = LOG.swap(h as isize, Ordering::AcqRel);
                if old != 0 {
                    unsafe { CloseHandle(old as HANDLE) };
                }
            }
        }
        refresh_modules();
    }

    /// A fixed buffer written without `format!`.
    pub(crate) struct Raw {
        buf: [u8; 1400],
        len: usize,
    }

    impl Raw {
        pub(crate) fn new() -> Self {
            Raw {
                buf: [0; 1400],
                len: 0,
            }
        }
        /// The stamp, pid and role every line of the file starts with.
        fn head(&mut self) -> &mut Self {
            use windows_sys::Win32::System::SystemInformation::GetLocalTime;
            let mut st = unsafe { std::mem::zeroed() };
            unsafe { GetLocalTime(&mut st) };
            self.dec(st.wYear as u64, 4).str("-");
            self.dec(st.wMonth as u64, 2).str("-");
            self.dec(st.wDay as u64, 2).str(" ");
            self.dec(st.wHour as u64, 2).str(":");
            self.dec(st.wMinute as u64, 2).str(":");
            self.dec(st.wSecond as u64, 2).str(".");
            self.dec(st.wMilliseconds as u64, 3).str(" pid=");
            self.dec(unsafe { GetCurrentProcessId() } as u64, 1)
                .str(" host ")
        }
        fn byte(&mut self, b: u8) {
            if let Some(slot) = self.buf.get_mut(self.len) {
                *slot = b;
                self.len += 1;
            }
        }
        pub(crate) fn str(&mut self, s: &str) -> &mut Self {
            for b in s.bytes() {
                self.byte(b);
            }
            self
        }
        pub(crate) fn dec(&mut self, mut n: u64, width: usize) -> &mut Self {
            let mut d = [0u8; 20];
            let mut i = 20;
            while n > 0 || 20 - i < width.max(1) {
                i -= 1;
                d[i] = b'0' + (n % 10) as u8;
                n /= 10;
            }
            for b in &d[i..] {
                self.byte(*b);
            }
            self
        }
        pub(crate) fn hex(&mut self, n: u64) -> &mut Self {
            self.str("0x");
            let mut started = false;
            for shift in (0..16).rev() {
                let d = ((n >> (shift * 4)) & 15) as usize;
                if d != 0 || started || shift == 0 {
                    started = true;
                    self.byte(b"0123456789ABCDEF"[d]);
                }
            }
            self
        }
        /// `module+0xoffset` of a code address.
        fn addr(&mut self, addr: usize) -> &mut Self {
            let base = alloc_base(addr);
            let table = unsafe { MODULES.load(Ordering::Acquire).as_ref() };
            let module = table.and_then(|t| t.iter().find(|m| m.base == base && base != 0));
            match module {
                Some(m) => self.str(&m.name).str("+").hex((addr - base) as u64),
                None => self.str("?+").hex(addr as u64),
            }
        }
        pub(crate) fn text(&self) -> &str {
            std::str::from_utf8(&self.buf[..self.len]).unwrap_or("")
        }
        fn flush(&mut self) {
            self.len = self.len.min(self.buf.len() - 1);
            self.byte(b'\n');
            let h = LOG.load(Ordering::Acquire);
            if h != 0 {
                let mut wrote = 0;
                unsafe {
                    WriteFile(
                        h as HANDLE,
                        self.buf.as_ptr(),
                        self.len as u32,
                        &mut wrote,
                        std::ptr::null_mut(),
                    )
                };
            }
            self.len = 0;
        }
    }

    // --- modules ----------------------------------------------------------

    struct Module {
        base: usize,
        name: String,
    }
    static MODULES: AtomicPtr<Vec<Module>> = AtomicPtr::new(std::ptr::null_mut());

    fn refresh_modules() {
        let mut handles: [HMODULE; 256] = [std::ptr::null_mut(); 256];
        let mut need = 0u32;
        let size = std::mem::size_of_val(&handles) as u32;
        let me = unsafe { GetCurrentProcess() };
        if unsafe { K32EnumProcessModules(me, handles.as_mut_ptr(), size, &mut need) } == 0 {
            return;
        }
        let n = (need as usize / std::mem::size_of::<HMODULE>()).min(handles.len());
        if let Some(cur) = unsafe { MODULES.load(Ordering::Acquire).as_ref() } {
            if cur.len() == n && cur.iter().zip(&handles).all(|(m, h)| m.base == *h as usize) {
                return;
            }
        }
        let list: Vec<_> = handles[..n]
            .iter()
            .map(|h| {
                let mut name = [0u16; 64];
                let len = unsafe { K32GetModuleBaseNameW(me, *h, name.as_mut_ptr(), 64) };
                Module {
                    base: *h as usize,
                    name: String::from_utf16_lossy(&name[..len as usize]),
                }
            })
            .collect();
        // The old table is leaked on purpose: a fault handler may be reading
        // it. The modules of the host change a handful of times in its life.
        MODULES.store(Box::into_raw(Box::new(list)), Ordering::Release);
    }

    fn alloc_base(addr: usize) -> usize {
        let mut info: MEMORY_BASIC_INFORMATION = unsafe { std::mem::zeroed() };
        let size = std::mem::size_of::<MEMORY_BASIC_INFORMATION>();
        if unsafe { VirtualQuery(addr as _, &mut info, size) } == 0 {
            0
        } else {
            info.AllocationBase as usize
        }
    }

    pub fn backtrace_here() -> String {
        let mut frames = [std::ptr::null_mut(); 32];
        let n =
            unsafe { RtlCaptureStackBackTrace(1, 32, frames.as_mut_ptr(), std::ptr::null_mut()) };
        let mut raw = Raw::new();
        for f in &frames[..n as usize] {
            raw.addr(*f as usize).str(" ");
        }
        raw.text().to_string()
    }

    // --- native faults ----------------------------------------------------

    static PREV_FILTER: AtomicUsize = AtomicUsize::new(0);
    static IN_FAULT: AtomicU32 = AtomicU32::new(0);

    struct FaultScratch(std::cell::UnsafeCell<std::mem::MaybeUninit<(Raw, CONTEXT)>>);
    // Guarded by IN_FAULT: only the first faulting thread uses it.
    unsafe impl Sync for FaultScratch {}
    static SCRATCH: FaultScratch =
        FaultScratch(std::cell::UnsafeCell::new(std::mem::MaybeUninit::zeroed()));

    /// Only for exceptions nobody handled; the process is ending. Writes the
    /// line and hands the exception on unchanged, so Windows Error Reporting
    /// does whatever it would have done. Buffers are static: after a stack
    /// overflow there are only a few KB of stack left.
    unsafe extern "system" fn on_unhandled(info: *const EXCEPTION_POINTERS) -> i32 {
        if IN_FAULT.swap(1, Ordering::AcqRel) == 0 && !info.is_null() {
            unsafe { report_fault(info) };
        }
        let prev = PREV_FILTER.load(Ordering::Acquire);
        if prev != 0 {
            let f: unsafe extern "system" fn(*const EXCEPTION_POINTERS) -> i32 =
                unsafe { std::mem::transmute(prev) };
            return unsafe { f(info) };
        }
        0 // EXCEPTION_CONTINUE_SEARCH
    }

    #[inline(never)]
    unsafe fn report_fault(info: *const EXCEPTION_POINTERS) {
        let (raw, ctx) = unsafe { (*SCRATCH.0.get()).assume_init_mut() };
        raw.len = 0;
        let rec = unsafe { &*(*info).ExceptionRecord };
        let code = rec.ExceptionCode as u32;
        raw.head()
            .str("NATIVE FAULT ")
            .hex(code as u64)
            .str(match code {
                0xC000_0005 => " (access violation)",
                0xC000_00FD => " (stack overflow)",
                0xC000_0017 => " (out of memory)",
                0xC000_001D => " (illegal instruction)",
                0xC000_0006 => " (in-page error)",
                0xC000_0094 => " (integer divide by zero)",
                0xE06D_7363 => " (C++ exception or Rust panic across FFI)",
                _ => "",
            });
        raw.str(" at ").addr(rec.ExceptionAddress as usize);
        raw.str(" thread ")
            .dec(unsafe { GetCurrentThreadId() } as u64, 1);
        if (code == 0xC000_0005 || code == 0xC000_0006) && rec.NumberParameters >= 2 {
            raw.str(match rec.ExceptionInformation[0] {
                0 => " reading ",
                1 => " writing ",
                _ => " executing ",
            });
            raw.hex(rec.ExceptionInformation[1] as u64);
        }
        raw.str("; host ending");
        raw.flush();
        EXPLAINED.store(true, Ordering::Release);

        // The callers. A second fault here ends the process with the first
        // line already on disk.
        #[cfg(target_arch = "x86_64")]
        unsafe {
            use windows_sys::Win32::System::Diagnostics::Debug::{
                RtlLookupFunctionEntry, RtlVirtualUnwind, UNW_FLAG_NHANDLER,
            };
            if (*info).ContextRecord.is_null() {
                return;
            }
            std::ptr::copy_nonoverlapping((*info).ContextRecord, ctx, 1);
            raw.head().str("NATIVE FAULT stack: ");
            for _ in 0..24 {
                let rip = ctx.Rip;
                if rip == 0 {
                    break;
                }
                raw.addr(rip as usize).str(" ");
                let mut base = Default::default();
                let func = RtlLookupFunctionEntry(rip, &mut base, std::ptr::null_mut());
                if func.is_null() {
                    // a leaf: its return address is on the top of the stack
                    let rsp = ctx.Rsp as usize;
                    if rsp & 7 != 0 || alloc_base(rsp) == 0 {
                        break;
                    }
                    ctx.Rip = *(rsp as *const u64);
                    ctx.Rsp += 8;
                    continue;
                }
                let mut data = std::ptr::null_mut();
                let mut frame = Default::default();
                RtlVirtualUnwind(
                    UNW_FLAG_NHANDLER,
                    base,
                    rip,
                    func,
                    ctx,
                    &mut data,
                    &mut frame,
                    std::ptr::null_mut(),
                );
            }
            raw.flush();
        }
        #[cfg(not(target_arch = "x86_64"))]
        let _ = ctx;
    }

    // --- process exit -----------------------------------------------------

    /// Runs when the process ends through ExitProcess, whoever called it
    /// (a library too). Not for TerminateProcess or a fast fail.
    unsafe extern "system" fn on_detach(_h: HANDLE, reason: u32, _r: *mut std::ffi::c_void) {
        const DLL_PROCESS_DETACH: u32 = 0;
        if reason == DLL_PROCESS_DETACH
            && ARMED.load(Ordering::Acquire)
            && !EXPLAINED.load(Ordering::Acquire)
        {
            let mut raw = Raw::new();
            raw.head()
                .str("ExitProcess called with no reason recorded above; thread ")
                .dec(unsafe { GetCurrentThreadId() } as u64, 1)
                .str("; host ending");
            raw.flush();
        }
    }

    #[used]
    #[link_section = ".CRT$XLY"]
    static ON_DETACH: unsafe extern "system" fn(HANDLE, u32, *mut std::ffi::c_void) = on_detach;

    // --- console and session end -----------------------------------------

    unsafe extern "system" fn on_console(kind: u32) -> i32 {
        note_life(match kind {
            0 => "console event: Ctrl+C",
            1 => "console event: Ctrl+Break",
            2 => "console event: console window closed (CTRL_CLOSE)",
            5 => "console event: user logging off",
            6 => "console event: system shutting down",
            _ => "console event: unknown",
        });
        0 // not handled: the default action follows, as before
    }

    /// The host has no console, so Windows announces logoff and shutdown only
    /// to its windows: an invisible one, on its own thread.
    fn session_window() {
        let class: Vec<u16> = "BethStudioHostSession\0".encode_utf16().collect();
        unsafe {
            let instance = GetModuleHandleW(std::ptr::null());
            let wc = WNDCLASSW {
                lpfnWndProc: Some(session_proc),
                hInstance: instance,
                lpszClassName: class.as_ptr(),
                ..std::mem::zeroed()
            };
            if RegisterClassW(&wc) == 0 {
                return;
            }
            let hwnd = CreateWindowExW(
                0,
                class.as_ptr(),
                class.as_ptr(),
                WS_POPUP, // never shown
                0,
                0,
                0,
                0,
                std::ptr::null_mut(),
                std::ptr::null_mut(),
                instance,
                std::ptr::null(),
            );
            if hwnd.is_null() {
                return;
            }
            let mut msg: MSG = std::mem::zeroed();
            while GetMessageW(&mut msg, std::ptr::null_mut(), 0, 0) > 0 {
                DispatchMessageW(&msg);
            }
        }
    }

    unsafe extern "system" fn session_proc(h: HWND, msg: u32, w: WPARAM, l: LPARAM) -> LRESULT {
        match msg {
            WM_QUERYENDSESSION => {
                note_life(&format!(
                    "Windows asks to end the session ({})",
                    session_reason(l)
                ));
                1
            }
            WM_ENDSESSION => {
                note_life(&format!(
                    "Windows session {} ({})",
                    if w != 0 {
                        "is ending; the host will be ended"
                    } else {
                        "end was cancelled"
                    },
                    session_reason(l)
                ));
                if w != 0 {
                    exit_explained();
                }
                0
            }
            _ => unsafe { DefWindowProcW(h, msg, w, l) },
        }
    }

    pub(crate) fn session_reason(l: LPARAM) -> &'static str {
        let l = l as u32;
        if l & 0x8000_0000 != 0 {
            "logoff"
        } else if l & 0x1 != 0 {
            "an installer wants the file"
        } else if l & 0x4000_0000 != 0 {
            "critical"
        } else {
            "shutdown or restart"
        }
    }

    // --- resources --------------------------------------------------------

    /// One process snapshot, once a minute, on the heartbeat thread.
    pub fn resources() -> String {
        const MB: usize = 1024 * 1024;
        let me = unsafe { GetCurrentProcess() };
        let mut mem: PROCESS_MEMORY_COUNTERS_EX = unsafe { std::mem::zeroed() };
        mem.cb = std::mem::size_of::<PROCESS_MEMORY_COUNTERS_EX>() as u32;
        let mut handles = 0u32;
        let mut perf: PERFORMANCE_INFORMATION = unsafe { std::mem::zeroed() };
        perf.cb = std::mem::size_of::<PERFORMANCE_INFORMATION>() as u32;
        let (gdi, user);
        unsafe {
            let mem_ptr = &mut mem as *mut _ as *mut PROCESS_MEMORY_COUNTERS;
            K32GetProcessMemoryInfo(me, mem_ptr, mem.cb);
            GetProcessHandleCount(me, &mut handles);
            K32GetPerformanceInfo(&mut perf, perf.cb);
            gdi = GetGuiResources(me, 0);
            user = GetGuiResources(me, 1);
        }
        let page = perf.PageSize;
        let c = process_counts();
        format!(
            " priv_mb={} ws_mb={} handles={handles} threads={} user={user} gdi={gdi} \
             sys_commit_mb={}/{} ram_free_mb={} sys_handles={} procs={} consoles={}{}",
            mem.PrivateUsage / MB,
            mem.WorkingSetSize / MB,
            c.threads,
            perf.CommitTotal * page / MB,
            perf.CommitLimit * page / MB,
            perf.PhysicalAvailable * page / MB,
            perf.HandleCount,
            c.procs,
            c.consoles,
            match c.parent_reused {
                Some(name) => format!(" parent_pid_reused_by={name}"),
                None => String::new(),
            }
        )
    }

    struct Counts {
        threads: u32,
        procs: u32,
        consoles: u32,
        /// Image now holding our parent's pid, if not the one that started us.
        parent_reused: Option<String>,
    }

    fn process_counts() -> Counts {
        static PARENT: OnceLock<Option<String>> = OnceLock::new();
        let mut c = Counts {
            threads: 0,
            procs: 0,
            consoles: 0,
            parent_reused: None,
        };
        let snap = unsafe { CreateToolhelp32Snapshot(TH32CS_SNAPPROCESS, 0) };
        if snap.is_null() || snap == INVALID_HANDLE_VALUE {
            return c;
        }
        let me = std::process::id();
        let mut e = PROCESSENTRY32W {
            dwSize: std::mem::size_of::<PROCESSENTRY32W>() as u32,
            ..unsafe { std::mem::zeroed() }
        };
        let mut ppid = 0;
        let mut names = Vec::new();
        let mut ok = unsafe { Process32FirstW(snap, &mut e) };
        while ok != 0 {
            let end = e
                .szExeFile
                .iter()
                .position(|&c| c == 0)
                .unwrap_or(e.szExeFile.len());
            let name = String::from_utf16_lossy(&e.szExeFile[..end]);
            c.procs += 1;
            if name.eq_ignore_ascii_case("conhost.exe")
                || name.eq_ignore_ascii_case("OpenConsole.exe")
            {
                c.consoles += 1;
            }
            if e.th32ProcessID == me {
                c.threads = e.cntThreads;
                ppid = e.th32ParentProcessID;
            }
            names.push((e.th32ProcessID, name));
            ok = unsafe { Process32NextW(snap, &mut e) };
        }
        unsafe { CloseHandle(snap) };
        let now = names
            .into_iter()
            .find(|(pid, _)| *pid == ppid)
            .map(|(_, name)| name);
        let first = PARENT.get_or_init(|| now.clone());
        if now.is_some() && now != *first {
            c.parent_reused = now;
        }
        c
    }

    #[cfg(test)]
    mod tests {
        use super::*;

        #[test]
        fn raw_numbers() {
            let mut r = Raw::new();
            r.dec(0, 1).str(" ").dec(7, 2).str(" ").dec(1234, 2).str(" ");
            r.hex(0).str(" ").hex(0xC00000FD).str(" ").hex(u64::MAX);
            assert_eq!(r.text(), "0 07 1234 0x0 0xC00000FD 0xFFFFFFFFFFFFFFFF");
            for _ in 0..500 {
                r.str("long line ");
            }
            assert_eq!(r.len, 1400);
        }

        #[test]
        fn addresses_name_their_module() {
            refresh_modules();
            let mut r = Raw::new();
            r.addr(raw_numbers as *const () as usize);
            assert!(r.text().contains(".exe+0x"), "{}", r.text());
            r.len = 0;
            r.addr(0x10);
            assert_eq!(r.text(), "?+0x10");
            assert!(backtrace_here().contains(".exe+0x"));
        }

        #[test]
        fn resources_are_filled() {
            let s = resources();
            for key in [
                "priv_mb=",
                "handles=",
                "threads=",
                "user=",
                "gdi=",
                "sys_commit_mb=",
                "ram_free_mb=",
                "procs=",
            ] {
                let at = s.find(key).unwrap_or_else(|| panic!("{key} in {s}")) + key.len();
                assert!(s[at..].starts_with(|c: char| c.is_ascii_digit()), "{s}");
            }
            assert!(!s.contains(" threads=0 "), "{s}");
            assert!(!s.contains(" procs=0 "), "{s}");
        }

        // Runs `name` in a child with its own APPDATA, so the real life log is
        // never touched, and with SEM_FAILCRITICALERRORS |
        // SEM_NOGPFAULTERRORBOX inherited, so a crash there opens no window.
        fn in_child(name: &str) -> (Option<i32>, String) {
            use windows_sys::Win32::System::Diagnostics::Debug::SetErrorMode;
            unsafe { SetErrorMode(0x8003) };
            let dir = std::env::temp_dir().join(format!("bhd-{}-{name}", std::process::id()));
            std::fs::create_dir_all(dir.join("bethstudio")).unwrap();
            let out = std::process::Command::new(std::env::current_exe().unwrap())
                .args(["--exact", &format!("host_diag::native::tests::{name}"), "--nocapture"])
                .env("APPDATA", &dir)
                .env("HOST_DIAG_CHILD", "1")
                .output()
                .unwrap();
            let text = std::fs::read_to_string(dir.join("bethstudio/host-life.log"))
                .unwrap_or_default();
            let _ = std::fs::remove_dir_all(&dir);
            (out.status.code(), text)
        }

        fn child() -> bool {
            std::env::var_os("HOST_DIAG_CHILD").is_some()
        }

        #[test]
        fn child_overflow() {
            if child() {
                #[allow(unconditional_recursion)]
                fn deep(n: u64) -> u64 {
                    let a = std::hint::black_box([n; 64]);
                    deep(n + 1) + a[(n % 64) as usize]
                }
                super::super::start();
                let _ = std::thread::spawn(|| deep(0)).join();
            }
        }

        #[test]
        fn stack_overflow_is_recorded() {
            let (code, text) = in_child("child_overflow");
            assert_eq!(code.map(|c| c as u32), Some(0xC000_00FD), "{text}");
            assert!(text.contains("NATIVE FAULT 0xC00000FD (stack overflow) at "), "{text}");
            assert!(text.contains("NATIVE FAULT stack: "), "{text}");
        }

        #[test]
        fn child_panic() {
            if child() {
                super::super::start();
                let _ = std::thread::Builder::new()
                    .name("my-thread".into())
                    .spawn(|| panic!("bad thing in `secret text`"))
                    .unwrap()
                    .join();
            }
        }

        #[test]
        fn panic_is_recorded_without_quoted_text() {
            let (_, text) = in_child("child_panic");
            assert!(text.contains("panic: thread 'my-thread' at "), "{text}");
            assert!(text.contains("bad thing in `…`"), "{text}");
            assert!(text.contains("panic backtrace: "), "{text}");
            assert!(text.contains(".exe+0x"), "{text}");
            assert!(!text.contains("secret"), "{text}");
        }

        #[test]
        fn child_exit() {
            if child() {
                super::super::start();
                std::process::exit(5);
            }
        }

        #[test]
        fn unexplained_exit_is_recorded() {
            let (code, text) = in_child("child_exit");
            assert_eq!(code, Some(5));
            assert!(text.contains("ExitProcess called with no reason recorded"), "{text}");
        }

        #[test]
        fn session_reasons() {
            assert_eq!(session_reason(0x8000_0000u32 as i32 as isize), "logoff");
            assert_eq!(session_reason(0), "shutdown or restart");
        }
    }
}

#[cfg(test)]
mod exit_tests {
    use super::*;

    #[test]
    fn exit_suffix_shows_uptime_and_lost_notes() {
        assert_eq!(exit_suffix(None, 3), "");
        assert_eq!(exit_suffix(Some(Duration::from_secs(59)), 0), " (up 0h00m59s)");
        assert_eq!(
            exit_suffix(Some(Duration::from_secs(3 * 3600 + 7 * 60 + 5)), 2),
            " (up 3h07m05s, 2 note(s) lost)"
        );
    }
}
