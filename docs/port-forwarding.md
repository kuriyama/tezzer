# Port forwarding

tezzer forwards TCP ports over the same QUIC connection as the terminal, with
`ssh`-compatible `-L` and `-R` specs. Forwarding is on by default, as in SSH,
and can be disabled server-wide with `tezzerd --no-tcp-forwarding` (which
covers both `-L` and `-R`). The security side is in the
[security model](security-model.md#tcp-port-forwarding--l).

`-L` and `-R` look alike on the command line but are owned differently: an
`-L` tunnel belongs to the client that opened it, while an `-R` port belongs to
the server. Read their sections separately.

## Local forwards (`-L`)

```bash
tezzer -L 8080:localhost:3000   # forward local port 8080 to localhost:3000 on
                                # the server side (ssh -L compatible; repeatable;
                                # bind is loopback-only)
tezzer-ssh myserver run --name work -L 8080:localhost:3000 -- zsh
```

The spec is `[bind:]port:host:hostport`. The client listens on `port` (on
loopback only; there is no `GatewayPorts` equivalent) and the server dials
`host:hostport` for each connection.

### What survives a network change

Port forwards ride the same QUIC connection as the terminal, so they follow its
recovery:

- **Migration.** A network change or sleep that the QUIC connection survives
  (an address change within the 60-second idle timeout) keeps everything,
  including in-flight TCP connections.
- **Full reconnect.** When the connection has to be re-established (for
  example after a longer sleep, or a `tezzerd` restart), in-flight TCP
  connections are closed, but the client's listener stays and the tunnel
  works again for new connections as soon as the client is back.

### Lifecycle: per client

Closing a client — Ctrl-C on an `-N`, or detaching an interactive session —
closes its listeners and its in-flight forwarded connections; other clients'
tunnels are unaffected. Clients attached to the same session do not see or use
each other's `-L` tunnels.

There is no command to cancel a single `-L` on a live client: to drop one from
an interactive session, detach (`Ctrl-^ .`) and resume without it — reattaching
is cheap, the session keeps running.

### Forward-only clients (`-N`)

```bash
tezzer -N -name work -L 8080:localhost:3000
                                # forward-only attach to an existing session:
                                # no terminal I/O, just the tunnels (like ssh -N)
tezzer-ssh myserver forward --name work -L 8080:localhost:3000
```

To add a tunnel to a session you are already attached to, open one from another
terminal with `-N`. Tunnels you expect to add and remove individually are best
opened with `-N` in the first place, so their lifetime is independent of your
interactive attachments. `-N` needs at least one `-L` or `-R` and an existing
session (`-session`, `-resume`, or `-name`); it never creates one.

## Remote forwards (`-R`)

```bash
tezzer -R 9222:localhost:9222   # listen on the server's localhost:9222 and dial
                                # localhost:9222 on this machine (ssh -R
                                # compatible; repeatable; bind is loopback-only)
```

**Remote forwards (`-R`) belong to the server, not to a client.** `tezzerd`
listens on the server's loopback and relays each connection to one of your
clients, which dials the target from its own machine. The server only tells
the client which port received a connection; the client dials the target from
its own `-R` definition.

### Example: driving a local browser from the server

A typical use is letting programs on the server drive a browser on your machine
through the Chrome DevTools Protocol: start Chrome with
`--remote-debugging-port=9222 --user-data-dir=<a non-default profile>` and
attach with `-R 9222:localhost:9222`.

### Machines, not clients

You can put the same `-R` in every terminal you open from a machine: tezzerd
listens once and relays each connection through whichever of that machine's
clients is connected, so the tunnel lasts as long as any of them does.

Each machine identifies itself with an ID derived from a random secret in
`~/.tezzer/device-id` and its hostname. If you clone a whole machine, hostname
included, delete that file on the clone. The device ID is not authentication;
see the [security model](security-model.md#remote-port-forwarding--r).

If another machine asks for the same port, it waits and takes the port over
once the first machine's clients have all exited.

### Lifecycle across disconnects

- When a machine's clients lose their connection (sleep, network outage)
  rather than exit, the server keeps the port bound for up to 24 hours,
  refusing connections until a client reconnects, so no other process can grab
  it meanwhile.
- If the port is taken by another program on the server, tezzerd retries every
  30 seconds.
- Connections in flight do not survive a reconnect or a `tezzerd` restart (CDP
  clients need to reconnect), but new ones work as soon as a client is back.

### Exposure

As with `ssh -R`, any local user on the server can connect to a forwarded port.
For a DevTools port that means control of that browser profile. Use `-R` only
on hosts where you trust the other local users.

## Listing forwards

- **`Ctrl-^ i`** shows `fwd:<active>/<defined>` followed by the local ports
  (the first three, then a count, e.g. `[8080,5432,3000+2]`), and
  `rfwd:<active>/<defined>[<ports>]` for `-R`.
- **`tezzer -list`** shows the server-wide `-R` state at the end (listening,
  waiting, which machine holds the port), and under `remote_forwards` in
  `-list -json`.
- **`tezzer -list-forwards` lists the tunnels of every tezzer client on this
  machine** (PID, server, session, `-L`/`-R`, target, and whether each `-L`
  bound). It reads a local registry (`~/.tezzer/run/<pid>.json`, written by
  each client with forwards and removed when it exits) and never contacts a
  server, so it works across servers and for `-N` clients that have no status
  line. `-R` entries only show what the client requested; the server-side state
  is in `tezzer -list`. Add `-json` for machine-readable output.

## Limits

- At most 64 concurrent forwarded connections per client for `-L`.
- At most 16 `-R` per client, and 64 concurrent relayed connections per `-R`
  port.
- The server logs every `-L` dial target and every accepted `-R` connection.
