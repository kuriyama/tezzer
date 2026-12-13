# Running tezzerd

How to run `tezzerd` on a server so that clients can reach it over QUIC, keep
it running across logouts and reboots, and upgrade it without losing sessions.
Command-line options are listed in [usage.md](usage.md#server-tezzerd-options).

## Network requirements

Two channels connect a client to `tezzerd`:

- **The control channel**: `tezzerd`'s Unix domain socket, forwarded over SSH
  by `tezzer-ssh`. This is where the client is trusted and receives the
  session key (see the [security model](security-model.md)).
- **The QUIC channel**: UDP from the client to `tezzerd`. Terminal I/O and port
  forwarding run here, and roaming and reconnection depend on it.

The client dials the server, so **the server must be reachable on UDP from the
client**: a public address, the same LAN, or a router that forwards a fixed
UDP port to it. The client may sit behind NAT. `tezzerd` advertises its
candidate addresses (loopback, LAN, and the public address learned via STUN)
and the client tries them in parallel.

By default each session gets its own random UDP port. With `--udp-port`, all
sessions share one fixed port, which is what you want behind a firewall or a
router port forward.

### When UDP does not get through

- **A new session needs QUIC.** If UDP cannot get through within 15 seconds,
  the session is closed and the client reports `QUIC_TIMEOUT`.
- **Attaching to an existing session works over SSH alone**, without roaming:
  `Ctrl-^ i` shows the path as `UD`. The client keeps retrying QUIC in the
  background every 15 seconds, says once on the status line when QUIC still
  is not up after about a minute, and switches over when a retry succeeds.

There is no relay for networks that block UDP entirely, and tezzer does no
hole punching. A server behind NAT is most reliably reached through a fixed
port forward; without one, whether clients outside its LAN can reach it
depends on the NAT. `--check-nat` (below) gives a first indication: it checks
how the NAT maps ports, not whether it lets unsolicited packets in.

### Diagnosing NAT: `tezzerd --check-nat`

`tezzerd --check-nat` probes two STUN servers from a single socket and reports,
per address family, your public address, the NAT mapping behavior
(endpoint-independent "cone" vs destination-dependent "symmetric"), and whether
the NAT preserves ports. Run it once on the server host to check whether the
NAT's mapping behavior is compatible with STUN-derived direct QUIC. Actual
inbound reachability also depends on the NAT's filtering behavior, which this
check does not test; when in doubt, set up a fixed port (`--udp-port`) with
router port forwarding instead. The
comparison server defaults to Cloudflare and can be overridden with
`--stun-server2` (the first one is `--stun-server`). It also reports the
same-LAN candidate address (the one used to skip a public-STUN round-trip when
client and server share a LAN), including which address family it resolved
from — handy for checking IPv4-only/IPv6-only/dual-stack behavior with a single
command.

### A fixed port with router port forwarding

```bash
tezzerd --udp-port 7020
```

Forward UDP 7020 on your router to the server and allow it through the host
firewall. Make sure every `tezzerd` you start uses the port: `tezzer-ssh`
auto-starts a plain `tezzerd` (random ports) when none is running, unless you
pass `TEZZER_SERVER_ARGS="--udp-port 7020"` or run `tezzerd` as a service
(below).

The UDP port accepts unauthenticated packets before the QUIC handshake; that is
a denial-of-service surface, not an authentication bypass. See the
[security model](security-model.md#the-quic-listen-port--pre-auth-traffic-exists)
for mitigations.

## Running tezzerd as a systemd user service

```bash
mkdir -p ~/.config/systemd/user

cat > ~/.config/systemd/user/tezzerd.service <<'EOF'
[Unit]
Description=tezzer terminal server
After=network.target

[Service]
Type=simple
ExecStart=/usr/local/bin/tezzerd --udp-port 7020
Restart=always
RestartSec=5
# By default (OOMPolicy=stop) systemd stops the whole unit when the OOM killer
# kills any process in it, so one memory-hungry program inside a session would
# take down tezzerd and every other session. Keep the rest running instead:
OOMPolicy=continue
# Environment needed for screen/tmux to behave correctly:
Environment=TERM=xterm-256color
Environment=SHELL=/bin/bash
# If you use GNU screen and sessions are not found, screen's socket directory
# may differ when launched from systemd. Set SCREENDIR to match your system,
# e.g. (path varies by distribution):
#   Environment=SCREENDIR=/run/screen/S-%u
# Commands given to `tezzer-ssh host run -- CMD` are looked up in tezzerd's
# PATH, which under systemd does not include directories your login shell
# adds (~/.local/bin, ~/.cargo/bin, ...). Add them if needed, e.g.:
#   Environment=PATH=%h/.local/bin:%h/.cargo/bin:/usr/local/bin:/usr/bin:/bin

[Install]
WantedBy=default.target
EOF

systemctl --user daemon-reload
systemctl --user enable --now tezzerd
```

Adjust `ExecStart` to where `tezzerd` is installed (`/usr/bin/tezzerd` with the
`.deb` / `.rpm` packages). If you already have a unit without `OOMPolicy=continue`,
add the line and run `systemctl --user daemon-reload`.

To keep the service running when you are not logged in (and to have it
running after a reboot before your first login — otherwise `tezzer-ssh` may
auto-start a plain `tezzerd` without `--udp-port` first):

```bash
loginctl enable-linger "$USER"
```

If GNU screen sessions are not found under systemd, check the actual socket
directory with `ls -la /run/screen/S-"$USER"/` and set `SCREENDIR` accordingly.

## Restarts and what survives them

Sessions live in `tezzerd`'s memory and are not written to disk
([ADR 0002](adr/0002-no-disk-persistence.md)). What happens to them depends on
how `tezzerd` stops:

| Event | Sessions |
|---|---|
| Planned restart with `SIGUSR2` (below) | Survive: PTYs, output buffers, and connection state are handed over; QUIC clients reconnect automatically |
| `tezzerd` exits (stopped, killed, crashed, OOM-killed) | Lost |
| Host reboot | Lost |

`Restart=always` brings `tezzerd` back after a crash, but not its sessions.

Running tmux or screen as a second layer of persistence needs care under
systemd. A tmux or screen server started from inside a tezzer session belongs
to the `tezzerd` unit's cgroup, so when the unit stops — including when
`tezzerd` crashes and systemd cleans up before restarting it — the server is
killed along with the sessions. A multiplexer server started outside the unit
(for example from a plain SSH login) is not affected: attaching to it from a
tezzer session only puts the client in the unit. `OOMPolicy=continue` above
keeps one OOM-killed program from stopping the unit, but does not change
this.

### Zero-downtime restart under systemd

After dropping a new binary in place (same path), send `SIGUSR2` to trigger
the self-exec restart: the running `tezzerd` replaces itself with the new
binary, keeping its PID, the PTYs, output buffers, and connection state. You do
not need to restart or upgrade the clients:

- Clients on QUIC (`Q4` / `Q6` in `Ctrl-^ i`) lose their connection once and
  reconnect on their own; the status line shows `UDS control lost (QUIC
  continuing)` and a reconnect. In-flight forwarded TCP connections are
  closed.
- Clients running over SSH only (`UD`) exit with `UDS read error: EOF`. The
  session is still there; resume it.
- To upgrade `tezzer` itself, detach and resume with the new binary.

The handover works only between versions that share its state format. When a
release changes the format, its changelog says that it cannot be reached with
a zero-downtime restart; in that case stop and start `tezzerd` instead
(`systemctl --user restart tezzerd`), which loses the sessions.

Before re-executing, `tezzerd` runs the new binary with `-handover-version` and
compares the format with its own. If they differ, or the new binary is too old
to answer, it does not restart: it logs

```text
handover failed, continuing without restart: <path> uses handover format 2, the running tezzerd uses 1. Restart tezzerd instead (sessions will be lost)
```

and keeps running the old binary with all sessions. This check is done by the
`tezzerd` that receives the signal, so it protects restarts from versions that
have it (later than 0.3.0). A running `tezzerd` 0.3.0 or earlier re-executes
without checking; across a format change, the sessions are then not restored,
the shells of the old sessions may keep running without being reachable until
`tezzerd` stops, and with `--udp-port` the new `tezzerd` exits because the port
is still held.

Send the signal to the **main process only**:

```bash
kill -USR2 $(systemctl --user show -p MainPID --value tezzerd)
```

Do not use `systemctl kill -s SIGUSR2 tezzerd`: its default `--kill-who=all`
signals every process in the unit's cgroup, including the shells/PTYs
tezzerd manages. Those child processes have no SIGUSR2 handler, so the
kernel's default action (terminate) kills them — breaking the very sessions
the restart is meant to preserve, with no error surfaced on the tezzerd side
(input silently stops reaching the PTY). If you must go through `systemctl`,
use `systemctl --user kill --kill-who=main -s SIGUSR2 tezzerd` instead.

The signal itself returns nothing to the sender. To see whether the restart
happened, check the log (`journalctl --user -u tezzerd`, or `tezzerd.log` next
to the socket when `tezzer-ssh` started `tezzerd`) for `handover: restored N
session(s)` or `handover failed, ...`, or run `tezzer-ssh myserver version`:
after a successful restart the running and installed `tezzerd` versions match.

### Checking versions after an upgrade

```bash
tezzer-ssh myserver version
```

shows the local `tezzer`, the `tezzerd` running on the remote host, and the
`tezzerd` installed there. If the last two differ, the binary was replaced but
`tezzerd` was not restarted, or a `SIGUSR2` restart was refused (see above). On the server itself, `tezzer -server-version`
prints the running version and `tezzerd -version` the installed one.

## Client log files

The client (including via `tezzer-ssh`) writes logs to
`~/.tezzer/logs/client-YYYYMMDD-HHmmss-<pid>.log`:

- Minimal logs (connection state, errors) are always written.
- With `TEZZER_DEBUG=1`, full debug output is also written.
- Files older than 7 days are deleted at startup.

`tezzer -logs <session>` shows the log for a session.

## Debugging connection problems

- `Ctrl-^ i` shows the current path (`Q4` / `Q6` / `UD`), its state, and RTT.
- `Ctrl-^ s` writes transport stats (loss, reordering, RTT, ...) for the
  session; read them with `tezzer -stats <session>` (`-json` for scripts).
- `Ctrl-^ d` toggles debug output for the running client; `TEZZER_DEBUG=1`
  enables it from the start and writes it to the log.
- When `tezzer-ssh` auto-starts `tezzerd`, the server log is written next to
  its socket on the remote host (`$XDG_RUNTIME_DIR/tezzerd.log`, or
  `~/.tezzer/tezzerd.log` without `XDG_RUNTIME_DIR`). Under systemd, use
  `journalctl --user -u tezzerd`.
- `tezzerd --check-nat` shows how the server's NAT maps ports (see above). It
  cannot tell whether the NAT lets unsolicited packets in, so when clients
  outside the LAN cannot connect, a fixed port forward is the reliable fix.
