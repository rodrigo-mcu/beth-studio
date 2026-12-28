//! Beth Studio (patch 0222): interest registered while another thread enters
//! `wait` must not wait for that thread to wake for another reason.
#![cfg(windows)]

use polling::{Event, Events, Poller};
use std::io::Write;
use std::net::{TcpListener, TcpStream};
use std::sync::{mpsc, Arc};
use std::time::{Duration, Instant};

const LONG_WAIT: Duration = Duration::from_secs(1);

/// Registers interest in a readable socket for `run` while another thread goes
/// in and out of `wait`; returns (registrations, how many waited `LONG_WAIT`).
fn register_while_waiting(run: Duration) -> (u32, u32) {
    let listener = TcpListener::bind("127.0.0.1:0").unwrap();
    let reader = TcpStream::connect(listener.local_addr().unwrap()).unwrap();
    let (mut writer, _) = listener.accept().unwrap();
    writer.write_all(b"x").unwrap(); // never read: always readable

    let poller = Arc::new(Poller::new().unwrap());
    unsafe { poller.add(&reader, Event::none(1)).unwrap() };
    let (tx, rx) = mpsc::channel();
    let waiter = std::thread::spawn({
        let poller = poller.clone();
        move || {
            let mut events = Events::new();
            let mut seed = 0u32;
            loop {
                // mostly short waits (timers, notifications), sometimes a long one
                seed = seed.wrapping_mul(1664525).wrapping_add(1013904223);
                let long = (seed >> 16) % 8 == 0;
                events.clear();
                let timeout = if long { LONG_WAIT } else { Duration::ZERO };
                poller.wait(&mut events, Some(timeout)).unwrap();
                for _ in events.iter() {
                    if tx.send(()).is_err() {
                        return;
                    }
                }
            }
        }
    });

    let start = Instant::now();
    let (mut count, mut late) = (0u32, 0u32);
    while start.elapsed() < run {
        for _ in 0..(count * 7 % 3000) {
            std::hint::spin_loop();
        }
        let asked = Instant::now();
        poller.modify(&reader, Event::readable(1)).unwrap();
        rx.recv().unwrap();
        count += 1;
        if asked.elapsed() > LONG_WAIT * 9 / 10 {
            late += 1;
        }
    }
    drop(rx);
    poller.modify(&reader, Event::readable(1)).unwrap();
    waiter.join().unwrap();
    (count, late)
}

#[test]
fn registration_is_not_lost_while_wait_starts() {
    let runs: Vec<_> = (0..8)
        .map(|_| std::thread::spawn(|| register_while_waiting(Duration::from_secs(5))))
        .collect();
    let (count, late) = runs
        .into_iter()
        .map(|run| run.join().unwrap())
        .fold((0, 0), |sum, run| (sum.0 + run.0, sum.1 + run.1));
    assert_eq!(late, 0, "{late} of {count} registrations waited for the long wait to end");
}
