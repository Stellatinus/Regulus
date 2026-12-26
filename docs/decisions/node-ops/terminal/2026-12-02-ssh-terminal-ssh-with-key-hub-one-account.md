# SSH terminal: SSH with a key on the hub, one account per node, turned on at the node (2026-12-02)

- **Status:** decided (updated in #1006)
- **Issues:** #1006
- **Date:** 2026-12-02 (updated 2026-12-26)
- **Principles:** ARCH-3, ARCH-4, SEC-2, SEC-4, SEC-6, SEC-3, NODE-6, UPD-1, UPD-6
- **Moved from:** `docs/decisions.md`, "SSH terminal: SSH with a key on the hub, one account per node, turned on at the node (2026-12-02)" (#990)

Decided by the maintainer, replacing the PAM design of [Web terminal and file browser](0236-web-terminal-file-browser.md) **for the terminal**. The file browser (#237) is still a proposal. Full text, protocol and handoff: [node-access.md](../../../node-access.md), "Revision of 2026-12-02".

- **SSH, not PAM.** The hub is an SSH client; the node's `sshd` the server; the bytes go through a tunnel on the agent's mTLS connection to `127.0.0.1:22`. **Why:** the maintainer judged a key kept on the hub easier and safer than relaying passwords through the hub (a compromised hub would capture every typed password; a key is never shown and is per node). **Rejected:** PAM session helper (more moving parts, a root helper per connection); an SSH key shared by all nodes (one leak opens everything).
- **Dedicated account `regulus-ssh`**, password locked, key only, **no sudo** (changed by #1006; ARCH-3: no `sudoers.d` and no sudo rule; root actions go through the unified root helper, SEC-2). Regulus removes the sudoers drop-in earlier versions wrote, with the update (`host-sync`, UPD-1), and never one without its marker (UPD-6). `--no-sudo` is still accepted and does nothing, so that scripts keep working. **Accepted risk:** the hub holds keys that open a shell on every node that opted in. **Before:** `NOPASSWD` sudo by default.
- **Turned on per node, from the node's console**, off by default; the hub cannot turn it on. The enabling command generates the key pair on the node, keeps the public half, hands the private half to the agent once; the hub stores it **encrypted with its secret key** in the database (`node_ssh`), so it is backed up and replicated to a backup hub.
- **Only administrators** may open a terminal (`terminal.open`, in the `admin` role; operator and viewer have none). A session needs a recent password proof (step-up).
- **Host key pinning:** the node's sshd host key is sent with the enrollment and checked on every session.
- **sshd is only touched through a drop-in limited to `regulus-ssh`**, validated with `sshd -t` and rolled back on failure.
