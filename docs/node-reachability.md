# Node reachability: mTLS, SSH and ping (#914)

**Design draft. Not implemented, not agreed.** It answers #914: what "offline" means today, and the
three facts it hides. Nothing here is built. When the design is agreed, the pieces in "Work to do"
become issues of their own, one per pull request.

## The problem

A node that stops answering over mTLS is shown as `offline`. That one word covers three different
situations:

1. the machine is off, or not in the network;
2. the machine is on and reachable, but the network between it and the hub is cut;
3. the machine is on and reachable, and only the agent (or the mesh it keeps) is stuck.

An administrator needs to know which one it is: to look at the power, at the network, or at the
service. Today the dashboard cannot say, so the first step of every incident is a guess.

## What exists today

- **The hub owns one state per agent** (`agent.status`): `connected`, `offline`, `stale`,
  `revoked`, `incompatible`. `stale` is a connected agent whose heartbeat is late; `offline` is one
  that is not connected. `last_seen_at` and `last_heartbeat` say when the hub last heard from it.
- **The state is decided by the mTLS connection only.** A hub that cannot reach the agent knows
  nothing else about the machine: it has no address it probes and no second channel.
- **The SSH terminal goes through the agent, not around it.** The hub is an SSH client, and the bytes
  travel on a `Tunnel` stream of the agent's mTLS connection to `127.0.0.1:22` on the node
  (`docs/decisions.md`, "SSH, not PAM"; `docs/node-access.md`). So an agent that is down or stuck
  also takes the terminal away, which is exactly the case the terminal would be useful in. This is
  the first thing the design must settle: #914 asks for SSH access to a node whose mesh is down, and
  today that is not what the terminal is.

## The three facts

Keep them apart, and never let one stand for another.

| Fact | Question it answers | Source |
|---|---|---|
| **mTLS** | Is the node fully in the mesh, so everything works? | the existing connection and its heartbeat |
| **SSH** | Is the machine on, reachable, and is its `sshd` listening, so somebody can get in and fix it? | a TCP connection to the node's `sshd` port |
| **ping** | Is the machine on and in the network at all? | an ICMP echo, when the hub may send it |

## Suggested model: facts next to the state, not new states

`agent.status` is read by the dashboard, the API, the alerts and the metrics of Prometheus. Adding
`offline_but_ssh` and the like would touch every reader and every older client. A second object is
cheaper and survives a version difference (an older hub sends none, a newer dashboard shows what it
has):

```
reachability: {
  ssh:  "up" | "down" | "unknown",
  ping: "up" | "down" | "unknown",
  checked_at: "<RFC 3339>",   // when the two were measured
  ssh_port: 22                 // the port the node reported, when it did
}
```

`unknown` is a real value, not a failure to hide: a filtered port, a hub without the privilege to
send ICMP, and a probe that has not run yet all say `unknown`. **A filtered or refused port is never
reported as "the machine is off".**

## How to probe, and who probes

- **One TCP connection to the node's `sshd` port answers two questions at once**: the machine is on
  and in the network, and its `sshd` accepts a connection. It needs no privilege, no ICMP and no new
  value on the machine, and its result is the one that matters for the terminal.
- **ICMP needs a privilege** the hub does not have as the `regulus` user (a raw socket needs root or
  `CAP_NET_RAW`), or the `ping` program of the system, which may not be installed. So ping is a
  **nice extra**: it tells a machine that is on with `sshd` stopped from a machine that is off. When
  the hub cannot send it, `ping` stays `unknown` and the TCP answer carries the rest.
- **On demand first.** The probe runs when a person opens the node window or presses *Check again*,
  and its result is kept with its time. A hub that probes every node every minute is traffic and a
  timer per node; a dashboard that waits for a probe is a slow page, so the page shows the last
  result and a check that is running.
- **If a background probe is added**, it covers only the nodes that are not connected, one at a
  time, one probe per node per 30 seconds, a timeout of 1 second. It is switched off by a setting
  (`reachability.probe`, off by default) because a hub that sends packets to a subnet is a change in
  what the hub does on the network, and the maintainer decides it.
