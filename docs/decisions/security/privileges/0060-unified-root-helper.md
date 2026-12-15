# One root helper, no sudoers.d (#60)

- **Status:** decided
- **Issues:** #60
- **Date:** 2026-12-15
- **Principles:** ARCH-3, ARCH-4, SEC-2, SEC-4

## What was decided

Every privileged action on a node goes through **one unified root helper**, a
Go program in the same executable (`regulus <name>-apply`: `update-apply`,
`apt-apply`, `power-apply`, `plugin-apply`, `apps-apply`, `node-access-apply`
and the others as they arrive). There is **no `sudoers.d` drop-in** and **no
sudo rule** for the `regulus` user.

How the helper is reached and what it accepts:

- a **local Unix socket**, activated by **systemd socket activation**, with a
  **peer-credential check** on every connection (`SO_PEERCRED`: the caller must
  be the hub's or the agent's own user);
- a **closed, levelled set of named operations** with fixed arguments. A
  request names an id and an operation, never a command, a path, a package name
  or a repository;
- the helper **re-checks everything itself**: signatures, trust anchors read
  only from root-owned files, what is really missing on the machine. Its local
  limits cannot be widened by the hub;
- the process keeps `NoNewPrivileges=true`; it does not need `sudo`, because it
  is already root and it starts only the fixed operation it was asked for.

The hub and the agent keep running as the unprivileged `regulus` user with
`NoNewPrivileges=true` (ARCH-3). A compromised hub can at worst do what an
administrator could do from the page (ARCH-4).

## Why

`sudoers.d` was the starting point (#46): a fixed list of commands for the
`regulus` user. It does not hold. `sudoers` globs (`/usr/bin/apt *`,
`/bin/systemctl restart regulus*`) are a known way to escape the rule: a
wildcard over an argument the caller chooses is a free command line, and every
new feature would have added a line to a root-owned file that only a shell can
parse correctly. The helper checks what it runs in Go, where the check is code
with tests.

One helper, not one per feature, keeps one thing to audit, one socket, one
place where the level of an operation is declared, and one place where a
request is re-checked (ARCH-3). Per-feature privileged units were built along
the way (the plugin, apps and node-access helpers) and each one is being folded
back into the one helper: #1006 to #1013.

What needs two keys keeps them (SEC-2): an operation runs only when the hub
granted the capability **and** the node opted in locally; the effective set is
granted ∩ allowed, checked by the hub and again by the helper. An operation
that gives lasting access or destroys data also needs step-up, a proportional
confirmation and an audit entry of request and outcome (SEC-4).

## What was rejected

- **A `sudoers.d` drop-in with a fixed list of commands.** Wildcards over
  arguments are escapes; `NoNewPrivileges=true` blocks `sudo` in the current
  unit anyway, so enabling it would have meant weakening the unit.
- **`sudoers.d` for the simple commands and a helper for the variable ones.**
  Two mechanisms to audit, and the boundary between them moves at every
  feature.
- **Polkit rules.** Same problem as `sudoers`: a rule file that is not code,
  and a decision made outside the helper.
- **One privileged helper per feature.** It multiplies the root surface, which
  is what ARCH-3 exists to prevent.

## What follows from this

- The operations of a feature are added to the helper's closed list with their
  level, their fixed arguments and their tests, never as a new unit.
- An installation of the previous version gets the helper, its socket and its
  units through `regulus host-sync`, idempotently, without overriding what an
  administrator set (UPD-1).
- The requests are add-only in the same way as the agent protocol (UPD-2): an
  older hub that does not know an operation gets a refusal, never a guess.
