# Using tezzer

This is the reference for day-to-day use: the commands, how sessions are
selected, and what the client shows you while connected. For a first look, see
the [README](../README.md). Port forwarding has its own page,
[port-forwarding.md](port-forwarding.md), and running `tezzerd` on a server is
covered in [deployment.md](deployment.md).

## The three commands

| Command | Runs on | Role |
|---|---|---|
| `tezzerd` | the host whose shells you want | Owns the PTYs and their output buffers. Listens on a Unix domain socket for control, and on UDP for QUIC. |
| `tezzer` | your machine | The client. Talks to `tezzerd` over the Unix socket (forwarded over SSH for remote use), then moves terminal I/O over QUIC. |
| `tezzer-ssh` | your machine | A shell script that starts `tezzerd` on the remote host if needed, forwards its socket over SSH, and runs `tezzer`. |

For remote use, the client machine needs `tezzer`, `tezzer-ssh`, and `ssh`; the
remote host needs `tezzerd` on the `PATH` of a non-interactive SSH command.

## `tezzer-ssh` wrapper

```bash
tezzer-ssh <ssh-target> <subcommand> [options] [-- <cmd> [args...]]
```

`<ssh-target>` is anything `ssh(1)` understands: a hostname or a `Host` alias
from your SSH config.

Subcommands:

```bash
tezzer-ssh myserver run                  # run a new session with your login shell
tezzer-ssh myserver run -- tmux new -A   # run a new session with a command
tezzer-ssh myserver run --name work      # named session (attach-or-create)
tezzer-ssh myserver run --name work -- zsh   # the same, running zsh when created
tezzer-ssh myserver list                 # list sessions
tezzer-ssh myserver resume               # attach the most recent session
tezzer-ssh myserver resume --session <id>
tezzer-ssh myserver resume --name work   # attach-or-create by name
tezzer-ssh myserver forward --name work -L 8080:localhost:3000   # tunnels only
tezzer-ssh myserver info --session <id>
tezzer-ssh myserver kill --session <id>
tezzer-ssh myserver wait --name build    # block until the session command exits
                                         # (exit code propagated)
tezzer-ssh myserver peek --name agent    # read-only attach (never sends input)
tezzer-ssh myserver run --ipv4-only -- tmux new -A
tezzer-ssh myserver version              # local tezzer + remote tezzerd versions
tezzer-ssh -version                      # local tezzer version only
```

Without a command (or with nothing after `--`), `run` starts your login shell
on the server, as `ssh` does. Other options before `--` (`-A`, `-L`, `-R`, `--ipv4-only`, ...)
are passed through to `tezzer`.

`tezzer-ssh myserver version` shows the local `tezzer`, the `tezzerd` actually
running on the remote host, and the `tezzerd` installed there. If the last two
differ, the server was upgraded but not restarted. It does not start `tezzerd`.

