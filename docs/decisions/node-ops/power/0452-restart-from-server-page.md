# Restart a server from its page: the update window advises, one server at a time, the hub last (#452)

- **Status:** decided
- **Issues:** #452, #705, #298
- **Date:** 2026-12-15
- **Principles:** SEC-4, UX-7, UPD-8, UPD-4, ENG-1
- **See also:** [Restart and shut down a node: a fixed-operation root helper, a planned stop kept in memory (2026-12-03)](2026-12-03-restart-shut-down-node-fixed-operation-root-helper.md)

#452 asks for a Restart button on the server page with the safety rules of the system updates. The button is the node power of #705; this decision records what #452 adds.

- **The maintenance window advises, never blocks.** A restart outside the window is allowed after the confirmation, and the dialog says it is outside. The same window as the system updates (#298) is used, read from the update settings. A hard block would leave an administrator unable to restart a server that needs it, and the window is a preference, not a safety control (UPD-8).
- **One server at a time.** While a server is restarting, the Restart button of every other server is disabled with `another_restart`; Shut down stays available. The hub refuses a second restart on its own too, so a stale page cannot start two (SEC-10). A restart is in progress until the node reconnects or the 10-minute limit passes.
- **The hub's own server is last.** While another server is restarting, the Restart button of the server that runs the hub is disabled with `hub_last`. It also keeps the second confirmation of #705, because the dashboard goes away with it. This is the order #452 asks for; a batch restart does not exist, so \"last\" means \"not while another restart is running\".
- **The reason is shown.** When apt reports `reboot_required`, a **Restart required** badge and the confirmation say so. The hub reads the report it already has; it does not run a new check.
- **The apps are listed.** The confirmation lists the apps that stop, from what the node last reported. A node that has not reported its apps says so (`apps_reported: false`), never \"no apps\"; a stopped or missing app is not listed because it does not stop with the server.
- **The state is \"waiting for the server\".** After the command is accepted the node shows *Waiting for the server* until it reconnects, then its real state; after 10 minutes it shows *Did not come back* with the reason. The planned stop stays in memory, as #705 decided.
- **Add-only fields.** `GET /api/agents/{id}/power` grows by `reboot_required`, `window`, `apps`, `apps_reported` and `restart_blocked`; an older dashboard ignores them and an older agent simply reports no apps (UPD-4).

**Rejected:** a hard block outside the window (it would prevent a needed restart); restarting several servers at once (the issue asks for one at a time); a separate apt reboot operation (the root helper already has `system.reboot`, and a second path would be a second implementation of one rule, ARCH-6); listing every installed app including the stopped ones (it would say they stop when they do not).

**Not verified on a real machine.** The badge, the window note, the apps list and the two refusals are in the `[Test]` issue of #705 and in [verified-systems.md](../../../verified-systems.md); they have not run on a real server yet (ENG-1).
