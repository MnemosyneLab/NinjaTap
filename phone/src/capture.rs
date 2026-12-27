//! Captures the main display as PNG.
//!
//! On Android, NinjaTap runs a resident child worker (`ninjatap --capture-worker`)
//! under `AID_GRAPHICS` (uid 1003) that talks directly to SurfaceFlinger via
//! `captureDisplayById` with `captureSecureLayers = true` and `allowProtected = false`.
//! If the native worker is unavailable, capture falls back to `/system/bin/screencap`.

#[cfg(any(target_os = "android", test))]
use std::io::Read;
#[cfg(target_os = "android")]
use std::io::Write;
use std::process::Command;
#[cfg(target_os = "android")]
use std::process::{Child, ChildStdin, ChildStdout, Stdio};
#[cfg(target_os = "android")]
use std::sync::{Mutex, OnceLock};

use crate::device;

pub const WORKER_FLAG: &str = "--capture-worker";
#[cfg(target_os = "android")]
const READY_MAGIC: [u8; 4] = *b"NTR1";
#[cfg(any(target_os = "android", test))]
const MAX_PNG_BYTES: usize = 32 * 1024 * 1024;

#[derive(Debug, PartialEq, Eq)]
pub enum CaptureError {
    Failed,
}

#[cfg(target_os = "android")]
extern "C" {
    fn ninjatap_capture_worker_main(display_id: i64) -> std::ffi::c_int;
}

pub fn run_worker() -> i32 {
    #[cfg(target_os = "android")]
    {
        let Ok(display_id) = device::DISPLAY_ID.parse::<i64>() else {
            eprintln!("capture-worker: invalid DISPLAY_ID {}", device::DISPLAY_ID);
            return 2;
        };
        unsafe { ninjatap_capture_worker_main(display_id) }
    }
    #[cfg(not(target_os = "android"))]
    {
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
    let output = Command::new(program)
        .args(&args)
        .output()
        .map_err(|_| CaptureError::Failed)?;
    if !output.status.success() || !output.stdout.starts_with(b"\x89PNG") {
        eprintln!(
            "screencap failed: {}",
            String::from_utf8_lossy(&output.stderr)
        );
        return Err(CaptureError::Failed);
    }
    Ok(output.stdout)
}

#[cfg(target_os = "android")]
fn native_png() -> Result<Vec<u8>, String> {
    static WORKER: OnceLock<Mutex<Option<Worker>>> = OnceLock::new();
    let mut guard = WORKER
        .get_or_init(|| Mutex::new(None))
        .lock()
        .map_err(|_| "capture worker lock poisoned".to_string())?;

    let mut last_err = String::new();
    for _ in 0..2 {
        if guard.is_none() {
            *guard = Some(Worker::spawn()?);
        }
        let result = guard.as_mut().unwrap().capture();
        match result {
            Ok(bytes) => return Ok(bytes),
            Err(err) => {
                last_err = err;
                // Tear down the worker and respawn once in case SurfaceFlinger restarted.
                *guard = None;
            }
        }
    }
    Err(last_err)
}

#[cfg(target_os = "android")]
struct Worker {
    child: Child,
    stdin: Option<ChildStdin>,
    stdout: ChildStdout,
}

#[cfg(target_os = "android")]
impl Worker {
    fn spawn() -> Result<Self, String> {
        let exe = std::env::current_exe().map_err(|e| format!("current_exe: {e}"))?;
        let mut child = Command::new(exe)
            .arg(WORKER_FLAG)
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .stderr(Stdio::inherit())
            .spawn()
            .map_err(|e| format!("spawn worker: {e}"))?;
        let stdin = child
            .stdin
            .take()
            .ok_or_else(|| "missing worker stdin".to_string())?;
        let mut stdout = child
            .stdout
            .take()
            .ok_or_else(|| "missing worker stdout".to_string())?;

        let mut magic = [0u8; 4];
        if let Err(e) = stdout.read_exact(&mut magic) {
            let _ = child.kill();
            let _ = child.wait();
            return Err(format!("worker failed before ready: {e}"));
        }
        if magic != READY_MAGIC {
            let _ = child.kill();
            let _ = child.wait();
            return Err(format!("unexpected worker handshake: {magic:?}"));
        }
        Ok(Self {
            child,
            stdin: Some(stdin),
            stdout,
        })
    }

    fn capture(&mut self) -> Result<Vec<u8>, String> {
        let stdin = self
            .stdin
            .as_mut()
            .ok_or_else(|| "worker stdin closed".to_string())?;
        stdin
            .write_all(b"C")
            .and_then(|()| stdin.flush())
            .map_err(|e| format!("worker write: {e}"))?;
        read_framed_png(&mut self.stdout)
    }
}

#[cfg(target_os = "android")]
impl Drop for Worker {
    fn drop(&mut self) {
        if let Some(mut stdin) = self.stdin.take() {
            let _ = stdin.write_all(b"Q");
            let _ = stdin.flush();
        }
        let _ = self.child.kill();
        let _ = self.child.wait();
    }
}

#[cfg(any(target_os = "android", test))]
fn read_framed_png(reader: &mut impl Read) -> Result<Vec<u8>, String> {
    let mut header = [0u8; 8];
    reader
        .read_exact(&mut header)
        .map_err(|e| format!("worker header read: {e}"))?;
    let (status, len) = parse_response_header(header);
    if status != 0 {
        return Err(format!("worker returned error status {status}"));
    }
    if len == 0 || len > MAX_PNG_BYTES {
        return Err(format!("invalid PNG payload length {len}"));
    }
    let mut png = vec![0u8; len];
    reader
        .read_exact(&mut png)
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
    use std::io;

    #[test]
    fn screencap_targets_the_main_display() {
        assert_eq!(
            command(),
            vec!["/system/bin/screencap", "-p", "-d", "4630946363286114434",]
        );
    }

    #[test]
    fn parses_framed_png_responses() {
        let mut frame = Vec::new();
        let payload = b"\x89PNG\r\n\x1a\n\x00\x00\x00\x0dIHDR\x00\x00\x04\xf0\x00\x00\x0a\xb0";
        frame.extend_from_slice(&0u32.to_be_bytes());
        frame.extend_from_slice(&(payload.len() as u32).to_be_bytes());
        frame.extend_from_slice(payload);

        let mut cursor = io::Cursor::new(frame);
        let png = read_framed_png(&mut cursor).unwrap();
        assert_eq!(png, payload);
        assert_eq!(size(&png), Some((1264, 2736)));
    }

    #[test]
    fn rejects_worker_errors_and_invalid_payloads() {
        let mut err_frame = Vec::new();
        err_frame.extend_from_slice(&5u32.to_be_bytes());
        err_frame.extend_from_slice(&0u32.to_be_bytes());
        assert!(read_framed_png(&mut io::Cursor::new(err_frame)).is_err());

        let mut bad_magic = Vec::new();
        bad_magic.extend_from_slice(&0u32.to_be_bytes());
        bad_magic.extend_from_slice(&4u32.to_be_bytes());
        bad_magic.extend_from_slice(b"JFIF");
        assert!(read_framed_png(&mut io::Cursor::new(bad_magic)).is_err());
    }
}
