//! The first R from the live Java listener is the health check. Only the
//! handshake can be retried. A command and its response use that same socket.
use std::io;
use std::os::unix::net::UnixStream;
use std::time::{Duration, Instant};

use crate::deadline::{read_exact_deadline, write_all_deadline};

type Result<T> = std::result::Result<T, &'static str>;

const READY: Duration = Duration::from_millis(600);
const RECOVERY: Duration = Duration::from_secs(2);
const WRITE: Duration = Duration::from_millis(500);
const REPLY: Duration = Duration::from_secs(16);
const BROADCAST: &[&str] = &[
    "activity",
    "broadcast",
    "--user",
    "0",
    "-n",
    "com.ninjatap.player/.WakeReceiver",
    "-a",
    "com.ninjatap.player.WAKE_BRIDGE",
];

// stdout from cmd is diagnostic only. Delivery to the app doesn't establish
// that its service, socket or listener thread is still alive.
fn acknowledged(bytes: &[u8]) -> bool {
    bytes.split(|b| *b == b'\n').any(|line| {
        line == b"Broadcast completed: result=1"
            || line.starts_with(b"Broadcast completed: result=1,")
    })
}

#[cfg(target_os = "android")]
fn run(args: &[&str], timeout: Duration) -> std::result::Result<Vec<u8>, String> {
    let args: Vec<String> = args.iter().map(|s| s.to_string()).collect();
    // The child needs no pairing values, socket name or TLS paths.
    crate::deadline::run_stdout_command_with_timeout("/system/bin/cmd", &args, &[], timeout, 4096)
}

/// Returns whether the configured abstract ScreenControlBridge socket is
/// currently listening in `/proc/net/unix`, without connecting or waking Java.
/// Returns `None` if no socket is configured or `/proc/net/unix` is unreadable.
#[cfg(target_os = "android")]
pub(crate) fn is_available() -> Option<bool> {
    let name = std::env::var("NINJATAP_SCREEN_SOCKET").ok()?;
    if name.is_empty() {
        return None;
    }
    let table = std::fs::read_to_string("/proc/net/unix").ok()?;
    Some(socket_listening(&table, &name))
}

#[cfg(any(target_os = "android", test))]
fn socket_listening(proc_net_unix: &str, socket_name: &str) -> bool {
    let mut target = String::with_capacity(socket_name.len() + 1);
    target.push('@');
    target.push_str(socket_name);
    proc_net_unix.lines().skip(1).any(|line| {
        let mut fields = line.split_whitespace();
        let Some(_num) = fields.next() else { return false };
        let Some(_refcount) = fields.next() else { return false };
        let Some(_protocol) = fields.next() else { return false };
        let Some(flags) = fields.next() else { return false };
        let Some(_sock_type) = fields.next() else { return false };
        let Some(_state) = fields.next() else { return false };
        let Some(_inode) = fields.next() else { return false };
        let Some(path) = fields.next() else { return false };
        let listening = u32::from_str_radix(flags, 16)
            .map(|bits| bits & 0x0001_0000 != 0)
            .unwrap_or(false);
        listening && path == target
    })
}

#[cfg(target_os = "android")]
pub(crate) fn control(command: u8, cancelled: impl Fn() -> bool) -> Result<String> {
    use rustix::net::{
        connect, socket_with, AddressFamily, SocketAddrUnix, SocketFlags, SocketType,
    };

    let name = std::env::var_os("NINJATAP_SCREEN_SOCKET").ok_or("screen_control_unavailable")?;
    let address = SocketAddrUnix::new_abstract_name(name.as_encoded_bytes())
        .map_err(|_| "screen_control_unavailable")?;
    let started = Instant::now();
    let result = exchange(
        command,
        cancelled,
        || {
            run(
                &["input", "keyevent", "KEYCODE_WAKEUP"],
                Duration::from_secs(3),
            )
            .map(|_| ())
            .map_err(|_| "screen_wake_failed")
        },
        || {
            // Linux AF_UNIX reports EAGAIN on a full backlog. Never let a
            // suspended listener block connect() past the host deadline.
            let fd = socket_with(
                AddressFamily::UNIX,
                SocketType::STREAM,
                SocketFlags::CLOEXEC | SocketFlags::NONBLOCK,
                None,
            )?;
            connect(&fd, &address)?;
            Ok(UnixStream::from(fd))
        },
        || match run(BROADCAST, Duration::from_secs(2)) {
            Ok(out) if acknowledged(&out) => "wake_ack",
            Ok(_) => "wake_unconfirmed",
            Err(_) => "wake_command_failed",
        },
        REPLY,
    );
    // Only emit fixed stage names and durations on the existing service pipe.
    // Never log socket names, command bytes, process output or reply data.
    trace(result.as_ref().err().copied().unwrap_or("reply"), started);
    result
}

