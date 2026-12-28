//! Bounded process lifetime and monotonic deadlines for nonblocking pipes and sockets.

#[cfg(any(target_os = "android", test))]
use std::io::Write;
use std::io::{self, Read};
use std::os::fd::{AsFd, BorrowedFd};
use std::process::{Child, Command, Stdio};
use std::sync::{mpsc, OnceLock};
use std::time::{Duration, Instant};

use rustix::event::{poll, PollFd, PollFlags, Timespec};
use rustix::fs::{fcntl_getfl, fcntl_setfl, OFlags};

const REAP_TIMEOUT: Duration = Duration::from_millis(500);
const REAPER_POLL_INTERVAL: Duration = Duration::from_millis(200);

/// Only explicitly supplied environment entries are visible to the child.
/// Reading its output and waiting for successful exit share one deadline.
pub(crate) fn run_stdout_command_with_timeout(
    program: &str,
    args: &[String],
    env: &[(String, String)],
    timeout: Duration,
    max_bytes: usize,
) -> Result<Vec<u8>, String> {
    let deadline = Instant::now() + timeout;
    let mut cmd = Command::new(program);
    cmd.args(args)
        .env_clear()
        .stdin(Stdio::null())
        .stdout(Stdio::piped())
        .stderr(Stdio::null());
    for (k, v) in env {
        cmd.env(k, v);
    }
    remaining(deadline).map_err(|_| "command timed out before spawn".to_string())?;
    let mut child = cmd.spawn().map_err(|e| format!("spawn {program}: {e}"))?;
    let mut stdout = match child.stdout.take() {
        Some(stdout) => stdout,
        None => {
            kill_and_reap(child);
            return Err(format!("missing stdout for {program}"));
        }
    };
    if let Err(e) = set_nonblocking(&stdout) {
        kill_and_reap(child);
        return Err(format!("nonblocking stdout: {e}"));
    }

    let bytes = match read_to_end_deadline(&mut stdout, max_bytes, deadline) {
        Ok(bytes) => bytes,
        Err(err) => {
            kill_and_reap(child);
            return Err(err);
        }
    };

    let status = wait_with_deadline(child, deadline)?;
    if !status.success() {
        return Err(format!("{program} exited {status}"));
    }
    Ok(bytes)
}

/// Sends SIGKILL and waits up to `REAP_TIMEOUT` for the child to exit. If the child
/// is still alive (e.g. kernel D-state), hands it to the global periodic deferred
/// reaper so it is reaped without stalling the caller or leaking a zombie.
pub(crate) fn kill_and_reap(child: Child) {
    if let Some(straggler) = kill_and_reap_bounded(child, REAP_TIMEOUT) {
        enqueue_deferred_reap(straggler);
    }
}

fn kill_and_reap_bounded(mut child: Child, wait_limit: Duration) -> Option<Child> {
    let _ = child.kill();
    let deadline = Instant::now() + wait_limit;
    loop {
        match child.try_wait() {
            Ok(Some(_)) | Err(_) => return None,
            Ok(None) => {
                if Instant::now() >= deadline {
                    return Some(child);
                }
                std::thread::sleep(Duration::from_millis(5));
            }
        }
    }
}

struct DeferredReaper {
    tx: mpsc::Sender<Child>,
}

impl DeferredReaper {
    fn start(poll_interval: Duration) -> Option<Self> {
        let (tx, rx) = mpsc::channel::<Child>();
        std::thread::Builder::new()
            .name("child-reaper".into())
            .spawn(move || deferred_reaper_loop(rx, poll_interval))
            .ok()?;
        Some(Self { tx })
    }

    fn enqueue(&self, child: Child) {
        let _ = self.tx.send(child);
    }
}

fn deferred_reaper_loop(rx: mpsc::Receiver<Child>, poll_interval: Duration) {
    let mut pending: Vec<Child> = Vec::new();
    loop {
        if pending.is_empty() {
            match rx.recv() {
                Ok(child) => pending.push(child),
                Err(_) => break,
            }
        } else {
            match rx.recv_timeout(poll_interval) {
                Ok(child) => pending.push(child),
                Err(mpsc::RecvTimeoutError::Timeout) => {}
                Err(mpsc::RecvTimeoutError::Disconnected) => break,
            }
        }
        while let Ok(child) = rx.try_recv() {
            pending.push(child);
        }
        pending.retain_mut(|child| {
            let _ = child.kill();
            matches!(child.try_wait(), Ok(None))
        });
    }
}

