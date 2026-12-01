//! Beth Studio (patch 0215): the input of a pane. Keys, pastes, mouse reports
//! and the answers of the terminal all enter one queue, in the order they were
//! made, and one thread writes it to the pty. A program that does not read
//! stops that thread only: before, the main thread waited with it, and with
//! the main thread every other pane.
//!
//! The queue has a limit. Input past it is refused whole, with an error the
//! caller reports; nothing is ever cut or dropped silently.

use crate::pane::PaneId;
use parking_lot::{Condvar, Mutex};
use promise::busy::{self, Op};
use std::collections::VecDeque;
use std::io::{Error, ErrorKind, Write};
use std::sync::Arc;
use std::time::Duration;

/// How much may wait for a program to read. The Studio refuses a paste above
/// 4 MB, so this is several of them.
pub(crate) const PTY_INPUT_LIMIT: usize = 64 * 1024 * 1024;

/// Shared by the pane and its terminal.
#[derive(Clone)]
pub(crate) struct PtyInput {
    owner: Arc<Owner>,
}

/// Closes the queue when the last user is gone. The thread holds `Queue` only.
struct Owner(Arc<Queue>);

struct Queue {
    pane_id: Option<PaneId>,
    state: Mutex<State>,
    wake: Condvar,
}

#[derive(Default)]
struct State {
    items: VecDeque<(Vec<u8>, u64)>,
    /// Of `items` plus what is being written.
    bytes: usize,
    closed: bool,
    error: Option<(ErrorKind, String)>,
    /// The refusal was already noted; cleared when the queue empties.
    full_noted: bool,
}

impl PtyInput {
    pub fn new(writer: Box<dyn Write + Send>, pane_id: Option<PaneId>) -> Self {
        let queue = Arc::new(Queue {
            pane_id,
            state: Mutex::new(State::default()),
            wake: Condvar::new(),
        });
        let thread = std::thread::Builder::new()
            .name("bethstudio-pty-input".into())
            .spawn({
                let queue = Arc::clone(&queue);
                move || queue.run(writer)
            });
        if let Err(err) = thread {
            queue.fail(&err);
        }
        Self {
            owner: Arc::new(Owner(queue)),
        }
    }
}

impl Drop for Owner {
    fn drop(&mut self) {
        let mut state = self.0.state.lock();
        state.closed = true;
        state.items.clear();
        self.0.wake.notify_all();
    }
}

impl Write for PtyInput {
    /// All or nothing, and never waits for the program.
    fn write(&mut self, buf: &[u8]) -> std::io::Result<usize> {
        if buf.is_empty() {
            return Ok(0);
        }
        let queue = &self.owner.0;
        let mut state = queue.state.lock();
        if let Some((kind, text)) = &state.error {
            return Err(Error::new(*kind, text.clone()));
        }
        if state.bytes + buf.len() > PTY_INPUT_LIMIT {
            let waiting = state.bytes / (1024 * 1024);
            if !std::mem::replace(&mut state.full_noted, true) {
                let (pane, len) = (queue.pane_id, buf.len());
                crate::lifelog::note(|| {
                    format!(
                        "pane {pane:?}: input refused ({len} bytes): {waiting} MB already wait \
                         for the program to read"
                    )
                });
            }
            return Err(Error::new(
                ErrorKind::Other,
                format!(
                    "o programa deste terminal não está lendo: {waiting} MB de entrada já \
                     esperam; nada desta entrada foi aceito"
                ),
            ));
        }
        state.bytes += buf.len();
        state.items.push_back((buf.to_vec(), busy::now_us()));
        queue.wake.notify_one();
        Ok(buf.len())
    }

    fn flush(&mut self) -> std::io::Result<()> {
        Ok(())
    }
}

impl Queue {
    fn fail(&self, err: &Error) {
        let mut state = self.state.lock();
        state.error = Some((err.kind(), err.to_string()));
        state.items.clear();
        state.bytes = 0;
    }

    /// The thread. `writer` is dropped when it ends, which closes the pipe.
    fn run(&self, mut writer: Box<dyn Write + Send>) {
        loop {
            let (buf, queued_us) = {
                let mut state = self.state.lock();
                loop {
                    if state.closed {
                        return;
                    }
                    if let Some(item) = state.items.pop_front() {
                        break item;
                    }
                    self.wake.wait(&mut state);
                }
            };
            let late = busy::now_us().saturating_sub(queued_us);
            busy::report_if_slow(Op::PtyQueue, self.pane_id, buf.len(), late);
            let result = {
                let _busy = busy::section(Op::PtyWriteFile, self.pane_id, buf.len());
                busy::test_delay(Op::PtyWriteFile, self.pane_id);
                self.write_out(&mut *writer, &buf)
            };
            match result {
                Ok(()) => {
                    let mut state = self.state.lock();
                    state.bytes -= buf.len();
                    if state.bytes == 0 {
                        state.full_noted = false;
                    }
                }
                Err(err) => {
                    let pane = self.pane_id;
                    if !self.state.lock().closed {
                        let text = crate::lifelog::redact(&err.to_string());
                        crate::lifelog::note(|| {
                            format!("pane {pane:?}: writing its input failed: {text}")
                        });
                    }
                    self.fail(&err);
                    return;
                }
            }
        }
    }

    fn write_out(&self, writer: &mut dyn Write, mut buf: &[u8]) -> std::io::Result<()> {
        while !buf.is_empty() {
            match writer.write(buf) {
                Ok(0) => return Err(ErrorKind::WriteZero.into()),
                Ok(n) => buf = &buf[n..],
                Err(err) if err.kind() == ErrorKind::Interrupted => {}
                // A socket in non-blocking mode (ssh).
                Err(err) if err.kind() == ErrorKind::WouldBlock => {
                    if self.state.lock().closed {
                        return Err(err);
                    }
                    std::thread::sleep(Duration::from_millis(5));
                }
                Err(err) => return Err(err),
            }
        }
        writer.flush()
    }
}
