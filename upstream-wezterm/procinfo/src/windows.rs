#![cfg(windows)]
use super::*;
use ntapi::ntpebteb::PEB;
use ntapi::ntpsapi::{
    NtQueryInformationProcess, ProcessBasicInformation, ProcessWow64Information,
    PROCESS_BASIC_INFORMATION,
};
use ntapi::ntrtl::RTL_USER_PROCESS_PARAMETERS;
use ntapi::ntwow64::RTL_USER_PROCESS_PARAMETERS32;
use std::ffi::OsString;
use std::mem::MaybeUninit;
use std::os::windows::ffi::OsStringExt;
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};
use winapi::shared::minwindef::{DWORD, FILETIME, LPVOID, MAX_PATH};
use winapi::shared::ntdef::{FALSE, NT_SUCCESS};
use winapi::um::handleapi::CloseHandle;
use winapi::um::memoryapi::ReadProcessMemory;
use winapi::um::processthreadsapi::{GetCurrentProcessId, GetProcessTimes, OpenProcess};
use winapi::um::shellapi::CommandLineToArgvW;
use winapi::um::tlhelp32::*;
use winapi::um::winbase::{LocalFree, QueryFullProcessImageNameW};
use winapi::um::winnt::{HANDLE, PROCESS_QUERY_INFORMATION, PROCESS_VM_READ};

/// Callers walk, clone and drop the result recursively (patch 0211).
const MAX_DEPTH: usize = 64;

/// Patch 0219: one process as a Toolhelp32 snapshot lists it.
#[derive(Debug, Clone)]
pub struct SnapshotEntry {
    pub pid: u32,
    pub ppid: u32,
    /// The image name the snapshot gives (no folder).
    pub exe_file: String,
}

/// What `from_entries_with` needs of a snapshot entry.
trait Entry {
    fn pid(&self) -> u32;
    fn ppid(&self) -> u32;
}

impl Entry for PROCESSENTRY32W {
    fn pid(&self) -> u32 {
        self.th32ProcessID
    }
    fn ppid(&self) -> u32 {
        self.th32ParentProcessID
    }
}

impl Entry for SnapshotEntry {
    fn pid(&self) -> u32 {
        self.pid
    }
    fn ppid(&self) -> u32 {
        self.ppid
    }
}

/// Manages a Toolhelp32 snapshot handle
struct Snapshot(HANDLE);

/// Patch 0202: the last snapshot and when it was taken.
static SHARED: Mutex<Option<(Instant, Arc<Vec<PROCESSENTRY32W>>)>> = Mutex::new(None);

/// Patch 0219: the next `shared_entries` takes a new snapshot.
fn static_shared_reset() {
    let mut shared = SHARED.lock().unwrap_or_else(|e| e.into_inner());
    *shared = None;
}

impl Snapshot {
    pub fn new() -> Option<Self> {
        let handle = unsafe { CreateToolhelp32Snapshot(TH32CS_SNAPPROCESS, 0) };
        if handle.is_null() {
            None
        } else {
            Some(Self(handle))
        }
    }

    pub fn iter(&self) -> ProcIter {
        ProcIter {
            snapshot: &self,
            first: true,
        }
    }

    pub fn entries() -> Vec<PROCESSENTRY32W> {
        match Self::new() {
            Some(snapshot) => snapshot.iter().collect(),
            None => vec![],
        }
    }

    /// Patch 0202: one snapshot shared by every caller for SHARED_TTL.
    /// A snapshot costs ~85 ms with ~600 processes, and each pane took its
    /// own on every refresh (30 panes, every 2 s: 6+ cores on the host).
    /// The lock is held while a fresh one is taken, so callers that arrive
    /// together wait and reuse it instead of taking their own.
    pub fn shared_entries() -> Arc<Vec<PROCESSENTRY32W>> {
        const SHARED_TTL: Duration = Duration::from_millis(1000);
        let mut shared = SHARED.lock().unwrap_or_else(|e| e.into_inner());
        if let Some((at, entries)) = &*shared {
            if at.elapsed() < SHARED_TTL {
                return Arc::clone(entries);
            }
        }
        let entries = Arc::new(Self::entries());
        *shared = Some((Instant::now(), Arc::clone(&entries)));
        entries
    }

    /// Patch 0219: a new snapshot, shared with the next callers.
    pub fn fresh_shared_entries() -> Arc<Vec<PROCESSENTRY32W>> {
        static_shared_reset();
        Self::shared_entries()
    }
}

