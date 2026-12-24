# Power state and Wake-on-LAN through a neighbour agent (#706)

- **Status:** partly done
- **Issues:** #706
- **Date:** 2026-12-23
- **Principles:** ARCH-4, ARCH-5, ARCH-7, NODE-6, NODE-8, UPD-2, SEC-4, SEC-10, UX-2, UX-3, ENG-6

Choices inside the rework of #706 ([node-power.md](../../../node-power.md#the-power-state-of-a-node-706)):

- **No probe.** The hub never connects to a node (ARCH-5). It shows what it knows: a stop or wake it was asked for, a connection it refused from a verified identity, or *Not known*. Never *Off* for a node Regulus did not shut down (UX-2).
- **MACs and networks come from the inventory** the agents already report, stored in `agent_inventory` (ARCH-7). **Rejected:** a second list of MACs in `SystemInfo` and a table of its own; and reading interfaces with netlink, which the agent's unit does not allow (`RestrictAddressFamilies`), so the networks are read from the routing table in `/proc`.
- **Same network** is a shared directly connected IPv4 network with no different default gateway. **Rejected:** any connected agent (it would usually be on another network). Known limit: two sites with the same addresses and gateway cannot be told apart; the cost is a wake that times out.
- **The hub names a network, the agent works out the address** and sends only to the broadcast of a network it is on: a compromised hub cannot aim datagrams elsewhere (ARCH-4).
- **The planned stop and the wake are in the database** (`node_power`), so *Off* survives a restart and a failover (NODE-6). Refused connections stay in memory: they are minutes old at most and are seen again.
- **Timeouts:** 5 minutes to connect after a wake; 5 minutes for a refused connection; 2 minutes without contact before *Not known*.

Open: a failed handshake where the agent rejects the hub's certificate cannot be attributed to a node; the state for it is *Not known*. A probe from the hub stays an option of #1175, not decided.