// The pipe reader runs in the very process we may need to wake. Never
// block the request on a full pipe, even if the app has stopped draining it.
fn trace(event: &'static str, since: Instant) {
    use std::io::Write;
    use std::sync::{mpsc, OnceLock};
    type Event = (&'static str, u128);
    static QUEUE: OnceLock<Option<mpsc::SyncSender<Event>>> = OnceLock::new();
    let queue = QUEUE.get_or_init(|| {
        let (tx, rx) = mpsc::sync_channel::<Event>(32);
        std::thread::Builder::new()
            .name("bridge-log".into())
            .spawn(move || {
                for (phase, ms) in rx {
                    let _ = writeln!(io::stdout().lock(), "NINJATAP_BRIDGE {phase} {ms}");
                }
            })
            .ok()
            .map(|_| tx)
    });
    if let Some(tx) = queue {
        let _ = tx.try_send((event, since.elapsed().as_millis()));
    }
}

fn probe(
    connect: &mut impl FnMut() -> io::Result<UnixStream>,
    deadline: Instant,
) -> Result<UnixStream> {
    let mut socket = connect().map_err(|e| match e.kind() {
        io::ErrorKind::WouldBlock | io::ErrorKind::TimedOut => "screen_bridge_connect_timeout",
        _ => "screen_bridge_unavailable",
    })?;
    socket
        .set_nonblocking(true)
        .map_err(|_| "screen_bridge_unavailable")?;
    let mut byte = [0];
    read_exact_deadline(&mut socket, &mut byte, deadline).map_err(|e| match e.kind() {
        io::ErrorKind::TimedOut | io::ErrorKind::WouldBlock => "screen_bridge_ready_timeout",
        _ => "screen_bridge_ready_disconnected",
    })?;
    if byte != *b"R" {
        return Err("screen_bridge_invalid_ready");
    }
    Ok(socket)
}

fn phase_error(error: io::Error, timeout: &'static str) -> &'static str {
    if matches!(
        error.kind(),
        io::ErrorKind::TimedOut | io::ErrorKind::WouldBlock
    ) {
        timeout
    } else {
        "screen_bridge_disconnected"
    }
}

fn exchange(
    command: u8,
    cancelled: impl Fn() -> bool,
    wake_screen: impl FnOnce() -> Result<()>,
    mut connect: impl FnMut() -> io::Result<UnixStream>,
    wake_app: impl FnOnce() -> &'static str,
    reply_budget: Duration,
) -> Result<String> {
    let start = Instant::now();
    // Leave headroom within Go's 25s unlock / 20s lock request deadlines.
    let end = start + Duration::from_secs(if command == b'U' { 23 } else { 18 });
    if cancelled() {
        return Err("screen_control_cancelled");
    }
    // Java allows one second for the command once it accepts. Do not spend
    // any of that second starting a process or waiting for the display.
    if command == b'U' {
        wake_screen()?;
        trace("display_awake_requested", start);
    }
    let probing = Instant::now();
    let mut socket = match probe(&mut connect, end.min(probing + READY)) {
        Ok(socket) => socket,
        Err("screen_bridge_invalid_ready") => return Err("screen_bridge_invalid_ready"),
        Err(first) => {
            // The expired probe was dropped without sending any command.
            if cancelled() || Instant::now() >= end {
                return Err("screen_control_cancelled");
            }
            trace(first, probing);
            let waking = Instant::now();
            trace(wake_app(), waking);
            if cancelled() {
                return Err("screen_control_cancelled");
            }
            // The broadcast status alone cannot authorize a command. Even
            // when cmd times out, the listener may have resumed independently.
            probe(&mut connect, end.min(Instant::now() + RECOVERY))?
        }
    };

    if cancelled() {
        return Err("screen_control_cancelled");
    }
    // This is the single dispatch point. After it, even EOF means the
    // operation could have run. Keep holding both permits through the reply.
    write_all_deadline(&mut socket, &[command], end.min(Instant::now() + WRITE))
        .map_err(|e| phase_error(e, "screen_bridge_write_timeout"))?;
    let sent = Instant::now();
    trace("dispatched", start);
    let reply = read_reply(&mut socket, end.min(sent + reply_budget));
    trace("await_reply", sent);
    reply
}

fn read_reply(socket: &mut UnixStream, deadline: Instant) -> Result<String> {
    // Java sends one short ASCII line. A delayed close is not a timeout.
    let mut line = [0; 64];
    for i in 0..line.len() {
        read_exact_deadline(socket, &mut line[i..=i], deadline)
            .map_err(|e| phase_error(e, "screen_bridge_result_timeout"))?;
        if line[i] == b'\n' && i != 0 {
            return Ok(String::from_utf8_lossy(&line[..i]).into_owned());
        }
        if !line[i].is_ascii_lowercase() && line[i] != b'_' {
            return Err("screen_bridge_invalid_reply");
        }
    }
    Err("screen_bridge_invalid_reply")
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::cell::Cell;
    use std::io::{Read, Write};
    use std::net::Shutdown;

    fn pair(ready_and_reply: &[u8]) -> (UnixStream, UnixStream) {
        let (client, mut server) = UnixStream::pair().unwrap();
        server.write_all(ready_and_reply).unwrap();
        server
            .set_read_timeout(Some(Duration::from_secs(1)))
            .unwrap();
        (client, server)
    }

    fn sent(mut server: UnixStream) -> Vec<u8> {
        let mut bytes = vec![];
        server.read_to_end(&mut bytes).unwrap();
        bytes
    }

    #[test]
    fn display_wake_precedes_handshake_and_reply_does_not_require_close() {
        for command in *b"LU" {
            let awake = Cell::new(false);
            let (client, server) = pair(b"Rok\n");
            let mut stream = Some(client);
            let response = exchange(
                command,
                || false,
                || {
                    assert_eq!(command, b'U');
                    awake.set(true);
                    Ok(())
                },
                || {
                    assert_eq!(awake.get(), command == b'U');
                    Ok(stream.take().unwrap())
                },
                || panic!("healthy bridge must not broadcast"),
                Duration::from_millis(200),
            );
            assert_eq!(response.as_deref(), Ok("ok"));
            assert_eq!(sent(server), [command]);
        }
    }

    #[test]
    fn expired_probe_is_closed_empty_before_one_broadcast_and_fresh_handshake() {
        let (first, stale) = pair(b"");
        let (second, server) = pair(b"Rok\n");
        let mut streams = [first, second].into_iter();
        let woke = Cell::new(false);
        let response = exchange(
            b'U',
            || false,
            || Ok(()),
            || {
                if streams.len() == 1 {
                    assert!(woke.get());
                }
                Ok(streams.next().unwrap())
            },
            || {
                assert!(sent(stale).is_empty());
                woke.set(true);
                "wake_ack"
            },
            REPLY,
        );
        assert_eq!(response.as_deref(), Ok("ok"));
        assert_eq!(sent(server), b"U");
    }

    #[test]
    fn broadcast_ack_is_neither_sufficient_nor_required_for_dispatch() {
        for ack in ["wake_ack", "wake_unconfirmed", "wake_command_failed"] {
            let count = Cell::new(0);
            let res = exchange(
                b'L',
                || false,
                || panic!(),
                || {
                    count.set(count.get() + 1);
                    Err(io::ErrorKind::ConnectionRefused.into())
                },
                || ack,
                REPLY,
            );
            assert_eq!(count.get(), 2);
            assert_eq!(res.unwrap_err(), "screen_bridge_unavailable");
        }
        let (second, server) = pair(b"Rok\n");
        let mut streams = [Err(io::ErrorKind::WouldBlock.into()), Ok(second)].into_iter();
        let res = exchange(
            b'L',
            || false,
            || panic!(),
            || streams.next().unwrap(),
            || "wake_unconfirmed",
            REPLY,
        );
        assert_eq!(res.unwrap(), "ok");
        assert_eq!(sent(server), b"L");
    }

    #[test]
    fn cancellation_or_wrong_magic_prevents_input() {
        for magic in [b"R", b"?"] {
            let (client, server) = pair(magic);
            let mut stream = Some(client);
            let cancel = Cell::new(false);
            let res = exchange(
                b'U',
                || cancel.get(),
                || Ok(()),
                || {
                    cancel.set(true);
                    Ok(stream.take().unwrap())
                },
                || panic!(),
                REPLY,
            );
            assert_eq!(
                res.unwrap_err(),
                if magic == b"R" {
                    "screen_control_cancelled"
                } else {
                    "screen_bridge_invalid_ready"
                }
            );
            assert!(sent(server).is_empty());
        }
        let res = exchange(
            b'U',
            || false,
            || Err("screen_wake_failed"),
            || panic!(),
            || panic!(),
            REPLY,
        );
        assert_eq!(res.unwrap_err(), "screen_wake_failed");
    }

    #[test]
    fn cancellation_during_recovery_stops_before_reconnect() {
        let cancel = Cell::new(false);
        let mut attempts = 0;
        let res = exchange(
            b'L',
            || cancel.get(),
            || panic!(),
            || {
                attempts += 1;
                Err(io::ErrorKind::ConnectionRefused.into())
            },
            || {
                cancel.set(true);
                "wake_ack"
            },
            REPLY,
        );
        assert_eq!(attempts, 1);
        assert_eq!(res.unwrap_err(), "screen_control_cancelled");
    }

    #[test]
    fn second_probe_preserves_its_failure_stage_without_dispatch() {
        let (first, old) = pair(b"");
        let (second, new) = pair(b"");
        old.shutdown(Shutdown::Write).unwrap();
        new.shutdown(Shutdown::Write).unwrap();
        let mut sockets = [first, second].into_iter();
        let res = exchange(
            b'L',
            || false,
            || panic!(),
            || Ok(sockets.next().unwrap()),
            || "wake_unconfirmed",
            REPLY,
        );
        assert_eq!(res.unwrap_err(), "screen_bridge_ready_disconnected");
        assert!(sent(old).is_empty());
        assert!(sent(new).is_empty());
    }

    #[test]
    fn no_replay_after_partial_reply_lost_reply_or_timeout() {
        for (data, close, reason) in [
            (b"R".as_slice(), false, "screen_bridge_result_timeout"),
            (b"Rok", true, "screen_bridge_disconnected"),
            (b"Rbad content\n", false, "screen_bridge_invalid_reply"),
            (b"R\n", false, "screen_bridge_invalid_reply"),
        ] {
            let (client, server) = pair(data);
            if close {
                server.shutdown(Shutdown::Write).unwrap();
            }
            let mut stream = Some(client);
            let res = exchange(
                b'U',
                || false,
                || Ok(()),
                || Ok(stream.take().expect("second dispatch")),
                || panic!(),
                Duration::from_millis(30),
            );
            assert_eq!(res.unwrap_err(), reason);
            assert_eq!(sent(server), b"U");
        }
    }

    #[test]
    fn explicit_receiver_only_and_strict_acknowledgement() {
        assert!(BROADCAST.contains(&"com.ninjatap.player/.WakeReceiver"));
        assert!(BROADCAST.contains(&"com.ninjatap.player.WAKE_BRIDGE"));
        assert!(acknowledged(
            b"Broadcasting: Intent\nBroadcast completed: result=1\n"
        ));
        assert!(!acknowledged(b"Broadcast completed: result=10\n"));
        assert!(!acknowledged(b"Broadcast completed: result=0\n"));
    }

    #[test]
    fn detects_listening_abstract_bridge_socket_in_proc_net_unix() {
        let table = "\
Num       RefCount Protocol Flags    Type St Inode Path
0000000000000000: 00000002 00000000 00010000 0001 01 12345 @ninjatap-screen-abc
0000000000000001: 00000003 00000000 00000000 0001 03 12346 @ninjatap-screen-connected-only
0000000000000002: 00000002 00000000 00010000 0001 01 12347 /dev/socket/other
";
        assert!(socket_listening(table, "ninjatap-screen-abc"));
        assert!(!socket_listening(table, "ninjatap-screen-connected-only"));
        assert!(!socket_listening(table, "ninjatap-screen-missing"));
        assert!(!socket_listening("", "ninjatap-screen-abc"));
    }
}
