//! Captures the main display as PNG.
//!
//! On Android, NinjaTap runs a resident child worker (`ninjatap --capture-worker <ppid>`)
//! under `AID_GRAPHICS` (uid 1003) that talks directly to SurfaceFlinger via
//! `captureDisplayById` with `captureSecureLayers = true` and `allowProtected = false`.
//!
//! The worker is owned and spawned exclusively by a dedicated permanent supervisor thread
//! (never an ephemeral Tokio blocking thread) so Linux `PR_SET_PDEATHSIG` stays bound to
//! a thread that lives as long as `ninjatap` itself. Child processes are spawned with a
//! cleared environment so secrets (`NINJATAP_SECRET`, TLS paths, screen socket) are never
//! inherited. Every pipe read/write, supervisor reply wait, child reap, and fallback
//! invocation enforces a hard monotonic deadline via `rustix::event::poll` so a wedged
//! child can never strand the HTTP capture semaphore.

use std::io::{self, Read};
#[cfg(any(target_os = "android", test))]
use std::io::Write;
use std::os::fd::{AsFd, BorrowedFd};
use std::process::{Child, Command, Stdio};
#[cfg(any(target_os = "android", test))]
use std::process::{ChildStdin, ChildStdout};
#[cfg(any(target_os = "android", test))]
use std::sync::mpsc;
use std::time::{Duration, Instant};

use rustix::event::{poll, PollFd, PollFlags, Timespec};
use rustix::fs::{fcntl_getfl, fcntl_setfl, OFlags};

use crate::device;

pub const WORKER_FLAG: &str = "--capture-worker";
#[cfg(any(target_os = "android", test))]
const READY_MAGIC: [u8; 4] = *b"NTR1";
const MAX_PNG_BYTES: usize = 32 * 1024 * 1024;
#[cfg(target_os = "android")]
const HANDSHAKE_TIMEOUT: Duration = Duration::from_secs(3);
#[cfg(target_os = "android")]
const CAPTURE_TIMEOUT: Duration = Duration::from_secs(6);
#[cfg(target_os = "android")]
const NATIVE_BUDGET: Duration = Duration::from_secs(8);
#[cfg(target_os = "android")]
const REPLY_TIMEOUT: Duration = Duration::from_secs(10);
const FALLBACK_TIMEOUT: Duration = Duration::from_secs(6);
const REAP_TIMEOUT: Duration = Duration::from_millis(500);
const FALLBACK_ENV_ALLOWLIST: &[&str] = &[
    "ANDROID_ROOT",
    "ANDROID_DATA",
    "ANDROID_ART_ROOT",
    "ANDROID_I18N_ROOT",
    "ANDROID_TZDATA_ROOT",
];

#[derive(Debug, PartialEq, Eq)]
pub enum CaptureError {
    Failed,
}

#[cfg(target_os = "android")]
extern "C" {
    fn ninjatap_capture_worker_main(display_id: i64, expected_ppid: std::ffi::c_int) -> std::ffi::c_int;
}

pub fn run_worker(expected_ppid: i32) -> i32 {
    #[cfg(target_os = "android")]
    {
        let Ok(display_id) = device::DISPLAY_ID.parse::<i64>() else {
            eprintln!("capture-worker: invalid DISPLAY_ID {}", device::DISPLAY_ID);
            return 2;
        };
        unsafe { ninjatap_capture_worker_main(display_id, expected_ppid as std::ffi::c_int) }
    }
    #[cfg(not(target_os = "android"))]
    {
        let _ = expected_ppid;
        eprintln!("capture-worker is only supported on Android");
        1
    }
}

pub fn command() -> Vec<String> {
    vec![
        "/system/bin/screencap".to_string(),
        "-p".to_string(),
        "-d".to_string(),
        device::DISPLAY_ID.to_string(),
    ]
}

pub fn png() -> Result<Vec<u8>, CaptureError> {
    #[cfg(target_os = "android")]
    {
        match native_png() {
            Ok(bytes) => return Ok(bytes),
            Err(err) => {
                eprintln!("native capture failed ({err}), falling back to screencap");
            }
        }
    }
    screencap_png()
}

