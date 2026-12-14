# Web terminal and file browser (#236, #237, proposed; the terminal part superseded above)

- **Status:** partly superseded
- **Issues:** #236, #237
- **Date:** 2026-12-02 (first in git history)
- **Principles:** to be filled in by #999
- **Moved from:** `docs/decisions.md`, "Web terminal and file browser (#236, #237, proposed; the terminal part superseded above)" (#990)

Proposed on 2026-11-19, **waiting for the maintainer's agreement**; nothing is implemented. The full design, with the threat model, is [node-access.md](../../../node-access.md); the prototype is `design-drafts/node-access-v2.html`.

- **One answer for both.** The terminal and the file browser share one transport, one root helper and one answer to "as which user", under the name **node access** (not related to Regulus Access).
- **As which user: a local account of the node, authenticated by the node (PAM).** A new socket-activated root unit, the **session helper**, checks the account against a root-owned list on the node (`/etc/regulus/node-access.yaml`, empty by default, `root` always refused), runs PAM with the prompts relayed to the browser, opens a real login session and drops to that account before starting the shell or the file worker. `sudo` inside follows the node's own rules, so Regulus never grants root. **Rejected:** a shell as the agent's own sandboxed user (safe and almost useless); an SSH client to the node's `sshd` (needs `sshd` everywhere and keys or passwords handled by the hub; possible later as a second backend); a root shell on a hub grant (a hub compromise would be root everywhere).
- **Core, off by default on both sides ("two keys").** In the single binary; the hub grants the capability `terminal` or `files` per node (audited, step-up) **and** the node opts in locally (`install.sh --allow terminal,files`, `regulus node-access enable …`). The helper units ship disabled, so a node that never opts in cannot be reached even by a compromised hub. **Rejected:** a separate package (one binary, #227) and a plugin for now (the plugin runtime cannot host a root helper and isolation, #267, is not designed); #68 is to be updated.
- **Explicit permissions.** `terminal.open`, `files.read`, `files.write`, `files.delete`, `files.chmod`, `sessions.manage` are not covered by a role with "every permission", so the built-in `admin` does not get them by upgrading; two-factor must be on, and every new session asks for the password and the code (#279).
- **Files only beneath roots listed on the node**, each `ro` or `rw`, resolved with `openat2` (`RESOLVE_BENEATH`, no magic links, no mount crossing) and fd-relative operations; refused on kernels without `openat2` (RHEL 8). No trash; recursive delete names the node and the path.
- **Each session has its own gRPC stream** on the agent's existing mTLS connection (agent protocol 2), so transfers never delay heartbeats; HTTP/2 flow control is the backpressure. Node access is refused over plain HTTP except from loopback.
- **Recorded:** every session and every file change in the audit log, never content; the node keeps its own login records through PAM. **Not recorded:** session contents (no recording in the first version).
- **Residual risk accepted:** after a hub compromise, local passwords typed into the dashboard can be captured; mitigations are on the node (dedicated accounts, PAM TOTP, short lists, the node key off).
- **Milestone:** M4, after this design, #169/#170 and #279 are agreed.
- **Not decided:** two-factor required versus following the global policy; whether listings are audited; xterm.js under the hub's CSP (it injects inline styles); SELinux on RHEL; per-node scoping of user permissions (waits for node groups); detach and reattach.
