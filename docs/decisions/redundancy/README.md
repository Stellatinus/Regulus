# Hub redundancy, recovery and migration

One active hub, recovering agents when the hub changes, discovery, guided migration.

Each subcategory is a folder with one file per decision. A decision here names the [principles](../../principles.md) it applies (GOV-3); the streamlining of this category against the principles is #997.

| Subcategory | What it holds |
|---|---|
| [degraded](degraded/) | An agent without a hub, and workloads on hubs (#111). |
| [discovery](discovery/) | Finding hubs and nodes on the local network. |
| [failover](failover/) | Failure detection, terms and fencing (#108), announcing a change and the switch with data (#109), the return of the old hub and failback (#110). |
| [migration](migration/) | Guided migration of a hub. |
| [out-of-band](out-of-band/) | The channel that reaches the administrator when the hubs cannot: notification and manual override (#112). |
| [recovery](recovery/) | Moving agents to another hub, and recovering a hub. |
| [roles](roles/) | The roles of a node, the transitions between them, where they are stored (#104). |
| [single-hub](single-hub/) | One hub per data directory, one active hub. |
| [standby](standby/) | The redundant (standby) hub: the answers to #101, replication (#106), the backlog (#113) and the state of the epic #103. |
| [trust](trust/) | The cluster trust root and the hub-to-redundant channel (#107). |