fn screencap_png() -> Result<Vec<u8>, CaptureError> {
    let mut args = command();
    let program = args.remove(0);
    let env: Vec<(String, String)> = FALLBACK_ENV_ALLOWLIST
        .iter()
        .filter_map(|&key| std::env::var(key).ok().map(|val| (key.to_string(), val)))
        .collect();
    run_stdout_command_with_timeout(&program, &args, &env, FALLBACK_TIMEOUT).map_err(|err| {
        eprintln!("screencap failed: {err}");
        CaptureError::Failed
    })
}

fn run_stdout_command_with_timeout(
    program: &str,
    args: &[String],
    env: &[(String, String)],
    timeout: Duration,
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
    let mut child = cmd
        .spawn()
        .map_err(|e| format!("spawn {program}: {e}"))?;
    let mut stdout = match child.stdout.take() {
        Some(stdout) => stdout,
        None => {
            let _ = kill_and_reap_bounded(child, REAP_TIMEOUT);
            return Err(format!("missing stdout for {program}"));
        }
    };
    if let Err(e) = set_nonblocking(&stdout) {
        let _ = kill_and_reap_bounded(child, REAP_TIMEOUT);
        return Err(format!("nonblocking stdout: {e}"));
    }

    let bytes = match read_to_end_deadline(&mut stdout, MAX_PNG_BYTES, deadline) {
        Ok(bytes) => bytes,
        Err(err) => {
            let _ = kill_and_reap_bounded(child, REAP_TIMEOUT);
            return Err(err);
        }
    };

    let status = wait_with_deadline(child, deadline)?;
    if !status.success() || !bytes.starts_with(b"\x89PNG") {
        return Err(format!("{program} exited {status} without valid PNG"));
    }
    Ok(bytes)
}

#[cfg(target_os = "android")]
fn native_png() -> Result<Vec<u8>, String> {
    use std::sync::OnceLock;
    static SUPERVISOR: OnceLock<Result<Supervisor, String>> = OnceLock::new();
    let supervisor = SUPERVISOR
        .get_or_init(|| {
            let exe = std::env::current_exe().map_err(|e| format!("current_exe: {e}"))?;
            let ppid = std::process::id().to_string();
            Supervisor::start(
                WorkerSpec {
                    program: exe.to_string_lossy().into_owned(),
                    args: vec![WORKER_FLAG.to_string(), ppid],
                    env: Vec::new(),
                },
                WorkerTimeouts {
                    handshake: HANDSHAKE_TIMEOUT,
                    capture: CAPTURE_TIMEOUT,
                    budget: NATIVE_BUDGET,
                    reply: REPLY_TIMEOUT,
                },
            )
        })
        .as_ref()
        .map_err(Clone::clone)?;
    supervisor.capture()
}

#[cfg(any(target_os = "android", test))]
#[derive(Clone)]
struct WorkerSpec {
    program: String,
    args: Vec<String>,
    env: Vec<(String, String)>,
}

#[cfg(any(target_os = "android", test))]
#[derive(Clone, Copy)]
struct WorkerTimeouts {
    handshake: Duration,
    capture: Duration,
    budget: Duration,
    reply: Duration,
}

#[cfg(any(target_os = "android", test))]
struct Supervisor {
    tx: mpsc::Sender<mpsc::Sender<Result<Vec<u8>, String>>>,
    reply_timeout: Duration,
}

#[cfg(any(target_os = "android", test))]
impl Supervisor {
    fn start(spec: WorkerSpec, timeouts: WorkerTimeouts) -> Result<Self, String> {
        let (tx, rx) = mpsc::channel::<mpsc::Sender<Result<Vec<u8>, String>>>();
        std::thread::Builder::new()
            .name("capture-supervisor".into())
            .spawn(move || supervisor_loop(spec, timeouts, rx))
            .map_err(|e| format!("spawn supervisor thread: {e}"))?;
        Ok(Self {
            tx,
            reply_timeout: timeouts.reply,
        })
    }

