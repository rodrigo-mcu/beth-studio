//! Patch 0215: what the writer of a pane promises, through the same API the
//! pane and its terminal use.

use crate::domain::WriterWrapper;
use parking_lot::{Condvar, Mutex};
use std::io::Write;
use std::sync::mpsc::channel;
use std::sync::Arc;
use std::time::{Duration, Instant};

/// A pipe whose other end does not read until `open`.
#[derive(Clone, Default)]
struct Pipe(Arc<(Mutex<PipeState>, Condvar)>);

#[derive(Default)]
struct PipeState {
    open: bool,
    fail: bool,
    would_block: u32,
    dropped: bool,
    got: Vec<u8>,
}

struct PipeEnd(Pipe);

impl Write for PipeEnd {
    fn write(&mut self, buf: &[u8]) -> std::io::Result<usize> {
        let (state, wake) = &*self.0 .0;
        let mut s = state.lock();
        while !s.open && !s.fail {
            wake.wait(&mut s);
        }
        if s.fail {
            return Err(std::io::ErrorKind::BrokenPipe.into());
        }
        if s.would_block > 0 {
            s.would_block -= 1;
            return Err(std::io::ErrorKind::WouldBlock.into());
        }
        // Short writes on purpose: nothing may be lost.
        let n = buf.len().min(100_000);
        s.got.extend_from_slice(&buf[..n]);
        wake.notify_all();
        Ok(n)
    }
    fn flush(&mut self) -> std::io::Result<()> {
        Ok(())
    }
}

impl Drop for PipeEnd {
    fn drop(&mut self) {
        self.0 .0 .0.lock().dropped = true;
        self.0 .0 .1.notify_all();
    }
}

impl Pipe {
    fn writer(&self) -> WriterWrapper {
        WriterWrapper::new(Box::new(PipeEnd(self.clone())), Some(1))
    }
    fn set(&self, f: impl FnOnce(&mut PipeState)) {
        f(&mut self.0 .0.lock());
        self.0 .1.notify_all();
    }
    /// Wait for `len` bytes and return them.
    fn read(&self, len: usize) -> Vec<u8> {
        self.wait_for(|s| s.got.len() >= len);
        self.0 .0.lock().got.clone()
    }
    fn wait_for(&self, ok: impl Fn(&PipeState) -> bool) {
        let end = Instant::now() + Duration::from_secs(20);
        let mut s = self.0 .0.lock();
        while !ok(&s) {
            assert!(
                !self.0 .1.wait_until(&mut s, end).timed_out(),
                "got {} bytes, dropped {}",
                s.got.len(),
                s.dropped
            );
        }
    }
}

/// Runs `f` on another thread and fails if it does not return soon.
fn must_not_block<T: Send + 'static>(f: impl FnOnce() -> T + Send + 'static) -> T {
    let (tx, rx) = channel();
    std::thread::spawn(move || tx.send(f()));
    rx.recv_timeout(Duration::from_secs(3))
        .expect("the caller waited for the program to read")
}

fn terminal(writer: &WriterWrapper) -> wezterm_term::Terminal {
    crate::domain::new_terminal(
        wezterm_term::TerminalSize::default(),
        writer.clone(),
    )
}

#[test]
fn a_key_does_not_wait_for_a_paste_nobody_reads() {
    let pipe = Pipe::default();
    let writer = pipe.writer();
    let mut term = terminal(&writer);
    let paste = "x".repeat(3_000_000);
    let mut expect = paste.clone().into_bytes();
    expect.extend_from_slice(b"k\x03");
    must_not_block(move || {
        term.send_paste(&paste).unwrap();
        let mut writer = writer;
        std::thread::sleep(Duration::from_millis(100));
        writer.write_all(b"k").unwrap();
        writer.write_all(b"\x03").unwrap();
        // keep both alive: nothing is discarded while the pane lives
        std::mem::forget((term, writer));
    });
    pipe.set(|s| s.open = true);
    assert!(pipe.read(expect.len()) == expect, "order or bytes differ");
}