If `tezzerd` is not running on the remote host, `tezzer-ssh` starts it without
arguments, so sessions get random UDP ports. If you rely on a fixed UDP port
with router port forwarding, pass the server arguments via
`TEZZER_SERVER_ARGS` (used only when `tezzer-ssh` auto-starts `tezzerd`), or
run `tezzerd` persistently (see
[deployment.md](deployment.md#running-tezzerd-as-a-systemd-user-service)):

```bash
TEZZER_SERVER_ARGS="--udp-port 7020" tezzer-ssh myserver run -- zsh
```

Environment variables read by `tezzer-ssh`:

- `TEZZER_CLIENT` / `TEZZER_SERVER` — paths of the `tezzer` and `tezzerd`
  binaries (default: `tezzer` / `tezzerd`).
- `TEZZER_SERVER_ARGS` — arguments for an auto-started `tezzerd`.
- `TEZZER_INSTANCE` — run a separate `tezzerd` side by side, on its own socket
  (`tezzer-<name>.sock`). Combine with `TEZZER_CLIENT` / `TEZZER_SERVER` to
  point at a different build.

Run `tezzer-ssh --help` for the full usage text.

## Sessions

A session is one PTY running one command on the server. It lives in `tezzerd`,
not in the client: it keeps running while no client is attached, and any
number of clients can attach to it.

### Creating and attaching

```bash
tezzer                       # create + attach a session running your login shell (as ssh does)
tezzer -cmd zsh              # create a session running a specific command
tezzer -cmd tmux -- new -A   # with -cmd, args after -- are passed to that command
tezzer -- tmux new -A        # everything after -- is the command + args
tezzer -resume               # attach to the most recent session
tezzer -session <id>         # attach to a specific session
tezzer -name work            # attach the session named "work", or create it
```

These run on the server host itself; through `tezzer-ssh` the same choices are
`run`, `resume`, `resume --session`, and `--name`.

### Named sessions

`-name` (`--name` in `tezzer-ssh`) is **attach-or-create**, like
`tmux new -A -s work`: if a session with that name exists, the client attaches
to it; otherwise it creates one with that name. This holds for both
`run --name` and `resume --name`:

```bash
tezzer-ssh myserver run --name work      # creates "work" with your login shell, or attaches
tezzer-ssh myserver resume --name work   # exactly the same
tezzer-ssh myserver run --name work -- zsh   # creates "work" running zsh, or attaches
```

When the session already exists, the command you give is not used; the client
says so (`Session "work" already exists (running ...); the given command ...
is not used`) and attaches. `-name` cannot be combined with `-session` or
`-resume`.

The commands that only make sense for an existing session — `wait`, `peek`,
and `forward` (`-N`) — never create one; they fail with
`no active session named "..."` instead.

### Listing, inspecting, and killing

```bash
tezzer -list                 # list sessions and exit
tezzer -list -json           # same, as JSON (for scripting; also works with -info/-stats)
tezzer -info <id>            # show session info and exit
tezzer -kill <id>            # kill a session and exit
tezzer -stats <id>           # show the stats written by Ctrl-^ s
tezzer -logs <id>            # show the client log for a session
```

`tezzer -list` also shows the server-wide state of remote port forwards (`-R`)
at the end; see [port-forwarding.md](port-forwarding.md#listing-forwards).

### Exit status, `wait`, and `peek`

**Exit status is propagated like ssh.** When the session's command exits while
you are attached, the client exits with the same status code (signal death maps
to 128+signal, following shell convention). Detaching returns 0 — the session
is still running. A session killed with `Ctrl-^ q` or `tezzer -kill` also
returns 0.

```bash
tezzer -wait -name work      # wait until the session's command exits, then exit
                             #   with its code (select via -session/-resume/-name)
tezzer -peek -name work      # read-only attach: watch the session without any
                             #   risk of sending keystrokes (or resizing its PTY)
```

`-wait` does not attach; it cannot be combined with `-N`, `-A`, `-L`, `-R`, or
`-peek`. `-peek` streams output but never sends input or resizes the PTY;
detach with `Ctrl-^ .` as usual.

### Versions

```bash
tezzer -version              # print version, commit, and build time (tezzerd -version too)
tezzer -server-version       # print the running tezzerd's version
```

## Client (`tezzer`) options

The full set of client flags, for reference:

```bash
tezzer -addr-unix /path.sock # tezzerd's socket (default: $XDG_RUNTIME_DIR/tezzer.sock
                             #   or ~/.tezzer/tezzer.sock; tezzer-ssh sets TEZZER_SOCKET)
tezzer -ipv4-only            # IPv4 only
tezzer -escape-key '~'       # change the escape prefix (default: ^, i.e. Ctrl-^)
tezzer -A                    # SSH agent forwarding (see below)
tezzer -L 8080:localhost:3000   # local port forward (see port-forwarding.md)
tezzer -R 9222:localhost:9222   # remote port forward (see port-forwarding.md)
tezzer -N -name work -L ...     # forward-only attach, no terminal I/O
tezzer -list-forwards        # forwards of every tezzer client on this machine
```

Run `tezzer -h` for the complete list with descriptions.

## Server (`tezzerd`) options

```bash
tezzerd                          # listen on the default Unix domain socket
tezzerd --listen-unix /path.sock # custom socket path
tezzerd --udp-port 7020          # fixed UDP port (otherwise auto-assigned)
tezzerd --stun-server host:port  # STUN server for NAT traversal
tezzerd --ipv4-only              # IPv4 only
tezzerd --max-sessions 20        # limit active sessions (0 = unlimited, default)
tezzerd --no-tcp-forwarding      # disable -L and -R for all sessions
tezzerd --no-agent-forwarding    # disable -A for all sessions
tezzerd --check-nat              # one-shot NAT diagnosis and exit
tezzerd -version                 # print version, commit, and build time
tezzerd -handover-version        # print the state format used by zero-downtime restarts
```

`tezzerd` accepts client connections over a Unix domain socket; only the same
UID as the server may connect. Remote clients reach it by forwarding that
socket over SSH (see [`tezzer-ssh`](#tezzer-ssh-wrapper)). Network
requirements, `--check-nat`, and running it as a service are covered in
[deployment.md](deployment.md).

## SSH agent forwarding (`-A`)

`-A` makes your local SSH agent (`$SSH_AUTH_SOCK`) available inside the
session, like `ssh -A`. It is off by default.

```bash
tezzer-ssh myserver run --name agent -A -- zsh
tezzer-ssh myserver resume --name agent -A
```

- **It is enabled at creation.** The session gets a `$SSH_AUTH_SOCK` that
  points at a socket owned by `tezzerd`, and that path stays valid for the
  life of the session — so programs in a long-lived shell (or a tmux inside
  it) do not end up holding a dead agent socket after a reconnect. A session
  created without `-A` cannot have it added later.
- **Each attaching client must pass `-A` too.** The agent requests are relayed
  to a client that attached with `-A`; if several did, to the one that
  attached last. While no such client is attached, agent requests fail, just as
  they would with `ssh -A` while disconnected.
- `-A` cannot be combined with `-N`, `-peek`, or `-wait`. `tezzerd
  --no-agent-forwarding` disables it server-wide.

Use it with the same care as `ssh -A`. Anyone who can use the session's agent
socket on the server can ask your agent to sign with your keys while a client
is attached; tezzer expects one `tezzerd` per user (see the
[security model](security-model.md#ssh-agent-forwarding--a)), but do not use `-A` on hosts whose other
administrators you do not trust. The relay switches to the most recently
attached `-A` client without any notice: if you attach to the same session from
machines with different keys (say, a work and a personal laptop), `git push`
inside the session may sign with the keys you did not expect. Check with
`ssh-add -l` after reattaching in such setups.

## Keyboard shortcuts (while connected)

The escape prefix is `Ctrl-^` (Ctrl-Shift-6) by default; change it with
`tezzer -escape-key`.

- `Ctrl-^ .` — detach from the session
- `Ctrl-^ i` — show connection status (session name, path, RTT, output freshness).
  The path is a fixed two-letter column: `Q4` / `Q6` for QUIC over IPv4 / IPv6,
  `UD` while running over the Unix socket only (SSH), followed by the state
  when not connected, e.g. `Q4 recovering` or `UD retrying QUIC`.
  With port forwards it also shows `fwd:<active>/<defined>` and
  `rfwd:<active>/<defined>` with their ports.
  For ten minutes after input was lost (see below) it also shows the
  beginning of that input, e.g. `lost:"make dep…"(23B)`
- `Ctrl-^ h` — show help
- `Ctrl-^ s` — write stats to `~/.tezzer/stats/<session>.stats.json` (see `tezzer -stats`)
- `Ctrl-^ d` — toggle debug output
- `Ctrl-^ q` — kill the session
- `Ctrl-^ r` — reset scroll region and clear the screen
- `Ctrl-^ f` — force a full server-side redraw

## Status line

All of these flash a single status line at the top of the terminal for a few
seconds; they do not restore whatever was there before. Full-screen apps
repaint that row only when they next redraw it, so a top bar that rarely
changes (Zellij's tab bar, tmux with `status-position top`) can stay blank.
The client also uses this line on its own for connection state changes
(attaching, recovering, QUIC retries) and stall warnings. Why tezzer draws
anything on your terminal at all is explained in the
[design philosophy](design-philosophy.md#explicit-short-lived-local-intervention).

### Lost input

Input typed while the connection is down, or sent just before it dropped and
never delivered, is discarded rather than replayed after the recovery, so a
command typed before the laptop lid closed does not run hours later. When
the connection comes back, the status line says how many bytes did not reach
the session; `Ctrl-^ i` shows their beginning, to help you remember where you
were typing. That beginning is shown on screen only and never written to the
client log, since the input may include a password; when more than the last
64 KB sent was lost, only the count is known.

### Experimental settings

Experimental: with `TEZZER_STATUS=redraw`, the client nudges the remote app
to repaint (the same resize trick as `Ctrl-^ f`) right after the status line
is cleared, but only while it has seen the app switch to the alternate
screen. Plain shells and inline TUIs are left alone. The inferred state
(`scr:alt` / `scr:main` / `scr:unknown`) is shown in `Ctrl-^ i`, and
transitions are recorded in the client log.

Experimental: with `TEZZER_STATUS=off`, notifications you did not ask for
(the attach banner, connection state changes, stall warnings, ...) are not
drawn at all and only go to the client log (`tezzer -logs <session>`).
Status lines you request with a key (`Ctrl-^ i`, `Ctrl-^ h`, ...) are still
shown.

## Client log files

The client writes logs to `~/.tezzer/logs/`; see
[deployment.md](deployment.md#client-log-files) for details and for
debugging connection problems.