impl Drop for Snapshot {
    fn drop(&mut self) {
        unsafe { CloseHandle(self.0) };
    }
}

struct ProcIter<'a> {
    snapshot: &'a Snapshot,
    first: bool,
}

impl<'a> Iterator for ProcIter<'a> {
    type Item = PROCESSENTRY32W;

    fn next(&mut self) -> Option<Self::Item> {
        let mut entry: PROCESSENTRY32W = unsafe { std::mem::zeroed() };
        entry.dwSize = std::mem::size_of::<PROCESSENTRY32W>() as _;
        let res = if self.first {
            self.first = false;
            unsafe { Process32FirstW(self.snapshot.0, &mut entry) }
        } else {
            unsafe { Process32NextW(self.snapshot.0, &mut entry) }
        };
        if res == 0 {
            None
        } else {
            Some(entry)
        }
    }
}

fn wstr_to_path(slice: &[u16]) -> PathBuf {
    match slice.iter().position(|&c| c == 0) {
        Some(nul) => OsString::from_wide(&slice[..nul]),
        None => OsString::from_wide(slice),
    }
    .into()
}

fn wstr_to_string(slice: &[u16]) -> String {
    wstr_to_path(slice).to_string_lossy().into_owned()
}

struct ProcParams {
    argv: Vec<String>,
    cwd: PathBuf,
    console: HANDLE,
}

/// A handle to an opened process
struct ProcHandle {
    pid: u32,
    proc: HANDLE,
}

impl ProcHandle {
    pub fn new(pid: u32) -> Option<Self> {
        if pid == unsafe { GetCurrentProcessId() } {
            // Avoid the potential for deadlock if we're examining ourselves
            log::trace!("ProcHandle::new({}): skip because it is my own pid", pid);
            return None;
        }
        let options = PROCESS_QUERY_INFORMATION | PROCESS_VM_READ;
        log::trace!("ProcHandle::new({}): OpenProcess", pid);
        crate::test_open_delay(pid);
        let handle = unsafe { OpenProcess(options, FALSE as _, pid) };
        log::trace!("ProcHandle::new({}): OpenProcess -> {:?}", pid, handle);
        if handle.is_null() {
            return None;
        }
        Some(Self { pid, proc: handle })
    }

    /// Returns the executable image for the process
    pub fn executable(&self) -> Option<PathBuf> {
        let mut buf = [0u16; MAX_PATH + 1];
        let mut len = buf.len() as DWORD;
        let res = unsafe { QueryFullProcessImageNameW(self.proc, 0, buf.as_mut_ptr(), &mut len) };
        if res == 0 {
            None
        } else {
            Some(wstr_to_path(&buf))
        }
    }

    /// Wrapper around NtQueryInformationProcess that fetches `what` as `T`
    fn query_proc<T>(&self, what: u32) -> Option<T> {
        let mut data = MaybeUninit::<T>::uninit();
        let res = unsafe {
            NtQueryInformationProcess(
                self.proc,
                what,
                data.as_mut_ptr() as _,
                std::mem::size_of::<T>() as _,
                std::ptr::null_mut(),
            )
        };
        if !NT_SUCCESS(res) {
            return None;
        }
        let data = unsafe { data.assume_init() };
        Some(data)
    }

    /// Read a `T` from the target process at the specified address
    fn read_struct<T>(&self, addr: LPVOID) -> Option<T> {
        let mut data = MaybeUninit::<T>::uninit();
        let res = unsafe {
            ReadProcessMemory(
                self.proc,
                addr as _,
                data.as_mut_ptr() as _,
                std::mem::size_of::<T>() as _,
                std::ptr::null_mut(),
            )
        };
        if res == 0 {
            return None;
        }
        let data = unsafe { data.assume_init() };
        Some(data)
    }

    /// If the process is a 32-bit process running on Win64, return the address
    /// of its process parameters.
    /// Otherwise, return None to indicate a native win64 process.
    fn get_peb32_addr(&self) -> Option<LPVOID> {
        let peb32_addr: LPVOID = self.query_proc(ProcessWow64Information)?;
        if peb32_addr.is_null() {
            None
        } else {
            Some(peb32_addr)
        }
    }

    /// Returns the cwd and args for the process
    pub fn get_params(&self) -> Option<ProcParams> {
        match self.get_peb32_addr() {
            Some(peb32) => self.get_params_32(peb32),
            None => self.get_params_64(),
        }
    }

    fn get_basic_info(&self) -> Option<PROCESS_BASIC_INFORMATION> {
        self.query_proc(ProcessBasicInformation)
    }