    fn capture(&self) -> Result<Vec<u8>, String> {
        let (reply_tx, reply_rx) = mpsc::channel();
        self.tx
            .send(reply_tx)
            .map_err(|_| "capture supervisor thread exited".to_string())?;
        match reply_rx.recv_timeout(self.reply_timeout) {
            Ok(result) => result,
            Err(mpsc::RecvTimeoutError::Timeout) => {
                Err("capture supervisor timed out waiting for reply".to_string())
            }
            Err(mpsc::RecvTimeoutError::Disconnected) => {
                Err("capture supervisor dropped response".to_string())
            }
        }
    }
}

#[cfg(any(target_os = "android", test))]
fn supervisor_loop(
    spec: WorkerSpec,
    timeouts: WorkerTimeouts,
    rx: mpsc::Receiver<mpsc::Sender<Result<Vec<u8>, String>>>,
) {
    let mut worker: Option<Worker> = None;
    let mut orphans: Vec<Child> = Vec::new();
    while let Ok(reply) = rx.recv() {
        reap_orphans(&mut orphans);
        let result = run_supervised_capture(&mut worker, &mut orphans, &spec, timeouts);
        let _ = reply.send(result);
    }
    if let Some(w) = worker.take() {
        w.retire(&mut orphans);
    }
    reap_orphans(&mut orphans);
}

#[cfg(any(target_os = "android", test))]
fn reap_orphans(orphans: &mut Vec<Child>) {
    orphans.retain_mut(|child| matches!(child.try_wait(), Ok(None)));
}

#[cfg(any(target_os = "android", test))]
fn run_supervised_capture(
    slot: &mut Option<Worker>,
    orphans: &mut Vec<Child>,
    spec: &WorkerSpec,
    timeouts: WorkerTimeouts,
) -> Result<Vec<u8>, String> {
    let overall_deadline = Instant::now() + timeouts.budget;
    let mut last_err = String::new();
    for attempt in 0..2 {
        let now = Instant::now();
        if now >= overall_deadline {
            break;
        }
        let remaining = overall_deadline - now;
        if slot.is_none() {
            let handshake_deadline = now + remaining.min(timeouts.handshake);
            match Worker::spawn(spec, handshake_deadline, orphans) {
                Ok(w) => *slot = Some(w),
                Err(err) => {
                    last_err = err;
                    // Don't burn another attempt if spawning/handshaking already failed.
                    break;
                }
            }
        }
        let now = Instant::now();
        if now >= overall_deadline {
            if let Some(w) = slot.take() {
                w.retire(orphans);
            }
            last_err = "capture request exceeded overall time budget".to_string();
            break;
        }
        let capture_deadline = now + (overall_deadline - now).min(timeouts.capture);
        match slot.as_mut().unwrap().capture(capture_deadline) {
            Ok(bytes) => return Ok(bytes),
            Err(err) => {
                last_err = err;
                // Kill and bounded-reap the dead/hung worker before optional respawn.
                if let Some(w) = slot.take() {
                    w.retire(orphans);
                }
                if attempt == 0 && Instant::now() >= overall_deadline {
                    break;
                }
            }
        }
    }
    Err(if last_err.is_empty() {
        "capture request timed out".to_string()
    } else {
        last_err
    })
}

#[cfg(any(target_os = "android", test))]
struct Worker {
    child: Option<Child>,
    stdin: Option<ChildStdin>,
    stdout: ChildStdout,
}