fn enqueue_deferred_reap(child: Child) {
    static REAPER: OnceLock<Option<DeferredReaper>> = OnceLock::new();
    if let Some(reaper) = REAPER.get_or_init(|| DeferredReaper::start(REAPER_POLL_INTERVAL)) {
        reaper.enqueue(child);
    }
}

fn wait_with_deadline(
    mut child: Child,
    deadline: Instant,
) -> Result<std::process::ExitStatus, String> {
    loop {
        let Ok(left) = remaining(deadline) else {
            kill_and_reap(child);
            return Err("command timed out waiting to exit".to_string());
        };
        match child.try_wait() {
            Ok(Some(status)) => return Ok(status),
            Ok(None) => std::thread::sleep(left.min(Duration::from_millis(5))),
            Err(e) => {
                kill_and_reap(child);
                return Err(format!("try_wait failed: {e}"));
            }
        }
    }
}

pub(crate) fn set_nonblocking<F: AsFd>(fd: &F) -> io::Result<()> {
    let flags = fcntl_getfl(fd).map_err(io::Error::from)?;
    fcntl_setfl(fd, flags | OFlags::NONBLOCK).map_err(io::Error::from)
}

// Check before every I/O attempt. A descriptor may be ready even after the
// deadline, including when an earlier operation consumed the whole budget.
fn remaining(deadline: Instant) -> io::Result<Duration> {
    let left = deadline.saturating_duration_since(Instant::now());
    if left.is_zero() {
        return Err(io::Error::new(io::ErrorKind::TimedOut, "timed out"));
    }
    Ok(left)
}

fn poll_fd(fd: BorrowedFd<'_>, flags: PollFlags, deadline: Instant) -> io::Result<()> {
    loop {
        let rem = remaining(deadline)?;
        let timeout = Timespec {
            tv_sec: rem.as_secs().min(i64::MAX as u64) as i64,
            tv_nsec: rem.subsec_nanos() as i64,
        };
        let mut fds = [PollFd::from_borrowed_fd(fd, flags)];
        match poll(&mut fds, Some(&timeout)) {
            Ok(0) => return Err(io::Error::new(io::ErrorKind::TimedOut, "timed out")),
            Ok(_) => {
                let revents = fds[0].revents();
                if revents.contains(PollFlags::NVAL) {
                    return Err(io::Error::new(
                        io::ErrorKind::BrokenPipe,
                        "invalid file descriptor",
                    ));
                }
                if revents.intersects(flags | PollFlags::HUP | PollFlags::ERR) {
                    return Ok(());
                }
            }
            Err(err) if err == rustix::io::Errno::INTR => continue,
            Err(err) => return Err(io::Error::from(err)),
        }
    }
}

#[cfg(any(target_os = "android", test))]
pub(crate) fn write_all_deadline<W: Write + AsFd>(
    writer: &mut W,
    mut buf: &[u8],
    deadline: Instant,
) -> io::Result<()> {
    while !buf.is_empty() {
        remaining(deadline)?;
        match writer.write(buf) {
            Ok(0) => {
                return Err(io::Error::new(
                    io::ErrorKind::WriteZero,
                    "write returned 0 bytes",
                ))
            }
            Ok(n) => buf = &buf[n..],
            Err(e) if e.kind() == io::ErrorKind::Interrupted => continue,
            Err(e) if e.kind() == io::ErrorKind::WouldBlock => {
                poll_fd(writer.as_fd(), PollFlags::OUT, deadline)?;
            }
            Err(e) => return Err(e),
        }
    }
    Ok(())
}

#[cfg(any(target_os = "android", test))]
pub(crate) fn read_exact_deadline<R: Read + AsFd>(
    reader: &mut R,
    mut buf: &mut [u8],
    deadline: Instant,
) -> io::Result<()> {
    while !buf.is_empty() {
        remaining(deadline)?;
        match reader.read(buf) {
            Ok(0) => {
                return Err(io::Error::new(
                    io::ErrorKind::UnexpectedEof,
                    "unexpected EOF",
                ))
            }
            Ok(n) => buf = &mut buf[n..],
            Err(e) if e.kind() == io::ErrorKind::Interrupted => continue,
            Err(e) if e.kind() == io::ErrorKind::WouldBlock => {
                poll_fd(reader.as_fd(), PollFlags::IN, deadline)?;
            }
            Err(e) => return Err(e),
        }
    }
    Ok(())
}

