use super::WinChild;
use crate::cmdbuilder::CommandBuilder;
use crate::win::procthreadattr::ProcThreadAttributeList;
use anyhow::{bail, ensure, Error};
use filedescriptor::{FileDescriptor, OwnedHandle};
use lazy_static::lazy_static;
use shared_library::shared_library;
use std::ffi::OsString;
use std::io::Error as IoError;
use std::os::windows::ffi::OsStringExt;
use std::os::windows::io::{AsRawHandle, FromRawHandle};
use std::path::Path;
use std::sync::Mutex;
use std::{mem, ptr};
use winapi::shared::minwindef::DWORD;
use winapi::shared::winerror::{HRESULT, S_OK};
use winapi::um::handleapi::*;
use winapi::um::processthreadsapi::*;
use winapi::um::winbase::{
    CREATE_UNICODE_ENVIRONMENT, EXTENDED_STARTUPINFO_PRESENT, STARTF_USESTDHANDLES, STARTUPINFOEXW,
};
use winapi::um::wincon::COORD;
use winapi::um::winnt::HANDLE;

pub type HPCON = HANDLE;

#[allow(dead_code)]
pub const PSUEDOCONSOLE_INHERIT_CURSOR: DWORD = 0x1;
pub const PSEUDOCONSOLE_RESIZE_QUIRK: DWORD = 0x2;
pub const PSEUDOCONSOLE_WIN32_INPUT_MODE: DWORD = 0x4;
// ConPTY 1.24 (assets/windows/conhost) defines 0x8 as
// PSEUDOCONSOLE_GLYPH_WIDTH_GRAPHEMES, inside
// PSEUDOCONSOLE_GLYPH_WIDTH__MASK (0x18). It is not a passthrough
// mode. This DLL has no passthrough flag. Setting 0x8 makes ConPTY
// measure columns differently from WezTerm, so a full-screen app
// clears, jumps to the top, and flickers. Do not pass this bit.
#[allow(dead_code)]
pub const PSEUDOCONSOLE_GLYPH_WIDTH_GRAPHEMES: DWORD = 0x08;

shared_library!(ConPtyFuncs,
    pub fn CreatePseudoConsole(
        size: COORD,
        hInput: HANDLE,
        hOutput: HANDLE,
        flags: DWORD,
        hpc: *mut HPCON
    ) -> HRESULT,
    pub fn ResizePseudoConsole(hpc: HPCON, size: COORD) -> HRESULT,
    pub fn ClosePseudoConsole(hpc: HPCON),
);

fn load_conpty() -> ConPtyFuncs {
    // If the kernel doesn't export these functions then their system is
    // too old and we cannot run.
    let kernel = ConPtyFuncs::open(Path::new("kernel32.dll")).expect(
        "this system does not support conpty.  Windows 10 October 2018 or newer is required",
    );

    // We prefer to use a sideloaded conpty.dll and openconsole.exe host deployed
    // alongside the application.  We check for this after checking for kernel
    // support so that we don't try to proceed and do something crazy.
    if let Ok(sideloaded) = ConPtyFuncs::open(Path::new("conpty.dll")) {
        sideloaded
    } else {
        kernel
    }
}

lazy_static! {
    static ref CONPTY: ConPtyFuncs = load_conpty();
}

pub struct PsuedoCon {
    con: HPCON,
}

unsafe impl Send for PsuedoCon {}
unsafe impl Sync for PsuedoCon {}

impl Drop for PsuedoCon {
    fn drop(&mut self) {
        // Beth Studio patch 0113: ClosePseudoConsole can block forever
        // (OpenConsole deadlock / undrained output pipe). Never run it
        // on the GUI thread — that is the classic WezTerm-on-Windows
        // "close a pane and the whole app freezes" bug.
        let con = self.con;
        self.con = INVALID_HANDLE_VALUE;
        if con.is_null() || con == INVALID_HANDLE_VALUE {
            return;
        }
        // HPCON is a raw HANDLE; wrap it so the closer thread is Send.
        struct SendHpcon(HPCON);
        unsafe impl Send for SendHpcon {}
        let send = SendHpcon(con);
        if std::thread::Builder::new()
            .name("bethstudio-conpty-close".into())
            .spawn(move || unsafe {
                (CONPTY.ClosePseudoConsole)(send.0);
            })
            .is_err()
        {
            unsafe { (CONPTY.ClosePseudoConsole)(con) };
        }
    }
}