#[cfg(any(target_os = "android", test))]
impl Worker {
    fn spawn(spec: &WorkerSpec, deadline: Instant, orphans: &mut Vec<Child>) -> Result<Self, String> {
        let mut cmd = Command::new(&spec.program);
        cmd.args(&spec.args)
            .env_clear()
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .stderr(Stdio::inherit());
        for (k, v) in &spec.env {
            cmd.env(k, v);
        }
        let mut child = cmd
            .spawn()
            .map_err(|e| format!("spawn worker: {e}"))?;
        let stdin = match child.stdin.take() {
            Some(s) => s,
            None => {
                if let Some(straggler) = kill_and_reap_bounded(child, REAP_TIMEOUT) {
                    orphans.push(straggler);
                }
                return Err("missing worker stdin".to_string());
            }
        };
        let mut stdout = match child.stdout.take() {
            Some(s) => s,
            None => {
                if let Some(straggler) = kill_and_reap_bounded(child, REAP_TIMEOUT) {
                    orphans.push(straggler);
                }
                return Err("missing worker stdout".to_string());
            }
        };
        if let Err(e) = set_nonblocking(&stdin).and_then(|()| set_nonblocking(&stdout)) {
            if let Some(straggler) = kill_and_reap_bounded(child, REAP_TIMEOUT) {
                orphans.push(straggler);
            }
            return Err(format!("set nonblocking pipes: {e}"));
        }

        let mut magic = [0u8; 4];
        if let Err(e) = read_exact_deadline(&mut stdout, &mut magic, deadline) {
            if let Some(straggler) = kill_and_reap_bounded(child, REAP_TIMEOUT) {
                orphans.push(straggler);
            }
            return Err(format!("worker handshake failed: {e}"));
        }
        if magic != READY_MAGIC {
            if let Some(straggler) = kill_and_reap_bounded(child, REAP_TIMEOUT) {
                orphans.push(straggler);
            }
            return Err(format!("unexpected worker handshake: {magic:?}"));
        }
        Ok(Self {
            child: Some(child),
            stdin: Some(stdin),
            stdout,
        })
    }

    fn capture(&mut self, deadline: Instant) -> Result<Vec<u8>, String> {
        let stdin = self
            .stdin
            .as_mut()
            .ok_or_else(|| "worker stdin closed".to_string())?;
        write_all_deadline(stdin, b"C", deadline).map_err(|e| format!("worker write: {e}"))?;
        read_framed_png_deadline(&mut self.stdout, deadline)
    }

    fn retire(mut self, orphans: &mut Vec<Child>) {
        drop(self.stdin.take());
        if let Some(child) = self.child.take() {
            if let Some(straggler) = kill_and_reap_bounded(child, REAP_TIMEOUT) {
                orphans.push(straggler);
            }
        }
    }
}

#[cfg(any(target_os = "android", test))]
impl Drop for Worker {
    fn drop(&mut self) {
        drop(self.stdin.take());
        if let Some(child) = self.child.take() {
            let _ = kill_and_reap_bounded(child, REAP_TIMEOUT);
        }
    }
}

/// Sends SIGKILL and waits up to `wait_limit` for the child to exit so a D-state
/// process can never stall the supervisor thread. Returns `Some(child)` if the child
/// has not yet been reaped so the caller can opportunistically `try_wait()` later.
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

fn wait_with_deadline(mut child: Child, deadline: Instant) -> Result<std::process::ExitStatus, String> {
    loop {
        match child.try_wait() {
            Ok(Some(status)) => return Ok(status),
            Ok(None) => {
                if Instant::now() >= deadline {
                    let _ = kill_and_reap_bounded(child, REAP_TIMEOUT);
                    return Err("command timed out waiting to exit".to_string());
                }
                std::thread::sleep(Duration::from_millis(5));
            }
            Err(e) => {
                let _ = kill_and_reap_bounded(child, REAP_TIMEOUT);
                return Err(format!("try_wait failed: {e}"));
            }
        }
    }
}

fn set_nonblocking<F: AsFd>(fd: &F) -> io::Result<()> {
    let flags = fcntl_getfl(fd).map_err(io::Error::from)?;
    fcntl_setfl(fd, flags | OFlags::NONBLOCK).map_err(io::Error::from)
}

