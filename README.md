# Regulus

**CodexCircle Server Manager**, also known as **Regulus**, is a platform to manage one or more Linux servers from a single web dashboard.

> **Project status:** early development. Hub, built-in and remote agents, dashboard, authentication and updates are implemented; the plugin runtime exists, but no plugin does anything for the dashboard yet. Pre-releases are published (`v0.3.0-alpha.1` is the newest) and there is no stable release. On 2026-11-24 the upgrade of a hub and the installation of a remote agent were run on two real Ubuntu 26.04 LTS amd64 VMs; an update installed from the dashboard and its rollback, Ubuntu 22.04 and 24.04, arm64 (see [Verified systems](docs/verified-systems.md)), PostgreSQL and most browsers have not been tested on a real system (#81, [Verification status](docs/verified-systems.md#verification-log)). See the [roadmap](#roadmap) and the [design decisions](docs/decisions.md).

## How it works

Regulus is built around **plugins**. The base installation provides a simple dashboard, and every plugin adds features and tools.

- **Dashboard**: fully web-based and customizable. Users choose which widgets to show and how to arrange them.
- **Agent**: installed on every server to be managed. It connects the server to the user's server network.
- **Hub**: installed on one server per group. It manages the agents connected to it and serves the dashboard. The hub installer asks whether to include the agent as well, so the hub's own server can be managed like the others.
- **Plugins**: extend the platform with new server-side features and new dashboard widgets.

```
  Browser (React dashboard)
            │
            ▼
      ┌───────────┐
      │    Hub    │  one hub per server group
      └───────────┘
        ▲   ▲   ▲
        │   │   │    outbound connections from the agents (gRPC, mTLS)
   ┌────┘   │   └────┐
 Agent    Agent    Agent    one agent per managed server
```

Agents open the connection to the hub, so no inbound ports are needed on managed servers and everything works behind NAT or firewalls. For how the parts work together (trust, data, updates), see [docs/architecture.md](docs/architecture.md).

The words used here (hub, agent, built-in agent, role, channel…) are defined in the [glossary](docs/glossary.md).

## Tech stack

| Component | Technology |
|---|---|
| Agent and hub | [Go](https://go.dev/): a single `regulus` executable used as agent or hub depending on the role |
| Dashboard | [React](https://react.dev/) with TypeScript and Vite, embedded in the binary |
| Communication | gRPC with Protobuf as the contract, mTLS between agent and hub |
| Plugins | Separate processes talking gRPC with the host, plus JavaScript modules for dashboard widgets |
| Data | SQLite (default, nothing to set up) or PostgreSQL, chosen by configuration ([Database](docs/database.md)); chosen in the installer (#123); the data moves from one to the other from Settings → Database, the console or `regulus db migrate` (#124) |

## Supported platforms

Ubuntu Server LTS (22.04, 24.04 and 26.04, amd64 and arm64) is the reference platform; so far a release has been run on real machines on **26.04 amd64 only** (the standard level, partial, on pre-releases, 2026-11-24). Systems are verified on stable major releases only (`1.0.0`, `2.0.0`); none exists yet. Which systems have been verified, when, on which kernel and machines, and how, is in [Verified systems](docs/verified-systems.md). Debian and RHEL-like distributions follow.

## Roadmap

1. **Phase 1**: hub with built-in agent and dashboard.
2. **Phase 2**: remote agents on other servers.
3. **Phase 3**: separate agent and hub, protocol versioning, updates (manual, download-only or automatic).
4. **Phase 4**: plugins.

Third-party plugins come after the plugin system is stable. Work is tracked in the [issues](https://github.com/Stellatinus/Regulus/issues), grouped in milestones M1 to M7 and Backlog; [the roadmap](docs/decisions/project/releases/2026-11-28-roadmap-phases-milestones.md) maps them to the phases.

## Quick install (Ubuntu Server)

```sh
curl -fsSLO https://github.com/Stellatinus/Regulus/releases/latest/download/install.sh
sh install.sh
```

It downloads the latest release, verifies its checksum and signature, installs it, starts the service and prints where to open the dashboard and the one-time setup token. Until the first stable release is out, `latest` has nothing to serve: use the command at the top of the notes of a [pre-release](https://github.com/Stellatinus/Regulus/releases). Options, what the package sets up and how to add other servers are in [Installation](docs/installation.md). The dashboard answers on `127.0.0.1:8080`, the server itself, until you choose how to reach it from other machines: an SSH tunnel, HTTPS from the hub (`tls_cert`, `tls_key`) or a reverse proxy with TLS (see [Reaching the dashboard](docs/installation.md#reaching-the-dashboard)).

## Documentation

The [documentation index](docs/README.md) says where to go for each task. The main pages:

- [Installation](docs/installation.md), [configuration](docs/configuration.md), [releases](docs/releases.md) and [updates](docs/updates.md)
- [Console and command line](docs/console-and-cli.md), [authentication](docs/authentication.md), [remote agents](docs/remote-agents.md), [HTTP API](docs/http-api.md) and [dashboard](docs/dashboard.md)
- [Architecture](docs/architecture.md) (with the code map), [glossary](docs/glossary.md), [design decisions](docs/decisions.md) and the [plugin guide](docs/plugins/README.md)

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md), [development setup](docs/development.md) and the [design decisions](docs/decisions.md). Security problems: [SECURITY.md](SECURITY.md).

## License

Apache License 2.0. See [LICENSE](LICENSE).
