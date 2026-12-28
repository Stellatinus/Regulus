# Guided network setup: the console saves, the dashboard checks (#1345)

- **Status:** decided
- **Issues:** #1345
- **Date:** 2026-12-28
- **Principles:** ARCH-9, SEC-4, SEC-7, ENG-5, UPD-6, UX-1

`regulus setup-network` is the only guided way to save the network settings (`listen`, `tls_cert`, `tls_key`, `trusted_proxies`, `public_url`). The card in **Settings** reads the current mode, validates a configuration and shows the command; the hub has no route that writes them. A wrong value here can lock everyone out (ARCH-9), and [0483](0483-hub-settings-edited-dashboard.md) already keeps these keys read-only in the dashboard, except `public_url`, which it will edit with confirmation and rollback.

The command checks everything before it writes, never replaces an existing certificate or key, keeps the owner and mode of `config.yaml`, and gives new files the owner of the directory they are in, because it runs with `sudo` while the hub runs as its own user.

Rejected: saving from the dashboard. It was in the first version of the pull request and was removed (the maintainer's choice, 2026-12-28). The packaged units could not write the file anyway.