    fn get_peb(&self, info: &PROCESS_BASIC_INFORMATION) -> Option<PEB> {
        self.read_struct(info.PebBaseAddress as _)
    }

    fn get_proc_params(&self, peb: &PEB) -> Option<RTL_USER_PROCESS_PARAMETERS> {
        self.read_struct(peb.ProcessParameters as _)
    }

    /// Returns the cwd and args for a 64 bit process
    fn get_params_64(&self) -> Option<ProcParams> {
        let info = self.get_basic_info()?;
        let peb = self.get_peb(&info)?;
        let params = self.get_proc_params(&peb)?;

        let cmdline = self.read_process_wchar(
            params.CommandLine.Buffer as _,
            params.CommandLine.Length as _,
        )?;
        let cwd = self.read_process_wchar(
            params.CurrentDirectory.DosPath.Buffer as _,
            params.CurrentDirectory.DosPath.Length as _,
        )?;

        Some(ProcParams {
            argv: cmd_line_to_argv(&cmdline),
            cwd: wstr_to_path(&cwd),
            console: params.ConsoleHandle,
        })
    }

    fn get_proc_params_32(&self, peb32: LPVOID) -> Option<RTL_USER_PROCESS_PARAMETERS32> {
        self.read_struct(peb32)
    }

    /// Returns the cwd and args for a 32 bit process
    fn get_params_32(&self, peb32: LPVOID) -> Option<ProcParams> {
        let params = self.get_proc_params_32(peb32)?;

        let cmdline = self.read_process_wchar(
            params.CommandLine.Buffer as _,
            params.CommandLine.Length as _,
        )?;
        let cwd = self.read_process_wchar(
            params.CurrentDirectory.DosPath.Buffer as _,
            params.CurrentDirectory.DosPath.Length as _,
        )?;

        Some(ProcParams {
            argv: cmd_line_to_argv(&cmdline),
            cwd: wstr_to_path(&cwd),
            console: params.ConsoleHandle as _,
        })
    }

    /// Copies a sized WSTR from the address in the process
    fn read_process_wchar(&self, ptr: LPVOID, byte_size: usize) -> Option<Vec<u16>> {
        if byte_size > MAX_PATH * 4 {
            // Defend against implausibly large paths, just in
            // case we're reading the wrong offset into a kernel struct
            return None;
        }

        // Patch 0211: an odd length would write one byte past `buf`.
        let mut buf = vec![0u16; byte_size / 2];
        let byte_size = buf.len() * 2;
        let mut bytes_read = 0;

        let res = unsafe {
            ReadProcessMemory(
                self.proc,
                ptr as _,
                buf.as_mut_ptr() as _,
                byte_size,
                &mut bytes_read,
            )
        };
        if res == 0 {
            return None;
        }

        // In the unlikely event that we have a short read,
        // truncate the buffer to fit.
        let wide_chars_read = bytes_read / 2;
        buf.resize(wide_chars_read, 0);

        // Ensure that it is NUL terminated
        match buf.iter().position(|&c| c == 0) {
            Some(n) => {
                // Truncate to include existing NUL but no later chars
                buf.resize(n + 1, 0);
            }
            None => {
                // Add a NUL
                buf.push(0);
            }
        }

        Some(buf)
    }

    /// Retrieves the start time of the process
    fn start_time(&self) -> Option<u64> {
        const fn empty() -> FILETIME {
            FILETIME {
                dwLowDateTime: 0,
                dwHighDateTime: 0,
            }
        }

        let mut start = empty();
        let mut exit = empty();
        let mut kernel = empty();
        let mut user = empty();

        let res =
            unsafe { GetProcessTimes(self.proc, &mut start, &mut exit, &mut kernel, &mut user) };
        if res == 0 {
            return None;
        }

        Some((start.dwHighDateTime as u64) << 32 | start.dwLowDateTime as u64)
    }
}

/// Parse a command line string into an argv array
fn cmd_line_to_argv(buf: &[u16]) -> Vec<String> {
    let mut argc = 0;
    let argvp = unsafe { CommandLineToArgvW(buf.as_ptr(), &mut argc) };
    if argvp.is_null() {
        return vec![];
    }

    let argv = unsafe { std::slice::from_raw_parts(argvp, argc as usize) };
    let mut args = vec![];
    for &arg in argv {
        let len = unsafe { libc::wcslen(arg) };
        let arg = unsafe { std::slice::from_raw_parts(arg, len) };
        args.push(wstr_to_string(arg));
    }
    unsafe { LocalFree(argvp as _) };
    args
}