- **What is not probed:** a revoked node (it cannot come back without being enrolled again), a node
  that is connected (the connection is the answer), and the hub's own machine.

## The SSH path: the decision this design needs

A reachable `sshd` is only useful if the hub can log in. Today it cannot, without the agent.
Three ways, and the design must pick one:

1. **A direct SSH connection from the hub to the node.** The hub already holds a key per node and
   pins the node's host key (`docs/decisions.md`, "SSH, not PAM"), so the trust exists; what is
   missing is the address and a route, because the hub speaks to the agent, not to the machine. This
   is a change in the trust model (the hub reaches the node's port 22 directly) and needs
   `docs/decisions.md` and `docs/authentication.md` updated.
2. **Keep the terminal on the agent, and say so.** Then the SSH fact is only a diagnosis (the
   machine is on and `sshd` listens), and the way in stays the console, the provider's console or a
   laptop on the same network. Cheaper, honest, and no new exposure.
3. **A fallback on the node**: a separate, small listener that is not the mesh and restarts the
   agent. A new service on every node, and a second thing to secure; not recommended.

Until one is chosen, the dashboard may show the SSH fact and must not promise a terminal it cannot
open.

## What the interface says (English and Italian)

| Place | English | Italian |
|---|---|---|
| node window banner, node down but SSH up | The node is not connected to the mesh. It answers on SSH: its agent is probably stopped. | Il nodo non è connesso alla mesh. Risponde in SSH: probabilmente l'agent è fermo. |
| node window banner, node down and SSH down | The node does not answer. It is off, or it is not in the network. | Il nodo non risponde. È spento, oppure non è in rete. |
| node window banner, nothing known | The node does not answer over the mesh. Whether it is on is not known yet. | Il nodo non risponde sulla mesh. Non sappiamo ancora se è acceso. |
| the probe itself | Check again | Controlla di nuovo |
| the probe's age | Checked {ago} | Controllato {ago} |

The texts go in the `servers.*` and `nodes.*` catalogs with the code, in English and Italian; a new
word is also added to `docs/glossary.md` ("reachability": what the hub measured about a node that is
not connected).

## Where it shows

- **`ConnectionNotice`** (top of the node window) is the first place: it is what a person reads when
  the node is not connected.
- **The node card and the row of the Nodes page**: an offline node that answers on SSH is not the
  same as a node that does not answer at all, and the pill says it.
- **The map of the mesh**: a node with no mTLS link and an SSH answer is drawn as reachable but not
  in the mesh, not as a dead node.
- **Not everywhere:** the alerts of `docs/alerts.md` and the Prometheus series keep working on the
  mTLS state, and a probe result does not make a server "up" there.

## Work to do

| Piece | Where | Milestone |
|---|---|---|
| The probe: TCP to the node's `sshd` port, timeout, rate, `unknown` when it cannot tell, on demand | hub | M3 |
| The `reachability` fields in the API and the openapi file; absent from an older hub | hub | M3 |
| The probe from the node window, the banner texts, the card and the map | dashboard | M3 |
| The SSH path: direct, agent-only or a fallback, and the documents it changes (this decision) | design, then hub | M3 |
| A `[Test]` issue: a node powered off, a node with the agent stopped, a node with `sshd` stopped, a node whose port 22 is filtered | real machines | M7 |

Not done, and not to be promised: a probe of the services of a node, a latency history, a wake-on-LAN
action (that is `docs/managers-and-apps.md`), and the same three facts for plugins.

## Not decided

- The direct SSH path (above), which decides whether the SSH fact is a way in or only a diagnosis.
- Whether the probe is only on demand or also a background probe, and its default.
- Whether `reachability` is one object per agent or a row per probe with a history.
- Whether an address is needed, and where it comes from: the node's enrollment, the address it
  connected from, or a setting the administrator writes.
- The rate, the timeout and the number of probes at once, and whether an administrator may switch a
  single node off.
- What the console (`regulus status`) says about it, if anything.
