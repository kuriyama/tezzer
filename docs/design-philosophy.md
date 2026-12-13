# Design Philosophy

tezzer is designed to operate at the same level of abstraction as raw SSH. Its
job is to move terminal input and output between a local terminal and a remote
PTY with minimal interference. It prioritizes correctness, transparency, and
compatibility over features.

## The guiding rule

> **If raw SSH would not do it, tezzer should not do it either.**

This is the primary lens for evaluating new features, changes, and
contributions.

## What tezzer does

- Lightweight, SSH-like terminal transport
- Transparent forwarding of PTY output (escape sequences preserved as-is)
- Compatibility with full-screen terminal applications
- Transport-level observability, especially for UDP: packet loss, local drops,
  reordering, delayed arrival, and RTT metrics

tezzer behaves like the "wire" between a remote PTY and a local terminal.

## What tezzer does not do (non-goals)

tezzer intentionally does not implement:

- **VT state tracking or differential screen sync.** Screen correctness is left
  to the terminal emulator. PTY output is relayed raw; cursor position, screen
  contents, and scroll regions are not tracked.
- **Interpreting, rewriting, or optimizing escape sequences.**
- **Disk persistence.** Restoring a running PTY process is not practical, so
  sessions live only in `tezzerd`'s memory: an exit, crash, or host reboot
  loses them (use systemd or similar to auto-restart the daemon). A planned
  restart with `SIGUSR2` is the exception — the process re-execs itself and
  hands its sessions to the new binary — but it is not a persistence
  mechanism. See [ADR 0002](adr/0002-no-disk-persistence.md) and
  [deployment](deployment.md#restarts-and-what-survives-them).
- **Session multiplexing / window management.** That is left to tmux/zellij/screen.
- **Acting as a terminal UI framework.**
- **Its own public-key authentication.** tezzer relies on SSH for that.
- **Multi-host / cluster features.** Single host, single binary.

If a feature requires understanding or reconstructing terminal state, it is
considered out of scope.

## Explicit, short-lived local intervention

Transparency is a promise about the **data stream**: bytes between the PTY and
your terminal pass through unchanged. tezzer takes no part in what the remote
application is trying to display. It does take responsibility for telling you
about its **own** state — the transport — and that is where observability
comes from. Keeping the two apart is what lets both hold.

So, separately from the data stream, the client may take **explicit,
short-lived** local control of the terminal in two cases: when the user
explicitly requests it (the escape-key commands `Ctrl-^ i/h/s/...`, see
[usage](usage.md#keyboard-shortcuts-while-connected)), and to report the
transport's own state — attaching, recovery, stalls, lost input, detach, and
fatal errors. In both cases the intervention is temporary and self-contained,
and it never modifies the bytes going to or coming from the PTY. The
experimental `TEZZER_STATUS=off` keeps the unrequested notices out of the
terminal and in the client log only.

These interventions flash a single reverse-video status line at the top of the
terminal for a few seconds, then blank it. This does **not** save or restore
whatever was actually on that row beforehand — tezzer keeps no screen buffer
to restore from (see "What tezzer does not do" above). The row is simply left
blank until something else overwrites it: full-screen applications repaint it
the next time they redraw that row (a rarely-changing top bar such as Zellij's
tab bar may stay blank for a while), and in a plain shell it stays blank until
new output reaches it. The experimental `TEZZER_STATUS=redraw` opts into
nudging alternate-screen apps to repaint right after the row is cleared. Because of this, an intervention's message must
fit within a single terminal row (assume ~80 columns) — anything that wraps
leaves stray content on a second row that nothing will ever clear.

Drawing on the terminal can still disturb what is on screen (see above); that
cost is accepted for these cases only. Outside them, tezzer does not alter
terminal behavior.

## Future direction

tezzer intentionally avoids becoming a terminal multiplexer, a remote UI
framework, or a virtual terminal emulator. Future work should preserve its role
as a transparent, predictable transport layer. Features that undermine this
should be rejected, or carefully isolated as explicit, opt-in behavior.