impl Drop for ProcHandle {
    fn drop(&mut self) {
        log::trace!("ProcHandle::drop(pid={} proc={:?})", self.pid, self.proc);
        unsafe { CloseHandle(self.proc) };
    }
}

impl LocalProcessInfo {
    pub fn current_working_dir(pid: u32) -> Option<PathBuf> {
        log::trace!("current_working_dir({})", pid);
        let proc = ProcHandle::new(pid)?;
        let params = proc.get_params()?;
        Some(params.cwd)
    }

    pub fn executable_path(pid: u32) -> Option<PathBuf> {
        log::trace!("executable_path({})", pid);
        let proc = ProcHandle::new(pid)?;
        proc.executable()
    }

    pub fn with_root_pid(pid: u32) -> Option<Self> {
        log::trace!("LocalProcessInfo::with_root_pid({}), getting snapshot", pid);
        let procs = Snapshot::shared_entries();
        log::trace!("Got snapshot");

        Self::from_entries(pid, &procs)
    }

    /// Patch 0219: the shared snapshot (0202) as plain entries, for callers
    /// that read each process themselves (with a deadline, off the main
    /// thread). Taking it never opens a process.
    pub fn snapshot() -> Vec<SnapshotEntry> {
        Self::entries_of(&Snapshot::shared_entries())
    }

    /// Patch 0219: like `snapshot`, but taken now (a process started after
    /// the shared one was taken is in it).
    pub fn fresh_snapshot() -> Vec<SnapshotEntry> {
        Self::entries_of(&Snapshot::fresh_shared_entries())
    }

    fn entries_of(procs: &[PROCESSENTRY32W]) -> Vec<SnapshotEntry> {
        procs
            .iter()
            .map(|e| SnapshotEntry {
                pid: e.th32ProcessID,
                ppid: e.th32ParentProcessID,
                exe_file: wstr_to_string(&e.szExeFile),
            })
            .collect()
    }

    /// Patch 0219: the tree under `pid` in `procs`, each process read by
    /// `read` (same rules as `with_root_pid`).
    pub fn tree_from_snapshot(
        pid: u32,
        procs: &[SnapshotEntry],
        read: impl Fn(&SnapshotEntry) -> LocalProcessInfo,
    ) -> Option<Self> {
        Self::from_entries_with(pid, procs, unsafe { GetCurrentProcessId() }, read)
    }

    /// Patch 0219: everything `with_root_pid` reads of one process
    /// (`OpenProcess`, its image, PEB, command line, folder, start time).
    /// Blocks as long as Windows takes: call it off the main thread.
    pub fn read_snapshot_entry(e: &SnapshotEntry) -> LocalProcessInfo {
        Self::read_one(e.pid, e.ppid, &e.exe_file)
    }

    /// Patch 0219: only what the snapshot says (no folder, no command line,
    /// start time 0): a process that could not be read in time.
    pub fn unread_snapshot_entry(e: &SnapshotEntry) -> LocalProcessInfo {
        let executable = PathBuf::from(&e.exe_file);
        LocalProcessInfo {
            pid: e.pid,
            ppid: e.ppid,
            name: e.exe_file.clone(),
            executable,
            cwd: PathBuf::new(),
            argv: vec![],
            start_time: 0,
            status: LocalProcessStatus::Run,
            children: HashMap::new(),
            console: 0,
        }
    }

    /// Patch 0211: the parent id of a process is only a number. Once the
    /// parent is gone Windows gives that number to another process, and the
    /// chain of parents can close on itself: the host outlives the Studio
    /// that started it, and a program in one of its own terminals may get the
    /// old Studio's pid. The previous version recursed with no guard and such
    /// a cycle overflowed the stack, which ends the whole host.
    ///
    /// Each process is taken once, never this process, never one created
    /// before its would-be parent, and not below `MAX_DEPTH`.
    fn from_entries(pid: u32, procs: &[PROCESSENTRY32W]) -> Option<Self> {
        Self::from_entries_with(pid, procs, unsafe { GetCurrentProcessId() }, Self::one_proc)
    }

    /// One process, without its children. `start_time` is 0 when unknown.
    fn one_proc(info: &PROCESSENTRY32W) -> LocalProcessInfo {
        Self::read_one(
            info.th32ProcessID,
            info.th32ParentProcessID,
            &wstr_to_string(&info.szExeFile),
        )
    }