fn poll_fd(fd: BorrowedFd<'_>, flags: PollFlags, deadline: Instant) -> io::Result<()> {
    loop {
        let now = Instant::now();
        if now >= deadline {
            return Err(io::Error::new(io::ErrorKind::TimedOut, "timed out"));
        }
        let rem = deadline - now;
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
                    return Err(io::Error::new(io::ErrorKind::BrokenPipe, "invalid pipe fd"));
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
fn write_all_deadline<W: Write + AsFd>(
    writer: &mut W,
    mut buf: &[u8],
    deadline: Instant,
) -> io::Result<()> {
    while !buf.is_empty() {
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
fn read_exact_deadline<R: Read + AsFd>(
    reader: &mut R,
    mut buf: &mut [u8],
    deadline: Instant,
) -> io::Result<()> {
    while !buf.is_empty() {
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
                    .map_err(|err| format!("read timed out: {err}"))?;
            }
            Err(e) => return Err(format!("read failed: {e}")),
        }
    }
}

#[cfg(any(target_os = "android", test))]
fn read_framed_png_deadline<R: Read + AsFd>(
    reader: &mut R,
    deadline: Instant,
) -> Result<Vec<u8>, String> {
    let mut header = [0u8; 8];
    read_exact_deadline(reader, &mut header, deadline)
        .map_err(|e| format!("worker header read: {e}"))?;
    let (status, len) = parse_response_header(header);
    if status != 0 {
        return Err(format!("worker returned error status {status}"));
    }
    if len == 0 || len > MAX_PNG_BYTES {
        return Err(format!("invalid PNG payload length {len}"));
    }
    let mut png = vec![0u8; len];
    read_exact_deadline(reader, &mut png, deadline)
        .map_err(|e| format!("worker payload read: {e}"))?;
    if !png.starts_with(b"\x89PNG") {
        return Err("worker payload is not PNG".to_string());
    }
    Ok(png)
}

#[cfg(any(target_os = "android", test))]
fn parse_response_header(header: [u8; 8]) -> (u32, usize) {
    let status = u32::from_be_bytes([header[0], header[1], header[2], header[3]]);
    let len = u32::from_be_bytes([header[4], header[5], header[6], header[7]]) as usize;
    (status, len)
}

pub fn size(png: &[u8]) -> Option<(i32, i32)> {
    if png.get(..16)? != b"\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR" {
        return None;
    }
    let width = i32::from_be_bytes(png.get(16..20)?.try_into().ok()?);
    let height = i32::from_be_bytes(png.get(20..24)?.try_into().ok()?);
    Some((width, height))
}

#[cfg(test)]
mod tests {
    use super::*;

    fn test_timeouts() -> WorkerTimeouts {
        WorkerTimeouts {
            handshake: Duration::from_millis(200),
            capture: Duration::from_millis(200),
            budget: Duration::from_millis(450),
            reply: Duration::from_millis(1200),
        }
    }

    fn sh_spec(script: &str) -> WorkerSpec {
        WorkerSpec {
            program: "/bin/sh".to_string(),
            args: vec!["-c".to_string(), script.to_string()],
            env: vec![("PATH".to_string(), "/usr/bin:/bin".to_string())],
        }
    }

    #[test]
    fn screencap_targets_the_main_display() {
        assert_eq!(
            command(),
            vec!["/system/bin/screencap", "-p", "-d", "4630946363286114434",]
        );
    }

    #[test]
    fn parses_valid_and_invalid_response_headers() {
        assert_eq!(parse_response_header([0, 0, 0, 0, 0, 0, 1, 0]), (0, 256));
        assert_eq!(parse_response_header([0, 0, 0, 5, 0, 0, 0, 0]), (5, 0));
    }

    #[test]
    fn worker_does_not_inherit_sensitive_env() {
        // Set a sentinel variable in this process; the cleared-env worker must not see it.
        std::env::set_var("NINJATAP_SECRET", "super-secret-token");
        let script = concat!(
            "printf 'NTR1'; ",
            "while [ \"$(dd bs=1 count=1 2>/dev/null | wc -c)\" -eq 1 ]; do ",
            "  if [ -n \"$NINJATAP_SECRET\" ]; then ",
            "    printf '\\000\\000\\000\\009\\000\\000\\000\\000'; ",
            "  else ",
            "    printf '\\000\\000\\000\\000\\000\\000\\000\\030\\211PNG\\015\\012\\032\\012\\000\\000\\000\\015IHDR\\000\\000\\004\\360\\000\\000\\012\\260'; ",
            "  fi; ",
            "done"
        );
        let sup = Supervisor::start(sh_spec(script), test_timeouts()).unwrap();
        let png = sup
            .capture()
            .expect("worker should not inherit NINJATAP_SECRET");
        assert_eq!(size(&png), Some((1264, 2736)));
    }

    #[test]
    fn handshake_hang_times_out_and_reaps_worker() {
        let sup = Supervisor::start(sh_spec("exec sleep 30"), test_timeouts()).unwrap();
        let started = Instant::now();
        let err = sup.capture().unwrap_err();
        assert!(err.contains("timed out"), "unexpected error: {err}");
        assert!(started.elapsed() < Duration::from_secs(2));
    }

    #[test]
    fn capture_hang_after_handshake_times_out() {
        let script = "printf 'NTR1'; dd bs=1 count=1 >/dev/null 2>&1; exec sleep 30";
        let sup = Supervisor::start(sh_spec(script), test_timeouts()).unwrap();
        let started = Instant::now();
        let err = sup.capture().unwrap_err();
        assert!(
            err.contains("timed out") || err.contains("budget"),
            "unexpected error: {err}"
        );
        assert!(started.elapsed() < Duration::from_secs(2));
    }

    #[test]
    fn partial_frame_hang_times_out() {
        // Sends valid ready magic, valid 8-byte header claiming 64 bytes, only 8 bytes of PNG, then stalls.
        let script = concat!(
            "printf 'NTR1'; ",
            "dd bs=1 count=1 >/dev/null 2>&1; ",
            "printf '\\000\\000\\000\\000\\000\\000\\000\\100\\211PNG\\015\\012\\032\\012'; ",
            "exec sleep 30"
        );
        let sup = Supervisor::start(sh_spec(script), test_timeouts()).unwrap();
        let started = Instant::now();
        let err = sup.capture().unwrap_err();
        assert!(
            err.contains("timed out") || err.contains("budget"),
            "unexpected error: {err}"
        );
        assert!(started.elapsed() < Duration::from_secs(2));
    }

    #[test]
    fn recovers_automatically_after_worker_hang() {
        let dir = tempfile::tempdir().unwrap();
        let marker = dir.path().join("failed_once");
        // First worker hangs mid-capture; once killed, the respawned worker serves valid PNGs.
        let script = format!(
            "printf 'NTR1'; \
             if [ ! -f '{m}' ]; then \
               : > '{m}'; \
               dd bs=1 count=1 >/dev/null 2>&1; \
               exec sleep 30; \
             fi; \
             while [ \"$(dd bs=1 count=1 2>/dev/null | wc -c)\" -eq 1 ]; do \
               printf '\\000\\000\\000\\000\\000\\000\\000\\030\\211PNG\\015\\012\\032\\012\\000\\000\\000\\015IHDR\\000\\000\\004\\360\\000\\000\\012\\260'; \
             done",
            m = marker.display()
        );
        let timeouts = WorkerTimeouts {
            handshake: Duration::from_millis(300),
            capture: Duration::from_millis(200),
            budget: Duration::from_millis(800),
            reply: Duration::from_millis(1500),
        };
        let sup = Supervisor::start(sh_spec(&script), timeouts).unwrap();
        let png = sup.capture().expect("supervisor should respawn and recover");
        assert_eq!(size(&png), Some((1264, 2736)));
        // Second call reuses the healthy resident worker immediately.
        let png2 = sup.capture().expect("resident worker should stay healthy");
        assert_eq!(size(&png2), Some((1264, 2736)));
    }

    #[test]
    fn supervisor_reply_timeout_unblocks_caller() {
        // Simulate a wedged supervisor thread that accepts a request and never replies.
        let (tx, _rx) = mpsc::channel::<mpsc::Sender<Result<Vec<u8>, String>>>();
        let sup = Supervisor {
            tx,
            reply_timeout: Duration::from_millis(120),
        };
        let started = Instant::now();
        let err = sup.capture().unwrap_err();
        assert!(
            err.contains("timed out waiting for reply"),
            "unexpected error: {err}"
        );
        assert!(started.elapsed() < Duration::from_secs(1));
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
    fn fallback_command_enforces_timeout() {
        let started = Instant::now();
        let err = run_stdout_command_with_timeout(
            "/bin/sh",
            &["-c".to_string(), "exec sleep 30".to_string()],
            &[("PATH".to_string(), "/usr/bin:/bin".to_string())],
            Duration::from_millis(150),
        )
        .unwrap_err();
        assert!(err.contains("timed out"), "unexpected error: {err}");
        assert!(started.elapsed() < Duration::from_secs(2));
    }
}
