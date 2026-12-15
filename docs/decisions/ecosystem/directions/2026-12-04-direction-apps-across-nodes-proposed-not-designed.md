# Direction of 2026-12-04: apps across nodes (proposed, not designed)

- **Status:** direction
- **Issues:** none named in the heading (see the text)
- **Date:** 2026-12-04
- **Principles:** ENG-3, ECO-3, NODE-8, UPD-8
- **Moved from:** `docs/decisions.md`, "Direction of 2026-12-04: apps across nodes (proposed, not designed)" (#990)

The maintainer set the direction below. **Nothing here is designed or built**; each item is a design issue (ENG-3). The epic is #732.

- **Apps are not isolated from the hub, and the channel goes both ways (#731).** The earlier rule "an app stays isolated from the hub" was for the first phases. The hub pushes configuration (edited on the hub's own screen) and updates, and controls the lifecycle; apps send health, logs and notifications to the hub. The proposal keeps the Docker socket closed (#289, ECO-3). This corrects an earlier proposal in #731 that said only apps call the hub. **Designed and approved on 2026-12-14:** [the decision of #731](../apps/0731-app-hub-channel-and-automatic-ntfy-setup.md) (still not built).
- **Moving an app between nodes (#733), warm standby (#734), maintenance mode (#735) and a power scheduling plugin (#736)** are the four things the hub must be able to do with apps. Warm standby means: node 1 runs the app and keeps sending the data to node 2, which holds a stopped copy that starts if node 1 fails. This differs from today's text in `docs/apps.md` (a redundant hub replicates an app's definition, never its data), which stays the rule until #734 is agreed.
- **Maintenance mode is temporary.** It drains a node for a shutdown, an update or a reboot, or takes out a corrupt node: healthy apps start on other nodes so services stay online, what can be saved is checked, then the node is reset and reinstalled.
- **Power scheduling is a plugin** that analyses the load and switches Wake-on-LAN ready nodes on and off by the hour to save electricity. It depends on moving apps and maintenance mode; it must never switch off a node that is a standby target or the only wake sender (#604).
