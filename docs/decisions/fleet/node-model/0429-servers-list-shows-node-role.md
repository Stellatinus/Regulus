# The Servers list shows the node role (#429)

- **Status:** decided
- **Issues:** #429
- **Date:** 2026-11-28 (first in git history)
- **Principles:** to be filled in by #996
- **Moved from:** `docs/decisions.md`, "The Servers list shows the node role (#429)" (#990)

The list and the page of a server show the node role, `hub` or `agent`. Decision: the hub's own server is called **hub** and every other server **agent**, in English and in Italian (the word is not translated). The reasons: the glossary already defines the node role as `hub` or `agent` (#104), the process on the remote machine is the agent, and "compute node" is a node type of #160 that will refine the role, so it must not be the name of the plain remote server. The role is a field of the API (`role` on `GET /api/agents`), computed by the hub (`local` is the hub, the rest agents), added without removing anything; a dashboard that talks to a hub without the field derives it from the id, and an unknown role from a newer hub (a node type) is shown as it is. Not checked in a browser.
