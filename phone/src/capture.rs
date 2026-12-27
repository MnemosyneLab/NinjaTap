//! Captures the main display as PNG.
//!
//! On Android, NinjaTap runs a resident child worker (`ninjatap --capture-worker <ppid>`)
//! under `AID_GRAPHICS` (uid 1003) that talks directly to SurfaceFlinger via
//! `captureDisplayById` with `captureSecureLayers = true` and `allowProtected = false`.
//!
//! The worker is owned and spawned exclusively by a dedicated permanent supervisor thread
//! (never an ephemeral Tokio blocking thread) so Linux `PR_SET_PDEATHSIG` stays bound to
//! a thread that lives as long as `ninjatap` itself. Every pipe read/write and fallback
//! invocation enforces a hard monotonic deadline via `poll(2)` so a wedged child is
//! immediately killed, reaped, and never strands the HTTP capture semaphore.

use std::ffi::{c_int, c_short, c_ulong};
use std::io::{self, Read};
#[cfg(any(target_os = "android", test))]
use std::io::Write;
use std::os::fd::{AsFd, AsRawFd, RawFd};
use std::process::{Child, Command, Stdio};
#[cfg(any(target_os = "android", test))]
use std::process::{ChildStdin, ChildStdout};
#[cfg(any(target_os = "android", test))]
use std::sync::mpsc;
use std::time::{Duration, Instant};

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
const FALLBACK_TIMEOUT: Duration = Duration::from_secs(6);

const POLLIN: c_short = 0x0001;
#[cfg(any(target_os = "android", test))]
const POLLOUT: c_short = 0x0004;
const POLLERR: c_short = 0x0008;
const POLLHUP: c_short = 0x0010;
const POLLNVAL: c_short = 0x0020;

#[repr(C)]
struct PollFd {
    fd: c_int,
    events: c_short,
    revents: c_short,
}

extern "C" {
    fn poll(fds: *mut PollFd, nfds: c_ulong, timeout: c_int) -> c_int;
}

#[derive(Debug, PartialEq, Eq)]
pub enum CaptureError {
    Failed,
}

#[cfg(target_os = "android")]
extern "C" {
    fn ninjatap_capture_worker_main(display_id: i64, expected_ppid: c_int) -> c_int;
}