impl PsuedoCon {
    pub fn new(size: COORD, input: FileDescriptor, output: FileDescriptor) -> Result<Self, Error> {
        let mut con: HPCON = INVALID_HANDLE_VALUE;
        let result = unsafe {
            (CONPTY.CreatePseudoConsole)(
                size,
                input.as_raw_handle() as _,
                output.as_raw_handle() as _,
                // Beth Studio patch 0113: skip INHERIT_CURSOR. That flag
                // is the other documented ConPTY hang (Create /
                // ClosePseudoConsole waiting on the previous console
                // cursor). New Beth Studio panes always start at 0,0.
                // Patch 0127: do not OR in 0x8. On ConPTY 1.24 that bit
                // is glyph-width graphemes, not passthrough.
                PSEUDOCONSOLE_RESIZE_QUIRK | PSEUDOCONSOLE_WIN32_INPUT_MODE,
                &mut con,
            )
        };
        ensure!(
            result == S_OK,
            "failed to create psuedo console: HRESULT {}",
            result
        );
        Ok(Self { con })
    }

    pub fn resize(&self, size: COORD) -> Result<(), Error> {
        let result = unsafe { (CONPTY.ResizePseudoConsole)(self.con, size) };
        ensure!(
            result == S_OK,
            "failed to resize console to {}x{}: HRESULT: {}",
            size.X,
            size.Y,
            result
        );
        Ok(())
    }

    pub fn spawn_command(&self, cmd: CommandBuilder) -> anyhow::Result<WinChild> {
        let mut si: STARTUPINFOEXW = unsafe { mem::zeroed() };
        si.StartupInfo.cb = mem::size_of::<STARTUPINFOEXW>() as u32;
        // Explicitly set the stdio handles as invalid handles otherwise
        // we can end up with a weird state where the spawned process can
        // inherit the explicitly redirected output handles from its parent.
        // For example, when daemonizing wezterm-mux-server, the stdio handles
        // are redirected to a log file and the spawned process would end up
        // writing its output there instead of to the pty we just created.
        si.StartupInfo.dwFlags = STARTF_USESTDHANDLES;
        si.StartupInfo.hStdInput = INVALID_HANDLE_VALUE;
        si.StartupInfo.hStdOutput = INVALID_HANDLE_VALUE;
        si.StartupInfo.hStdError = INVALID_HANDLE_VALUE;

        let mut attrs = ProcThreadAttributeList::with_capacity(1)?;
        attrs.set_pty(self.con)?;
        si.lpAttributeList = attrs.as_mut_ptr();

        let mut pi: PROCESS_INFORMATION = unsafe { mem::zeroed() };

        let (mut exe, mut cmdline) = cmd.cmdline()?;

        let cwd = cmd.current_directory();

        let res = unsafe {
            CreateProcessW(
                exe.as_mut_slice().as_mut_ptr(),
                cmdline.as_mut_slice().as_mut_ptr(),
                ptr::null_mut(),
                ptr::null_mut(),
                0,
                EXTENDED_STARTUPINFO_PRESENT | CREATE_UNICODE_ENVIRONMENT,
                cmd.environment_block().as_mut_slice().as_mut_ptr() as *mut _,
                cwd.as_ref()
                    .map(|c| c.as_slice().as_ptr())
                    .unwrap_or(ptr::null()),
                &mut si.StartupInfo,
                &mut pi,
            )
        };
        if res == 0 {
            let err = IoError::last_os_error();
            // Beth Studio patch 0213: the arguments, environment and folder
            // can hold passwords and tokens, and this text reaches the host's
            // stderr (host-stderr.log) and the client. Only the program's
            // file name goes out.
            let msg = format!(
                "CreateProcessW for `{}` failed: {}",
                program_name_for_log(&exe),
                err
            );
            log::error!("{}", msg);
            bail!("{}", msg);
        }

        // Make sure we close out the thread handle so we don't leak it;
        // we do this simply by making it owned
        let _main_thread = unsafe { OwnedHandle::from_raw_handle(pi.hThread as _) };
        let proc = unsafe { OwnedHandle::from_raw_handle(pi.hProcess as _) };

        Ok(WinChild {
            proc: Mutex::new(proc),
        })
    }
}

/// Beth Studio patch 0213: the file name of the program in a NUL-terminated
/// wide path, without its folder, for error texts. Never the arguments.
fn program_name_for_log(exe: &[u16]) -> String {
    let end = exe.iter().position(|&c| c == 0).unwrap_or(exe.len());
    let path = OsString::from_wide(&exe[..end]);
    let path = Path::new(&path);
    path.file_name()
        .map(|n| n.to_string_lossy().into_owned())
        .unwrap_or_else(|| "?".to_string())
}

#[cfg(test)]
mod log_tests {
    use super::program_name_for_log;

    fn wide(s: &str) -> Vec<u16> {
        s.encode_utf16().chain(std::iter::once(0)).collect()
    }

    #[test]
    fn only_the_file_name_is_logged() {
        assert_eq!(
            program_name_for_log(&wide(r"C:\Program Files\Git\bin\bash.exe")),
            "bash.exe"
        );
        assert_eq!(program_name_for_log(&wide("cmd.exe")), "cmd.exe");
        assert_eq!(program_name_for_log(&[0]), "?");
        assert_eq!(program_name_for_log(&wide("x")[..1]), "x");
    }
}
