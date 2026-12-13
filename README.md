<p align="center">
  <img src="assets/hero.jpg" alt="tezzer" width="100%">
  <br>
  <em>Persistent, not fast — it never loses its way, and never hides the trail.</em>
</p>

# <img src="assets/logo.png" alt="" width="28" align="top"> tezzer

[![License: Apache 2.0](https://img.shields.io/badge/license-Apache--2.0-blue.svg)](LICENSE)
[![ci](https://github.com/kuriyama/tezzer/actions/workflows/ci.yml/badge.svg)](https://github.com/kuriyama/tezzer/actions/workflows/ci.yml)

> 日本語のコンセプト概要は [README.ja.md](README.ja.md) にあります。

tezzer is a lightweight terminal transport that combines the transparency of
SSH with persistent sessions and automatic reconnection. Like a snail, it
carries its shell on its back — so a dropped connection, a sleeping laptop, or
a change of network is just tezzer pulling back in for a moment.

Close your laptop, switch networks, or restart your terminal client: the remote
session keeps running, and you pick it up where it is.

tezzer forwards PTY output as raw bytes instead of reconstructing the screen,
so your local terminal keeps its native behavior: scrollback, hyperlinks,
clipboard integration, graphics, and notifications work as far as they would
over raw SSH. It is not a terminal emulator or a multiplexer; it is the wire
between your terminal and a remote PTY, built to survive interruptions — and
to show you when the wire is in trouble (RTT, packet loss, output it had to
drop, input that never arrived) instead of hiding it.

> **If raw SSH would not do it, tezzer should not do it either.**

The same rule applies to security: tezzer introduces no authentication scheme
of its own. Trust is bootstrapped over SSH — the client obtains a session key
over an SSH-forwarded Unix socket, and the terminal traffic then runs over QUIC
(UDP, TLS 1.3), accepting only peers that prove knowledge of that key. Reaching
a tezzer session requires the same SSH access you already have. Details in the
[security model](docs/security-model.md).

> ⚠️ tezzer is **pre-1.0**. The wire protocol and command-line interface may
> change without notice until a 1.0 release.

## Why tezzer?

- **Come back to the same session.** A session is a PTY owned by the server,
  not by your connection. After sleep or a network outage the client
  reconnects on its own; after you detach or close the client, you reattach by
  name — from the same machine or another one.
- **Keep your terminal's own features.** Because the bytes pass through
  untouched, a feature your terminal adds tomorrow works over tezzer without
  tezzer having to learn about it. Full-screen apps such as `less`, `vim`,
  `tmux`, `zellij`, and `screen` behave as they do over SSH.
- **Use the SSH access you already have.** No new accounts, keys, or daemons
  running as root: `tezzer-ssh` starts a per-user `tezzerd` over SSH when
  needed.
- **See what the transport is doing.** `Ctrl-^ i` shows the path, RTT, and
  output freshness; per-session stats record loss and reordering. When output
  has to be dropped or input did not arrive, tezzer says so.

What it does not promise: output is kept in bounded buffers, not forever, and
every terminal feature still depends on your terminal supporting it. See
[Design choices and trade-offs](#design-choices-and-trade-offs).

## Installation

Install `tezzer` and `tezzer-ssh` on the machine you type on, and `tezzerd` on
each host you connect to (it must be on the `PATH` of a non-interactive SSH
command there). Every package below contains all three.

### Release binaries

Download a tarball from the latest release (asset URLs are stable across
releases):

```bash
curl -fsSL https://github.com/kuriyama/tezzer/releases/latest/download/tezzer_linux_amd64.tar.gz | tar xz
sudo install tezzer_linux_amd64/tezzer tezzer_linux_amd64/tezzerd tezzer_linux_amd64/tezzer-ssh /usr/local/bin/
```

Tarballs exist for `linux`, `darwin`, and `freebsd`, each on `amd64` and
`arm64` (e.g. `tezzer_freebsd_arm64.tar.gz`). FreeBSD binaries are
cross-compiled and not yet CI-tested on real hardware. For Linux, `.deb` and
`.rpm` packages (installing into `/usr/bin`) are also attached to each
[release](https://github.com/kuriyama/tezzer/releases), along with
`SHA256SUMS`. All release artifacts carry build provenance attestations.

### macOS (Homebrew)

```bash
brew tap kuriyama/tezzer
brew install tezzer
```

See [kuriyama/homebrew-tezzer](https://github.com/kuriyama/homebrew-tezzer)
for the formula.

### From source

```bash
git clone https://github.com/kuriyama/tezzer
cd tezzer
make build
sudo install bin/tezzerd bin/tezzer scripts/tezzer-ssh /usr/local/bin/
```

`make build` produces `bin/tezzerd` (server) and `bin/tezzer` (client);
`tezzer-ssh` is a shell script. Requires Go 1.26+.

## Quick start

### Remote (over SSH)

```bash
tezzer-ssh myserver run --name work     # myserver = any ssh(1) target
```

This connects to `myserver` over SSH, starts `tezzerd` there if it is not
running, and creates a session named `work` running your login shell.

In that shell, start something that keeps printing (`sh -c` makes it work
whatever your login shell is):

```sh
sh -c 'while true; do date; sleep 1; done'
```

Detach with `Ctrl-^ .` (Ctrl-Shift-6, then a period). The loop keeps running
on the server. Wait a little, then reattach:

```bash
tezzer-ssh myserver resume --name work
```

`--name` is attach-or-create, so running the same `run --name work` again
would attach as well (see [named sessions](docs/usage.md#named-sessions)).
You are back in the same shell, and the lines printed while you were away are
replayed before the live output continues. You do not need to do anything for
a network change or a sleeping laptop while attached: the client reconnects on
its own. Press `Ctrl-C` to stop the loop, then `exit`; the session ends with
its shell.

A new session needs a QUIC connection: if UDP from your machine cannot reach
the server within 15 seconds, the session is closed (`QUIC_TIMEOUT`).
Attaching to an existing session still works over the SSH connection alone,
without roaming, while the client retries QUIC in the background. Network
requirements and NAT are covered in [deployment.md](docs/deployment.md).

### Local (same host)

```bash
tezzerd      # start the server (listens on a Unix domain socket)
tezzer       # connect; creates and attaches a session running your shell
```

## Everyday workflows

### Working without a remote multiplexer

If you run tmux or screen on the remote host only so that your shells survive
a dropped connection, tezzer can take over that part and leave window
management to your local terminal — where tabs, splits, native scrollback, and
copy-paste already work the way you expect, with no prefix-key nesting.

The recipe is **one named session per local tab**:

```bash
tezzer-ssh myserver run --name work     # tab 1
tezzer-ssh myserver run --name agent    # tab 2
```

The same command creates the session the first time and reconnects to it every
time after — across sleep, network changes, and client restarts. To see what
is running on a host: `tezzer-ssh myserver list`.

Trade-offs compared to a remote tmux:

- The window layout lives in your local terminal, so a different device does
  not inherit it; you reattach by name instead.
- tmux features beyond persistence (remote panes, copy-mode, scripted layouts)
  are not replaced. Multiple clients *can* attach the same tezzer session, so
  simple session sharing still works.

This workflow is optional — tmux, screen, and zellij run unchanged over tezzer
(`tezzer-ssh myserver run -- tmux new -A`) if you prefer them.

### Running AI agents and other long-running tools

A coding agent on a remote host is a session that runs for hours, prints a
lot, and occasionally needs your attention; so is a long build. One named
session per task:

```bash
tezzer-ssh myserver run --name agent -A -- claude
tezzer-ssh myserver resume --name agent -A        # later, from anywhere
```

- **It keeps working while you are away.** Close the laptop, change networks,
  and come back by name.
- **`-A` forwards your SSH agent**, so `git push` inside the session keeps
  working after every reattach (pass `-A` again when you reattach). Use it
  only where you would use `ssh -A`; see
  [SSH agent forwarding](docs/usage.md#ssh-agent-forwarding--a).
- **Exit codes come back.** `tezzer-ssh myserver run -- claude -p "..."`
  survives disconnects that would kill a plain SSH session and still returns
  the command's exit code. To be notified when a detached session's command
  exits, whatever its status:
  `tezzer-ssh myserver wait --name agent; notify-send "agent exited: $?"`
  (use `&&` instead to be notified only on success).
- **Look without touching.** `tezzer-ssh myserver peek --name agent` attaches
  read-only: output flows, input never does.
- **Attention signals arrive.** The terminal bell and desktop-notification
  sequences (OSC 9, OSC 777, OSC 99) reach your local terminal byte-exact;
  whether they become a notification is up to your terminal (WezTerm, kitty,
  iTerm2, and others support them). A remote tmux or mosh passes only the
  bell by default; what was measured is in
  [tezzer vs mosh](docs/mosh-comparison.md). Output replayed when you
  reattach includes these sequences, so a notification may fire again then.

### Persistent port forwarding

`-L`, `-R`, and `-N` work like their `ssh` counterparts and ride the same QUIC
connection as the terminal:

```bash
tezzer-ssh myserver run --name work -L 8080:localhost:3000 -- zsh
tezzer-ssh myserver forward --name work -R 9222:localhost:9222   # tunnels only
```

When the connection survives a network change (QUIC migration), so do the
forwarded TCP connections in flight. After a full reconnect, in-flight
connections are closed but the tunnels accept new ones as soon as the client is
back. An `-L` tunnel belongs to the client that opened it; an `-R` port belongs
to the server and outlives short disconnects. Details in
[port-forwarding.md](docs/port-forwarding.md).

## Design choices and trade-offs

tezzer deliberately does not:

- emulate a terminal or reconstruct screen state (no VT parser, no screen diff);
- rewrite or filter escape sequences in normal data transfer;
- manage windows or panes;
- authenticate users itself (SSH does);
- persist running sessions to disk.

That keeps it small and predictable, and it means accepting these trade-offs:

- **Output buffers are bounded.** Each session keeps recent output in memory
  (4 MB raw plus 32 MB compressed, at most 72 hours). Beyond that, the oldest
  output is dropped and you are told.
- **Undelivered input is not replayed.** Keystrokes typed while the connection
  was down are discarded, not sent hours later; the client tells you how many
  bytes were lost.
- **Sessions do not survive `tezzerd` exiting.** A planned restart with
  `SIGUSR2` hands sessions over to the new binary, but a crash, an OOM kill, or
  a host reboot loses them.
- **No predictive local echo.** Your echo latency is the network RTT; mosh's
  prediction requires the terminal emulation tezzer avoids. See
  [tezzer vs mosh](docs/mosh-comparison.md).
- **Output replay is byte-exact, side effects included.** Output replayed on
  reattach may trigger terminal notifications or clipboard writes (OSC 52)
  again: tezzer does not interpret escape sequences to tell display data from
  commands with side effects.
- **Transparency covers the data stream, not tezzer's own status.** To report
  the transport's state (on a key such as `Ctrl-^ i`, or on connection
  changes), the client briefly draws a status line over the top row of your
  terminal. See the
  [design philosophy](docs/design-philosophy.md#explicit-short-lived-local-intervention).

## Documentation

**Using tezzer**

- [Usage](docs/usage.md) — every command and option, named sessions, `-A`,
  keyboard shortcuts, the status line
- [Port forwarding](docs/port-forwarding.md) — `-L`, `-R`, `-N`, and what
  survives roaming and reconnects

**Running and maintaining tezzerd**

- [Deployment](docs/deployment.md) — UDP and NAT requirements, systemd,
  zero-downtime restarts, logs and debugging

**Understanding the design**

- [Design philosophy](docs/design-philosophy.md) — the guiding rule and the
  non-goals
- [tezzer vs mosh](docs/mosh-comparison.md) — what each approach gives up
- [Architecture](docs/architecture.md) — components, buffers, reconnection
- [Protocol](docs/protocol.md) — streams, frames, migration and reconnect
- [Architecture Decision Records](docs/adr/) — why, including rejected options

**Contributing and security**

- [Contributing](CONTRIBUTING.md) — how to build, test, and send changes
- [Security model](docs/security-model.md) — what is and is not protected
- [Security policy](SECURITY.md) — how to report a vulnerability

## License

Licensed under the [Apache License 2.0](LICENSE).
