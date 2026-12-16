# Direction of 2026-11-26: dashboard, first plugin, apps, widgets, Docker (proposed, not designed)

- **Status:** partly done
- **Issues:** none named in the heading (see the text)
- **Date:** 2026-11-26
- **Principles:** ECO-2, ECO-3, ECO-8, ENG-3
- **Contradicts:** ECO-3: the option "Portainer as an app" would give a workload the runtime socket (#1057; the choice is #503)
- **Moved from:** `docs/decisions.md`, "Direction of 2026-11-26: dashboard, first plugin, apps, widgets, Docker (proposed, not designed)" (#990)

Recorded from the maintainer; each point has its design issue and **none is built** ([ui-and-apps-direction.md](../../../ui-and-apps-direction.md)).

- **Plugins are installed on the hubs only, and the redundant hub has the same plugins** (#496). This **contradicts** the plugin pages written before it (a plugin may have an agent component; the store sends plugins to agents); they carry a note and are not rewritten until #496 decides what becomes of the agent component. Both hubs must answer at one address, a URL rather than an IP (the maintainer's second thought).
- **Disks is the first real plugin** (#497, regulus-plugins#10), to try the plugin system on something real; `hello-world` and `hello-guest` stay as test plugins of the store. It needs #463, #261 and the plugin tab in the node window (#21).
- **Apps are installed on a node chosen from the hub** (#495). The maintainer first wrote "plugins" and corrected it.
- **The repository of apps is `Regulus Apps` (`regulus-apps`)**, "Apps" rather than "Applications" (#475), with a `widgets/` folder per app.
- **Widgets are descriptors drawn from templates** (YAML preferred over JSON, to decide), after Homepage's logic and not its format; left for the future (#498).
- **The Dashboard is an icon in the dock, customization is a popup, and charts are redrawn once** (#493). **"File editor" becomes "File manager"** (#492).
- **Docker management is an open decision**, plugin of our own or Portainer as an app (#503; the Portainer option is rewritten below, #1057), and a shell in a container would **change** what #289 agreed ("no shell into a container in this series", #507).

**Rule for the Docker decision (#1057, ECO-3, ECO-5):** a workload never gets the container runtime socket, so "Portainer as an app" cannot be offered as written in #503: Portainer needs the socket. Container management is kept, and it is offered as a **manager in the core or as a plugin** that asks the hub, which acts on a node through the core commands and the root helper's closed list; the hub and the agent never hand the socket to anything else ([managers-and-apps.md](../../../managers-and-apps.md), "Containers"). What #503 still decides is which of those (a plugin of our own, or a narrower manager of Regulus' own apps), not whether an app may hold the socket. The issue #503 itself is open and its text still lists the Portainer option; it needs this note added (maintainer's edit).

**Since (checked 2026-12-14):** plugins are on the hubs only and the agent component is gone ([Plugins are on the hubs only: the agent-side runtime is removed (#566)](../plugins/0566-plugins-hubs-only-agent-side-runtime-removed.md)), which answers the question the note on the plugin pages waits for (the note is still in `docs/plugins/README.md` and `docs/plugins/store.md`); Disks was installed from the Store on a real hub ([The core's disk panel is reduced](../plugins/2026-11-29-core-s-disk-panel-reduced-page-only-plugins.md)); apps are installed on a node chosen from the hub ([Apps: Docker detection and install, custom apps, a root helper for the runtime, any node](../apps/0737-apps-docker-detection-install-custom-apps-root-helper.md)); Regulus-Apps exists ([The apps and automations repositories exist](../automations/0588-apps-automations-repositories-exist.md)). Widgets, the Dashboard in the dock, the File manager and Docker management were not checked here.