pub fn run_worker(expected_ppid: i32) -> i32 {
    #[cfg(target_os = "android")]
    {
        let Ok(display_id) = device::DISPLAY_ID.parse::<i64>() else {
            eprintln!("capture-worker: invalid DISPLAY_ID {}", device::DISPLAY_ID);
            return 2;
        };
        unsafe { ninjatap_capture_worker_main(display_id, expected_ppid as c_int) }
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
    run_stdout_command_with_timeout(&program, &args, FALLBACK_TIMEOUT).map_err(|err| {
        eprintln!("screencap failed: {err}");
        CaptureError::Failed
    })
}

fn run_stdout_command_with_timeout(
    program: &str,
    args: &[String],
    timeout: Duration,
) -> Result<Vec<u8>, String> {
    let deadline = Instant::now() + timeout;
    let mut child = Command::new(program)
        .args(args)
        .stdin(Stdio::null())
        .stdout(Stdio::piped())
        .stderr(Stdio::null())
        .spawn()
        .map_err(|e| format!("spawn {program}: {e}"))?;
    let mut stdout = child
        .stdout
        .take()
        .ok_or_else(|| format!("missing stdout for {program}"))?;
    if let Err(e) = set_nonblocking(&stdout) {
        kill_and_reap(&mut child);
        return Err(format!("nonblocking stdout: {e}"));
    }

    let bytes = match read_to_end_deadline(&mut stdout, MAX_PNG_BYTES, deadline) {
        Ok(bytes) => bytes,
        Err(err) => {
            kill_and_reap(&mut child);
            return Err(err);
        }
    };

    let status = wait_with_deadline(&mut child, deadline)?;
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
                },
                WorkerTimeouts {
                    handshake: HANDSHAKE_TIMEOUT,
                    capture: CAPTURE_TIMEOUT,
                    budget: NATIVE_BUDGET,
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
}

#[cfg(any(target_os = "android", test))]
#[derive(Clone, Copy)]
struct WorkerTimeouts {
    handshake: Duration,
    capture: Duration,
    budget: Duration,
}

#[cfg(any(target_os = "android", test))]
struct Supervisor {
    tx: mpsc::Sender<mpsc::Sender<Result<Vec<u8>, String>>>,
}

#[cfg(any(target_os = "android", test))]
impl Supervisor {
    fn start(spec: WorkerSpec, timeouts: WorkerTimeouts) -> Result<Self, String> {
        let (tx, rx) = mpsc::channel::<mpsc::Sender<Result<Vec<u8>, String>>>();
        std::thread::Builder::new()
            .name("capture-supervisor".into())
            .spawn(move || supervisor_loop(spec, timeouts, rx))
            .map_err(|e| format!("spawn supervisor thread: {e}"))?;
        Ok(Self { tx })
    }

    fn capture(&self) -> Result<Vec<u8>, String> {
        let (reply_tx, reply_rx) = mpsc::channel();
        self.tx
            .send(reply_tx)
            .map_err(|_| "capture supervisor thread exited".to_string())?;
        reply_rx
            .recv()
            .map_err(|_| "capture supervisor dropped response".to_string())?
    }
}

#[cfg(any(target_os = "android", test))]
fn supervisor_loop(
    spec: WorkerSpec,
    timeouts: WorkerTimeouts,
    rx: mpsc::Receiver<mpsc::Sender<Result<Vec<u8>, String>>>,
) {
    let mut worker: Option<Worker> = None;
    while let Ok(reply) = rx.recv() {
        let result = run_supervised_capture(&mut worker, &spec, timeouts);
        let _ = reply.send(result);
    }
    // Channel closed (only in tests): tear down the child cleanly.
    drop(worker);
}

#[cfg(any(target_os = "android", test))]
fn run_supervised_capture(
    slot: &mut Option<Worker>,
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
            match Worker::spawn(spec, handshake_deadline) {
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
            *slot = None;
            last_err = "capture request exceeded overall time budget".to_string();
            break;
        }
        let capture_deadline = now + (overall_deadline - now).min(timeouts.capture);
        match slot.as_mut().unwrap().capture(capture_deadline) {
            Ok(bytes) => return Ok(bytes),
            Err(err) => {
                last_err = err;
                // Kill and reap the dead/hung worker before optional respawn.
                *slot = None;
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
    child: Child,
    stdin: Option<ChildStdin>,
    stdout: ChildStdout,
}

#[cfg(any(target_os = "android", test))]
impl Worker {
    fn spawn(spec: &WorkerSpec, deadline: Instant) -> Result<Self, String> {
        let mut child = Command::new(&spec.program)
            .args(&spec.args)
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .stderr(Stdio::inherit())
            .spawn()
            .map_err(|e| format!("spawn worker: {e}"))?;
        let stdin = match child.stdin.take() {
            Some(s) => s,
            None => {
                kill_and_reap(&mut child);
                return Err("missing worker stdin".to_string());
            }
        };
        let mut stdout = match child.stdout.take() {
            Some(s) => s,
            None => {
                kill_and_reap(&mut child);
                return Err("missing worker stdout".to_string());
            }
        };
        if let Err(e) = set_nonblocking(&stdin).and_then(|()| set_nonblocking(&stdout)) {
            kill_and_reap(&mut child);
            return Err(format!("set nonblocking pipes: {e}"));
        }

        let mut magic = [0u8; 4];
        if let Err(e) = read_exact_deadline(&mut stdout, &mut magic, deadline) {
            kill_and_reap(&mut child);
            return Err(format!("worker handshake failed: {e}"));
        }
        if magic != READY_MAGIC {
            kill_and_reap(&mut child);
            return Err(format!("unexpected worker handshake: {magic:?}"));
        }
        Ok(Self {
            child,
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
}

#[cfg(any(target_os = "android", test))]
impl Drop for Worker {
    fn drop(&mut self) {
        // Never perform a blocking write on drop; close stdin, SIGKILL, and reap.
        drop(self.stdin.take());
        kill_and_reap(&mut self.child);
    }
}

fn kill_and_reap(child: &mut Child) {
    let _ = child.kill();
    let _ = child.wait();
}

fn wait_with_deadline(child: &mut Child, deadline: Instant) -> Result<std::process::ExitStatus, String> {
    loop {
        match child.try_wait() {
            Ok(Some(status)) => return Ok(status),
            Ok(None) => {
                if Instant::now() >= deadline {
                    kill_and_reap(child);
                    return Err("command timed out waiting to exit".to_string());
                }
                std::thread::sleep(Duration::from_millis(5));
            }
            Err(e) => {
                kill_and_reap(child);
                return Err(format!("try_wait failed: {e}"));
            }
        }
    }
}

fn set_nonblocking<F: AsFd>(fd: &F) -> io::Result<()> {
    let flags = fcntl_getfl(fd).map_err(io::Error::from)?;
    fcntl_setfl(fd, flags | OFlags::NONBLOCK).map_err(io::Error::from)
}

fn poll_fd(fd: RawFd, events: c_short, deadline: Instant) -> io::Result<()> {
    loop {
        let now = Instant::now();
        if now >= deadline {
            return Err(io::Error::new(io::ErrorKind::TimedOut, "timed out"));
        }
        let rem_ms = (deadline - now).as_millis().clamp(1, i32::MAX as u128) as c_int;
        let mut pfd = PollFd {
            fd,
            events,
            revents: 0,
        };
        let rc = unsafe { poll(&mut pfd, 1, rem_ms) };
        if rc > 0 {
            if pfd.revents & POLLNVAL != 0 {
                return Err(io::Error::new(io::ErrorKind::BrokenPipe, "invalid pipe fd"));
            }
            if pfd.revents & (events | POLLHUP | POLLERR) != 0 {
                return Ok(());
            }
        } else if rc == 0 {
            return Err(io::Error::new(io::ErrorKind::TimedOut, "timed out"));
        } else {
            let err = io::Error::last_os_error();
            if err.kind() == io::ErrorKind::Interrupted {
                continue;
            }
            return Err(err);
        }
    }
}

#[cfg(any(target_os = "android", test))]
fn write_all_deadline<W: Write + AsRawFd>(
    writer: &mut W,
    mut buf: &[u8],
    deadline: Instant,
) -> io::Result<()> {
    let fd = writer.as_raw_fd();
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
                poll_fd(fd, POLLOUT, deadline)?;
            }
            Err(e) => return Err(e),
        }
    }
    Ok(())
}

#[cfg(any(target_os = "android", test))]
fn read_exact_deadline<R: Read + AsRawFd>(
    reader: &mut R,
    mut buf: &mut [u8],
    deadline: Instant,
) -> io::Result<()> {
    let fd = reader.as_raw_fd();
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
                poll_fd(fd, POLLIN, deadline)?;
            }
            Err(e) => return Err(e),
        }
    }
    Ok(())
}