fn read_to_end_deadline<R: Read + AsFd>(
    reader: &mut R,
    max_bytes: usize,
    deadline: Instant,
) -> Result<Vec<u8>, String> {
    let mut out = Vec::new();
    let mut chunk = [0u8; 64 * 1024];
    loop {
        remaining(deadline).map_err(|_| "read timed out".to_string())?;
        match reader.read(&mut chunk) {
            Ok(0) => return Ok(out),
            Ok(n) => {
                if out.len() + n > max_bytes {
                    return Err("output exceeded size limit".to_string());
                }
                out.extend_from_slice(&chunk[..n]);
            }
            Err(e) if e.kind() == io::ErrorKind::Interrupted => continue,
            Err(e) if e.kind() == io::ErrorKind::WouldBlock => {
                poll_fd(reader.as_fd(), PollFlags::IN, deadline)
                    .map_err(|err| format!("read failed: {err}"))?;
            }
            Err(e) => return Err(format!("read failed: {e}")),
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::os::unix::net::UnixStream;

    #[test]
    fn command_limits_non_image_output_and_clears_environment() {
        let run = |script: &str, max_bytes| {
            run_stdout_command_with_timeout(
                "/bin/sh",
                &["-c".into(), script.into()],
                &[("VALUE".into(), "ok".into())],
                Duration::from_secs(1),
                max_bytes,
            )
        };
        let script = r#"test -z "$CARGO_PKG_NAME" && printf %s "$VALUE""#;
        assert_eq!(run(script, 2).unwrap(), b"ok");
        assert!(run(script, 1).unwrap_err().contains("size limit"));
        assert!(run("printf ok; exit 1", 2).is_err());
    }

    #[test]
    fn expired_socket_io_does_not_send_or_consume_bytes() {
        let (mut sender, mut receiver) = UnixStream::pair().unwrap();
        set_nonblocking(&sender).unwrap();
        set_nonblocking(&receiver).unwrap();
        let expired = Instant::now();
        let err = write_all_deadline(&mut sender, b"x", expired).unwrap_err();
        assert_eq!(err.kind(), io::ErrorKind::TimedOut);
        let deadline = Instant::now() + Duration::from_secs(1);
        write_all_deadline(&mut sender, b"y", deadline).unwrap();
        let mut buf = [0];
        let err = read_exact_deadline(&mut receiver, &mut buf, expired).unwrap_err();
        assert_eq!(err.kind(), io::ErrorKind::TimedOut);
        read_exact_deadline(&mut receiver, &mut buf, deadline).unwrap();
        assert_eq!(buf, *b"y");
    }

    #[test]
    fn bounded_reap_kills_and_reaps_child() {
        let child = Command::new("/bin/sh")
            .args(["-c", "exec sleep 30"])
            .env_clear()
            .env("PATH", "/usr/bin:/bin")
            .spawn()
            .unwrap();
        let started = Instant::now();
        assert!(kill_and_reap_bounded(child, REAP_TIMEOUT).is_none());
        assert!(started.elapsed() < REAP_TIMEOUT);
    }

    #[test]
    fn deferred_reaper_periodically_reaps_without_new_requests() {
        let child = Command::new("/bin/sh")
            .args(["-c", "exec sleep 30"])
            .env_clear()
            .env("PATH", "/usr/bin:/bin")
            .spawn()
            .unwrap();
        let pid = child.id();
        let reaper = DeferredReaper::start(Duration::from_millis(20)).unwrap();
        // No later request should be needed to reap this child.
        reaper.enqueue(child);

        // Verify the periodic reaper kills and reaps it (kill -0 fails once reaped).
        let deadline = Instant::now() + Duration::from_secs(2);
        let mut reaped = false;
        while Instant::now() < deadline {
            let status = Command::new("/bin/kill")
                .args(["-0", &pid.to_string()])
                .stdout(Stdio::null())
                .stderr(Stdio::null())
                .status()
                .unwrap();
            if !status.success() {
                reaped = true;
                break;
            }
            std::thread::sleep(Duration::from_millis(20));
        }
        assert!(
            reaped,
            "deferred reaper should reap child {pid} periodically"
        );
    }
}
