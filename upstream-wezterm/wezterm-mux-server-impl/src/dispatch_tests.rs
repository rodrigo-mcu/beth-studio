//! Patch 0216: the loop of one client gives the main thread back.

use crate::dispatch::{process_async, AsRawDesc};
use mux::{Mux, MuxNotification};
use std::io::{Read, Write};
use std::net::{TcpListener, TcpStream};
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::Arc;

/// Takes every write at once, so nothing but the loop itself can stop it;
/// what it reads comes from a real socket.
#[derive(Debug)]
struct Client {
    socket: TcpStream,
    written: Arc<AtomicUsize>,
}

impl Read for Client {
    fn read(&mut self, buf: &mut [u8]) -> std::io::Result<usize> {
        self.socket.read(buf)
    }
}

impl Write for Client {
    fn write(&mut self, buf: &[u8]) -> std::io::Result<usize> {
        self.written.fetch_add(buf.len(), Ordering::SeqCst);
        Ok(buf.len())
    }
    fn flush(&mut self) -> std::io::Result<()> {
        Ok(())
    }
}

#[cfg(windows)]
impl std::os::windows::io::AsRawSocket for Client {
    fn as_raw_socket(&self) -> std::os::windows::io::RawSocket {
        self.socket.as_raw_socket()
    }
}
#[cfg(windows)]
impl std::os::windows::io::AsSocket for Client {
    fn as_socket(&self) -> std::os::windows::io::BorrowedSocket<'_> {
        self.socket.as_socket()
    }
}
#[cfg(unix)]
impl std::os::unix::io::AsRawFd for Client {
    fn as_raw_fd(&self) -> std::os::unix::io::RawFd {
        self.socket.as_raw_fd()
    }
}
#[cfg(unix)]
impl std::os::fd::AsFd for Client {
    fn as_fd(&self) -> std::os::fd::BorrowedFd<'_> {
        self.socket.as_fd()
    }
}
impl AsRawDesc for Client {}
unsafe impl async_io::IoSafe for Client {}

/// Counts how often it gets a turn.
fn spin(turns: Arc<AtomicUsize>) {
    promise::spawn::spawn(async move {
        loop {
            turns.fetch_add(1, Ordering::SeqCst);
            smol::future::yield_now().await;
        }
    })
    .detach();
}

#[test]
fn a_flood_for_one_client_leaves_turns_for_the_others() {
    const ITEMS: usize = 20_000;
    let mux = Arc::new(Mux::new(None));
    Mux::set_mux(&mux);
    let exec = promise::spawn::SimpleExecutor::new();
    let listener = TcpListener::bind("127.0.0.1:0").unwrap();
    let mut peer = TcpStream::connect(listener.local_addr().unwrap()).unwrap();
    let written = Arc::new(AtomicUsize::new(0));
    let client = Client {
        socket: listener.accept().unwrap().0,
        written: Arc::clone(&written),
    };
    let stream = smol::Async::new(client).unwrap();
    promise::spawn::spawn(async move {
        let _ = process_async(stream).await;
    })
    .detach();
    let turns = Arc::new(AtomicUsize::new(0));
    spin(Arc::clone(&turns));
    for _ in 0..10 {
        exec.tick().unwrap(); // it subscribes to the mux
    }

    for _ in 0..ITEMS {
        mux.notify(MuxNotification::TabResized(1));
    }
    let one = {
        // what one of them costs
        let mut buf = vec![];
        codec::Pdu::TabResized(codec::TabResized { tab_id: 1 })
            .encode(&mut buf, 0)
            .unwrap();
        buf.len()
    };
    turns.store(0, Ordering::SeqCst);
    // A request in the middle of it must be read before the flood ends.
    let mut ping = vec![];
    codec::Pdu::GetCodecVersion(codec::GetCodecVersion {})
        .encode(&mut ping, 1)
        .unwrap();
    peer.write_all(&ping).unwrap();
    std::thread::sleep(std::time::Duration::from_millis(100));

    let mut steps = 0;
    while written.load(Ordering::SeqCst) < ITEMS * one {
        exec.tick().unwrap();
        steps += 1;
        assert!(steps < 5_000_000);
    }
    let got = turns.load(Ordering::SeqCst);
    for _ in 0..1000 {
        exec.tick().unwrap();
    }
    // Its tasks must not be dropped by the reactor thread (they are local to
    // this one): the queue stays as it is until the process ends.
    std::mem::forget(exec);
    assert!(got >= ITEMS / 100, "only {} turns for the rest of the host", got);
    assert!(
        written.load(Ordering::SeqCst) > ITEMS * one,
        "the request was never answered"
    );
}
