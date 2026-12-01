//! Beth Studio (patch 0217): creating a console and starting a shell can take
//! many seconds (an antivirus, a busy PC: 38 s and 45 s measured on
//! 2026-12-01). It happens on one thread of its own, in the order asked, so
//! the main thread goes on serving every other pane meanwhile.
//!
//! One at a time on purpose: `CreatePseudoConsole` and `CreateProcessW` briefly
//! make handles inheritable, and two at once could hand one console's handles
//! to the other's process. The price is that a creation that never returns
//! holds the next ones (not the host).

use std::panic::{catch_unwind, AssertUnwindSafe};
use std::sync::mpsc::{channel, Sender};
use std::sync::OnceLock;

type Job = Box<dyn FnOnce() + Send>;

/// Runs jobs one by one, on a thread started at the first one.
pub(crate) struct Spawner {
    queue: OnceLock<Option<Sender<Job>>>,
}

static SPAWNER: Spawner = Spawner::new();

/// Run `job` on the thread that creates terminals and wait for it without
/// holding the caller's thread. If the caller gives up, a job that did not
/// start is skipped, and what a finished one made is dropped: for a pane that
/// ends its shell and closes its console.
pub(crate) async fn run<T, F>(job: F) -> anyhow::Result<T>
where
    T: Send + 'static,
    F: FnOnce() -> T + Send + 'static,
{
    SPAWNER.run(job).await
}

impl Spawner {
    pub(crate) const fn new() -> Self {
        Self {
            queue: OnceLock::new(),
        }
    }

    pub(crate) async fn run<T, F>(&self, job: F) -> anyhow::Result<T>
    where
        T: Send + 'static,
        F: FnOnce() -> T + Send + 'static,
    {
        let (tx, rx) = smol::channel::bounded::<T>(1);
        self.push(Box::new(move || {
            if tx.is_closed() {
                return;
            }
            let made = job();
            // Nobody waiting any more: `made` is dropped here.
            let _ = tx.try_send(made);
        }));
        rx.recv()
            .await
            .map_err(|_| anyhow::anyhow!("creating the terminal ended without a result"))
    }

    fn push(&self, job: Job) {
        let queue = self.queue.get_or_init(|| {
            let (tx, rx) = channel::<Job>();
            std::thread::Builder::new()
                .name("bethstudio-spawn".into())
                .spawn(move || {
                    while let Ok(job) = rx.recv() {
                        // The panic is in the life log (patch 0212); the job's
                        // caller sees an error and the next jobs still run.
                        let _ = catch_unwind(AssertUnwindSafe(job));
                    }
                })
                .ok()
                .map(|_| tx)
        });
        match queue {
            Some(tx) => {
                if let Err(err) = tx.send(job) {
                    (err.0)();
                }
            }
            // No thread to be had: as before this patch.
            None => job(),
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::sync::atomic::{AtomicUsize, Ordering};
    use std::sync::{Arc, Mutex};
    use std::time::{Duration, Instant};

    /// Says when it is dropped, like a pane that ends its shell.
    struct Made(Arc<AtomicUsize>);
    impl Drop for Made {
        fn drop(&mut self) {
            self.0.fetch_add(1, Ordering::SeqCst);
        }
    }

    fn wait_for(what: impl Fn() -> bool) {
        let end = Instant::now() + Duration::from_secs(10);
        while !what() {
            assert!(Instant::now() < end, "it never happened");
            std::thread::sleep(Duration::from_millis(5));
        }
    }

    #[test]
    fn the_caller_goes_on_while_a_creation_takes_long() {
        let spawner = Spawner::new();
        let turns = AtomicUsize::new(0);
        let made = smol::block_on(smol::future::or(
            spawner.run(|| {
                std::thread::sleep(Duration::from_millis(500));
                7
            }),
            async {
                for _ in 0..4000 {
                    turns.fetch_add(1, Ordering::SeqCst);
                    smol::Timer::after(Duration::from_millis(5)).await;
                }
                Err(anyhow::anyhow!("the creation never ended"))
            },
        ));
        assert_eq!(made.unwrap(), 7);
        assert!(turns.load(Ordering::SeqCst) >= 5);
    }

    #[test]
    fn jobs_run_in_order_and_one_at_a_time() {
        let spawner = Spawner::new();
        let order = Arc::new(Mutex::new(vec![]));
        let running = Arc::new(AtomicUsize::new(0));
        let mut all = vec![];
        for n in 0..5usize {
            let (order, running) = (Arc::clone(&order), Arc::clone(&running));
            all.push(Box::pin(spawner.run(move || {
                assert_eq!(running.fetch_add(1, Ordering::SeqCst), 0, "two at once");
                std::thread::sleep(Duration::from_millis(20));
                order.lock().unwrap().push(n);
                running.fetch_sub(1, Ordering::SeqCst);
                n
            })));
        }
        // All asked for before any is awaited to its end.
        smol::block_on(async {
            for f in all.iter_mut() {
                let _ = smol::future::poll_once(f.as_mut()).await;
            }
            for (n, f) in all.into_iter().enumerate() {
                assert_eq!(f.await.unwrap(), n);
            }
        });
        assert_eq!(*order.lock().unwrap(), vec![0, 1, 2, 3, 4]);
    }

    #[test]
    fn giving_up_skips_what_did_not_start_and_drops_what_was_made() {
        let spawner = Spawner::new();
        let dropped = Arc::new(AtomicUsize::new(0));
        let started = Arc::new(AtomicUsize::new(0));
        let job = || {
            let (dropped, started) = (Arc::clone(&dropped), Arc::clone(&started));
            move || {
                started.fetch_add(1, Ordering::SeqCst);
                std::thread::sleep(Duration::from_millis(200));
                Made(dropped)
            }
        };
        let mut first = Box::pin(spawner.run(job()));
        let mut second = Box::pin(spawner.run(job()));
        smol::block_on(async {
            assert!(smol::future::poll_once(first.as_mut()).await.is_none());
            assert!(smol::future::poll_once(second.as_mut()).await.is_none());
        });
        wait_for(|| started.load(Ordering::SeqCst) == 1);
        drop(second); // not started yet
        drop(first); // running
        wait_for(|| dropped.load(Ordering::SeqCst) == 1);
        // The thread is free again and the second one never ran.
        assert_eq!(smol::block_on(spawner.run(|| 1)).unwrap(), 1);
        assert_eq!(started.load(Ordering::SeqCst), 1);
    }

    #[test]
    fn an_error_or_a_panic_reaches_its_caller_only() {
        let spawner = Spawner::new();
        let failed: anyhow::Result<anyhow::Result<()>> =
            smol::block_on(spawner.run(|| Err(anyhow::anyhow!("no console"))));
        assert_eq!(failed.unwrap().unwrap_err().to_string(), "no console");
        let panicked = smol::block_on(spawner.run(|| -> u32 { panic!("on purpose") }));
        assert!(panicked.is_err());
        assert_eq!(smol::block_on(spawner.run(|| 3)).unwrap(), 3);
    }
}