    fn read_one(pid: u32, ppid: u32, exe_file: &str) -> LocalProcessInfo {
        let mut executable = None;
        let mut start_time = 0;
        let mut cwd = PathBuf::new();
        let mut argv = vec![];
        let mut console = 0;

        if let Some(proc) = ProcHandle::new(pid) {
            if let Some(exe) = proc.executable() {
                executable.replace(exe);
            }
            if let Some(params) = proc.get_params() {
                cwd = params.cwd;
                argv = params.argv;
                console = params.console as _;
            }
            if let Some(start) = proc.start_time() {
                start_time = start;
            }
        }

        let executable = executable.unwrap_or_else(|| PathBuf::from(exe_file));
        let name = match executable.file_name() {
            Some(name) => name.to_string_lossy().into_owned(),
            None => String::new(),
        };

        LocalProcessInfo {
            pid,
            ppid,
            name,
            executable,
            cwd,
            argv,
            start_time,
            status: LocalProcessStatus::Run,
            children: HashMap::new(),
            console,
        }
    }

    fn from_entries_with<E: Entry>(
        pid: u32,
        procs: &[E],
        own_pid: u32,
        read: impl Fn(&E) -> LocalProcessInfo,
    ) -> Option<Self> {
        let root = procs.iter().find(|info| info.pid() == pid)?;
        // (process, index of its parent in this list, depth); parents always
        // come before their children.
        let mut found = vec![(read(root), 0, 0)];
        let mut seen = HashSet::from([pid]);
        let mut next = 0;
        while next < found.len() {
            let (parent_pid, parent_start, depth) = {
                let (proc, _, depth) = &found[next];
                (proc.pid, proc.start_time, *depth)
            };
            if depth < MAX_DEPTH {
                for info in procs {
                    let kid_pid = info.pid();
                    if info.ppid() != parent_pid
                        || kid_pid == own_pid
                        || seen.contains(&kid_pid)
                    {
                        continue;
                    }
                    let kid = read(info);
                    if kid.start_time != 0 && parent_start != 0 && kid.start_time < parent_start {
                        continue;
                    }
                    seen.insert(kid_pid);
                    found.push((kid, next, depth + 1));
                }
            }
            next += 1;
        }
        while found.len() > 1 {
            let (kid, parent, _) = found.pop()?;
            found[parent].0.children.insert(kid.pid, kid);
        }
        found.pop().map(|(proc, _, _)| proc)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn entry(pid: u32, ppid: u32) -> PROCESSENTRY32W {
        let mut e: PROCESSENTRY32W = unsafe { std::mem::zeroed() };
        e.th32ProcessID = pid;
        e.th32ParentProcessID = ppid;
        e
    }

    #[test]
    fn cycle_child() {
        if std::env::var_os("PROCINFO_CYCLE_CHILD").is_none() {
            return;
        }
        // ids that are not a multiple of 4 never name a real process
        let procs = [entry(1001, 1005), entry(1005, 1001)];
        let t = std::thread::spawn(move || LocalProcessInfo::from_entries(1005, &procs).is_some());
        assert!(t.join().unwrap());
    }

    /// (pid, ppid, start); reads no real process.
    fn tree(root: u32, own: u32, list: &[(u32, u32, u64)]) -> Option<LocalProcessInfo> {
        let procs: Vec<_> = list.iter().map(|(p, pp, _)| entry(*p, *pp)).collect();
        LocalProcessInfo::from_entries_with(root, &procs, own, |info| LocalProcessInfo {
            pid: info.th32ProcessID,
            ppid: info.th32ParentProcessID,
            name: String::new(),
            executable: PathBuf::new(),
            cwd: PathBuf::new(),
            argv: vec![],
            start_time: list.iter().find(|(p, ..)| *p == info.th32ProcessID).unwrap().2,
            status: LocalProcessStatus::Run,
            children: HashMap::new(),
            console: 0,
        })
    }

    fn pids(proc: &LocalProcessInfo) -> Vec<u32> {
        let mut all = vec![proc.pid];
        for kid in proc.children.values() {
            all.extend(pids(kid));
        }
        all.sort();
        all
    }

    #[test]
    fn normal_tree_is_kept() {
        let list = [(1, 0, 1), (10, 1, 5), (12, 10, 6), (14, 12, 7), (16, 10, 8), (99, 1, 9)];
        let t = tree(10, 1, &list).unwrap();
        assert_eq!(pids(&t), vec![10, 12, 14, 16]);
        assert_eq!(t.children[&12].children[&14].ppid, 12);
    }

    /// The host (4) was started by a Studio with pid 8 that is gone; a
    /// program in its terminal 10 got pid 8 again.
    #[test]
    fn host_parent_pid_reused_inside_its_own_terminal() {
        let list = [(4, 8, 100), (10, 4, 200), (12, 10, 300), (8, 12, 400), (20, 4, 210)];
        assert_eq!(pids(&tree(10, 4, &list).unwrap()), vec![8, 10, 12]);
        // seen from another process, creation times alone are enough
        assert_eq!(pids(&tree(10, 1, &list).unwrap()), vec![8, 10, 12]);
        // and with no creation time at all it still ends
        let unknown: Vec<_> = list.iter().map(|(p, pp, _)| (*p, *pp, 0)).collect();
        assert_eq!(pids(&tree(10, 1, &unknown).unwrap()), vec![4, 8, 10, 12, 20]);
    }

    #[test]
    fn older_process_is_not_a_child() {
        assert_eq!(pids(&tree(10, 1, &[(10, 1, 100), (20, 10, 90)]).unwrap()), vec![10]);
    }

    #[test]
    fn own_parent_and_long_chain_end() {
        assert_eq!(pids(&tree(10, 1, &[(10, 10, 1)]).unwrap()), vec![10]);
        let chain: Vec<_> = (0..5000).map(|i| (i + 2, i + 1, 0)).collect();
        assert_eq!(pids(&tree(2, 1, &chain).unwrap()).len(), MAX_DEPTH + 1);
        assert!(tree(10, 1, &[(12, 10, 1)]).is_none());
    }

    #[test]
    fn real_process_tree_is_read() {
        let mut kid = std::process::Command::new("cmd.exe")
            .args(["/c", "pause"])
            .stdin(std::process::Stdio::piped())
            .stdout(std::process::Stdio::null())
            .spawn()
            .unwrap();
        let t = LocalProcessInfo::from_entries(kid.id(), &Snapshot::entries());
        let me = LocalProcessInfo::from_entries(std::process::id(), &Snapshot::entries());
        kid.kill().unwrap();
        kid.wait().unwrap();
        let t = t.unwrap();
        assert_eq!(t.name.to_ascii_lowercase(), "cmd.exe");
        assert!(t.start_time > 0);
        assert!(me.unwrap().children.contains_key(&kid.id()));
    }

    /// Patch 0219: the snapshot entries and a reader of our own give the
    /// same tree as `with_root_pid`; a process left unread keeps the
    /// snapshot's name and has no folder.
    #[test]
    fn snapshot_entries_give_the_same_tree() {
        let mut kid = std::process::Command::new("cmd.exe")
            .args(["/c", "pause"])
            .stdin(std::process::Stdio::piped())
            .stdout(std::process::Stdio::null())
            .spawn()
            .unwrap();
        let procs = LocalProcessInfo::fresh_snapshot();
        assert!(procs.iter().any(|e| e.pid == kid.id()));
        let read = LocalProcessInfo::tree_from_snapshot(std::process::id(), &procs, |e| {
            LocalProcessInfo::read_snapshot_entry(e)
        })
        .unwrap();
        let unread = LocalProcessInfo::tree_from_snapshot(kid.id(), &procs, |e| {
            LocalProcessInfo::unread_snapshot_entry(e)
        })
        .unwrap();
        kid.kill().unwrap();
        kid.wait().unwrap();
        let k = &read.children[&kid.id()];
        assert_eq!(k.name.to_ascii_lowercase(), "cmd.exe");
        assert!(k.start_time > 0 && !k.cwd.as_os_str().is_empty());
        assert_eq!(unread.name.to_ascii_lowercase(), "cmd.exe");
        assert_eq!(unread.start_time, 0);
        assert!(unread.cwd.as_os_str().is_empty() && unread.argv.is_empty());
    }

    #[test]
    fn pid_cycle_does_not_overflow_the_stack() {
        // SEM_FAILCRITICALERRORS | SEM_NOGPFAULTERRORBOX, inherited by the
        // child: a crash there opens no window.
        unsafe { winapi::um::errhandlingapi::SetErrorMode(0x8003) };
        let out = std::process::Command::new(std::env::current_exe().unwrap())
            .args(["--exact", "windows::tests::cycle_child", "--nocapture"])
            .env("PROCINFO_CYCLE_CHILD", "1")
            .output()
            .unwrap();
        assert!(
            out.status.success(),
            "{:?} {}",
            out.status,
            String::from_utf8_lossy(&out.stderr)
        );
    }
}