fn read_to_end_deadline<R: Read + AsRawFd>(
    reader: &mut R,
    max_bytes: usize,
    deadline: Instant,
) -> Result<Vec<u8>, String> {
    let fd = reader.as_raw_fd();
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
                poll_fd(fd, POLLIN, deadline).map_err(|err| format!("read timed out: {err}"))?;
            }
            Err(e) => return Err(format!("read failed: {e}")),
        }
    }
}

#[cfg(any(target_os = "android", test))]
fn read_framed_png_deadline<R: Read + AsRawFd>(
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
        }
    }

    fn sh_spec(script: &str) -> WorkerSpec {
        WorkerSpec {
            program: "/bin/sh".to_string(),
            args: vec!["-c".to_string(), script.to_string()],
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
        };
        let sup = Supervisor::start(sh_spec(&script), timeouts).unwrap();
        let png = sup.capture().expect("supervisor should respawn and recover");
        assert_eq!(size(&png), Some((1264, 2736)));
        // Second call reuses the healthy resident worker immediately.
        let png2 = sup.capture().expect("resident worker should stay healthy");
        assert_eq!(size(&png2), Some((1264, 2736)));
    }

    #[test]
    fn fallback_command_enforces_timeout() {
        let started = Instant::now();
        let err = run_stdout_command_with_timeout(
            "/bin/sh",
            &["-c".to_string(), "exec sleep 30".to_string()],
            Duration::from_millis(150),
        )
        .unwrap_err();
        assert!(err.contains("timed out"), "unexpected error: {err}");
        assert!(started.elapsed() < Duration::from_secs(2));
    }
}