#[test]
fn keys_pastes_and_answers_keep_their_order() {
    let pipe = Pipe::default();
    let mut writer = pipe.writer();
    let mut term = terminal(&writer);
    let mut expect = vec![];
    pipe.set(|s| s.open = true);
    for i in 0..200 {
        let key = format!("<key{i}>");
        writer.write_all(key.as_bytes()).unwrap();
        expect.extend_from_slice(key.as_bytes());
        let paste = format!("<paste{i}>");
        term.send_paste(&paste).unwrap();
        expect.extend_from_slice(paste.as_bytes());
        term.advance_bytes(b"\x1b[5n"); // DSR: the terminal answers
        expect.extend_from_slice(b"\x1b[0n");
    }
    let got = pipe.read(expect.len());
    assert!(
        got == expect,
        "{}",
        String::from_utf8_lossy(&got[..got.len().min(200)])
    );
}

#[test]
fn a_pipe_that_would_block_is_tried_again() {
    let pipe = Pipe::default();
    let mut writer = pipe.writer();
    pipe.set(|s| {
        s.open = true;
        s.would_block = 5;
    });
    writer.write_all(b"abc").unwrap();
    assert_eq!(pipe.read(3), b"abc");
}

#[test]
fn a_write_error_reaches_the_next_writes_and_frees_the_pipe() {
    let pipe = Pipe::default();
    let mut writer = pipe.writer();
    pipe.set(|s| s.fail = true);
    let _ = writer.write_all(b"first");
    pipe.wait_for(|s| s.dropped);
    let end = Instant::now() + Duration::from_secs(5);
    while writer.write_all(b"x").is_ok() {
        assert!(Instant::now() < end, "the error never showed");
        std::thread::sleep(Duration::from_millis(5));
    }
}

#[test]
fn dropping_the_pane_ends_the_thread() {
    let pipe = Pipe::default();
    let mut writer = pipe.writer();
    let term = terminal(&writer);
    pipe.set(|s| s.open = true);
    writer.write_all(b"abc").unwrap();
    assert_eq!(pipe.read(3), b"abc");
    drop(writer);
    drop(term);
    pipe.wait_for(|s| s.dropped);
}

#[test]
fn dropping_the_pane_does_not_wait_for_a_stuck_write() {
    let pipe = Pipe::default();
    let mut writer = pipe.writer();
    let p = pipe.clone();
    must_not_block(move || {
        writer.write_all(&vec![b'y'; 1_000_000]).unwrap();
        writer.write_all(b"more").unwrap();
        std::thread::sleep(Duration::from_millis(50));
        drop(writer);
        assert!(!p.0 .0.lock().dropped);
    });
    pipe.set(|s| s.open = true);
    pipe.wait_for(|s| s.dropped);
}

#[test]
fn input_past_the_limit_is_refused_whole_and_says_so() {
    let pipe = Pipe::default();
    let mut writer = pipe.writer();
    let big = vec![b'a'; crate::pty_input::PTY_INPUT_LIMIT / 4];
    let p = pipe.clone();
    let (mut writer, big) = must_not_block(move || {
        for _ in 0..4 {
            writer.write_all(&big).unwrap();
        }
        let refused = writer.write_all(&big).unwrap_err();
        assert!(refused.to_string().contains("MB"), "{refused}");
        // Small input is refused too while full.
        assert!(writer.write_all(b"k").is_err());
        let _ = p;
        (writer, big)
    });
    // What was accepted arrives whole, nothing of what was refused does, and
    // input is accepted again.
    pipe.set(|s| s.open = true);
    let total = 4 * big.len();
    assert_eq!(pipe.read(total).len(), total);
    let end = Instant::now() + Duration::from_secs(5);
    while writer.write_all(b"Z").is_err() {
        assert!(Instant::now() < end);
        std::thread::sleep(Duration::from_millis(5));
    }
    assert_eq!(pipe.read(total + 1)[total..], *b"Z");
}
