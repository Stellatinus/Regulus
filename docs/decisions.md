# Design decisions

The choices behind Regulus that the code alone does not explain: what was decided, why, and what is still open. The README says *how* things work; the decisions say *why they are that way*. They are made inside the [principles](principles.md) and may not contradict them (GOV-1, GOV-3).

Since #990 (2026-12-14) each decision is a file of its own under [`decisions/`](decisions/README.md), in a category and a subcategory, so that pull requests adding different decisions do not conflict. [How to write one](decisions/README.md). When a decision changes, update its file in the same pull request.

## Categories

| Category | What it holds | Subcategories |
|---|---|---|
| [Project and governance](decisions/project/README.md) | Foundations of the project: stack, licence, platforms, language; governance; releases and channels; how systems are verified. | [foundations](decisions/project/foundations/), [governance](decisions/project/governance/), [releases](decisions/project/releases/), [verification](decisions/project/verification/) |
| [Engineering](decisions/engineering/README.md) | CI, tests and measurements. | [ci](decisions/engineering/ci/), [measurement](decisions/engineering/measurement/), [tests](decisions/engineering/tests/) |
| [Supply chain](decisions/supply-chain/README.md) | Signing, provenance, the installer's checks, packages. | [packages](decisions/supply-chain/packages/), [signing](decisions/supply-chain/signing/) |
| [Updates and compatibility](decisions/updates/README.md) | How Regulus updates itself and stays compatible across versions: contracts, rollout, the update helper, the release list, what an update brings to the host. | [compatibility](decisions/updates/compatibility/), [helper](decisions/updates/helper/), [host-state](decisions/updates/host-state/), [release-list](decisions/updates/release-list/), [rollout](decisions/updates/rollout/) |
| [Hub data and storage](decisions/data/README.md) | The hub's database (SQLite, PostgreSQL), backups, the stored metrics history. | [backup](decisions/data/backup/), [database](decisions/data/database/), [metrics-history](decisions/data/metrics-history/) |
| [Agents and the node model](decisions/fleet/README.md) | Agents and their connection to the hub; roles, types and capabilities of nodes. | [agents](decisions/fleet/agents/), [node-model](decisions/fleet/node-model/) |
| [Hub redundancy, recovery and migration](decisions/redundancy/README.md) | One active hub, recovering agents when the hub changes, discovery, guided migration. | [degraded](decisions/redundancy/degraded/), [discovery](decisions/redundancy/discovery/), [failover](decisions/redundancy/failover/), [migration](decisions/redundancy/migration/), [out-of-band](decisions/redundancy/out-of-band/), [recovery](decisions/redundancy/recovery/), [roles](decisions/redundancy/roles/), [single-hub](decisions/redundancy/single-hub/), [standby](decisions/redundancy/standby/), [trust](decisions/redundancy/trust/) |
| [Security, identity and access](decisions/security/README.md) | Authentication, API tokens, certificates, the web surface, the audit log, the agent port. | [agent-port](decisions/security/agent-port/), [api-tokens](decisions/security/api-tokens/), [audit](decisions/security/audit/), [authentication](decisions/security/authentication/), [pki](decisions/security/pki/), [web](decisions/security/web/) |
| [Operating a node](decisions/node-ops/README.md) | What a person does on a node: console, terminals, system packages, power, disks, inventory, network. | [console](decisions/node-ops/console/), [disks](decisions/node-ops/disks/), [inventory](decisions/node-ops/inventory/), [network](decisions/node-ops/network/), [packages](decisions/node-ops/packages/), [power](decisions/node-ops/power/), [terminal](decisions/node-ops/terminal/) |
| [Metrics and alerts](decisions/monitoring/README.md) | Metrics, alerts and notifications. | [alerts](decisions/monitoring/alerts/), [metrics](decisions/monitoring/metrics/) |
| [Plugins, apps, automations and the store](decisions/ecosystem/README.md) | How Regulus interacts with what extends it: plugins, the store, apps, automations, managers. | [apps](decisions/ecosystem/apps/), [automations](decisions/ecosystem/automations/), [directions](decisions/ecosystem/directions/), [managers](decisions/ecosystem/managers/), [plugins](decisions/ecosystem/plugins/), [store](decisions/ecosystem/store/) |
| [Dashboard and experience](decisions/dashboard/README.md) | The dashboard's design system, translations and behaviour. | [behaviour](decisions/dashboard/behaviour/), [design-system](decisions/dashboard/design-system/), [i18n](decisions/dashboard/i18n/) |
| [Regulus Access](decisions/access/README.md) | The phone and desktop access to a group. | [direction](decisions/access/direction/) |

## Open questions

- Should the other privileged actions use a `sudoers.d` rule or a root helper like the updates? (#60)
- Plugin features, dependencies, signatures and isolation: see the open questions in [plugins](plugins/README.md).
- Do older stable versions get fixes, and how is a fix tagged from a release branch when the release workflow accepts only commits on `main`? (#438)
- How are old pre-releases deleted without breaking the update check, `latest.json`, installs of a kept release and rollbacks? (#439)

## Where the old sections went

Until #990 every decision was a section of this file. Each old section keeps its heading below, so links to it still work, and says where it went.

### Tech stack: Go and React

Moved to [Tech stack: Go and React](decisions/project/foundations/2026-11-28-tech-stack-go-react.md).

### License: Apache-2.0

Moved to [License: Apache-2.0](decisions/project/foundations/2026-11-28-license-apache-2-0.md).

### Platforms

Moved to [Platforms](decisions/project/foundations/2026-11-28-platforms.md).

### The dashboard exported as one HTML file with a fake hub

Moved to [The dashboard exported as one HTML file with a fake hub](decisions/dashboard/behaviour/2026-12-07-dashboard-exported-as-one-html-file-with-fake.md).

### Verified systems: three levels, major releases only, and one issue per system and level (#89)

Moved to [Verified systems: three levels, major releases only, and one issue per system and level (#89)](decisions/project/verification/0089-verified-systems-three-levels-major-releases-only-one.md).

### Roadmap: phases and milestones

Moved to [Roadmap: phases and milestones](decisions/project/releases/2026-11-28-roadmap-phases-milestones.md).

### Releases and channels

Moved to [Releases and channels](decisions/project/releases/2026-11-28-releases-channels.md).

### CI: documents-only changes and a shorter critical path (#488)

Moved to [CI: documents-only changes and a shorter critical path (#488)](decisions/engineering/ci/0488-ci-documents-only-changes-shorter-critical-path.md).

### Updates

Moved to [Updates](decisions/updates/rollout/2026-11-28-updates.md).

### The repository moved (audit issue #231)

Moved to [The repository moved (audit issue #231)](decisions/supply-chain/signing/0231-repository-moved-audit-issue.md).

### Updates: the rollback restores the SQLite database (audit issue #205)

Moved to [Updates: the rollback restores the SQLite database (audit issue #205)](decisions/data/database/0205-updates-rollback-restores-sqlite-database-audit-issue.md).

### Updates: a schema range and expand-only migrations (audit issue #247)

Moved to [Updates: a schema range and expand-only migrations (audit issue #247)](decisions/data/database/0247-updates-schema-range-expand-only-migrations-audit-issue.md).

### Disks: an identity that belongs to the drive (#148)

Moved to [Disks: an identity that belongs to the drive (#148)](decisions/node-ops/disks/0148-disks-identity-that-belongs-drive.md).

### The example plugin, and what regulus-plugins#2 could and could not deliver

Moved to [The example plugin, and what regulus-plugins#2 could and could not deliver](decisions/ecosystem/plugins/0002-example-plugin-what-regulus-plugins-could-could-not.md).

### Load measurements over real connections (#370)

Moved to [Load measurements over real connections (#370)](decisions/engineering/measurement/0370-load-measurements-over-real-connections.md).

### One hub per data directory, and reset-admin does not migrate (audit issue #217)

Moved to [One hub per data directory, and reset-admin does not migrate (audit issue #217)](decisions/redundancy/single-hub/0217-one-hub-per-data-directory-reset-admin-does.md).

### SQLite: one writer and a read pool, and no audit write under a lock (audit issue #219)

Moved to [SQLite: one writer and a read pool, and no audit write under a lock (audit issue #219)](decisions/data/database/0219-sqlite-one-writer-read-pool-no-audit-write.md).

### Agent presence is written off the handshake path (audit issue #218)

Moved to [Agent presence is written off the handshake path (audit issue #218)](decisions/fleet/agents/0218-agent-presence-written-off-handshake-path-audit-issue.md).

### Enrollment tokens: list, cancel, and one transaction (audit issue #202)

Moved to [Enrollment tokens: list, cancel, and one transaction (audit issue #202)](decisions/fleet/agents/0202-enrollment-tokens-list-cancel-one-transaction-audit-issue.md).

### Browser security headers (audit issue #201)

Moved to [Browser security headers (audit issue #201)](decisions/security/web/0201-browser-security-headers-audit-issue.md).

### Dashboard live data: a store with keys per agent (audit issue #224)

Moved to [Dashboard live data: a store with keys per agent (audit issue #224)](decisions/dashboard/behaviour/0224-dashboard-live-data-store-with-keys-per-agent.md).

### Dashboard: checked JSON, a root error boundary and reconnection with jitter (audit issue #229)

Moved to [Dashboard: checked JSON, a root error boundary and reconnection with jitter (audit issue #229)](decisions/dashboard/behaviour/0229-dashboard-checked-json-root-error-boundary-reconnection-with.md).

### Sign-in errors in the user's language (audit issue #311)

Moved to [Sign-in errors in the user's language (audit issue #311)](decisions/dashboard/i18n/0311-sign-errors-user-s-language-audit-issue.md).

### Metrics history: buckets on the hub, generic errors in the catalog (#320)

Moved to [Metrics history: buckets on the hub, generic errors in the catalog (#320)](decisions/monitoring/metrics/0320-metrics-history-buckets-hub-generic-errors-catalog.md).

### Resetting one's own credentials is refused (audit issue #203)

Moved to [Resetting one's own credentials is refused (audit issue #203)](decisions/security/authentication/0203-resetting-one-s-own-credentials-refused-audit-issue.md).

### Step-up re-authentication for sensitive actions (audit issue #279)

Moved to [Step-up re-authentication for sensitive actions (audit issue #279)](decisions/security/authentication/0279-step-up-re-authentication-sensitive-actions-audit-issue.md).

### The client address behind a reverse proxy: `trusted_proxies` (audit issue #196)

Moved to [The client address behind a reverse proxy: `trusted_proxies` (audit issue #196)](decisions/security/web/0196-client-address-behind-reverse-proxy-trustedproxies-audit-issue.md).

### The dashboard listens on loopback by default; HTTPS from the hub (audit issue #197)

Moved to [The dashboard listens on loopback by default; HTTPS from the hub (audit issue #197)](decisions/security/web/0197-dashboard-listens-loopback-by-default-https-from-hub.md).

### The audit log: time retention and a separate budget for failures anyone can cause (audit issue #200)

Moved to [The audit log: time retention and a separate budget for failures anyone can cause (audit issue #200)](decisions/security/audit/0200-audit-log-time-retention-separate-budget-failures-anyone.md).

### Agents that are too old: an update-only session (audit issue #212)

Moved to [Agents that are too old: an update-only session (audit issue #212)](decisions/updates/compatibility/0212-agents-that-too-old-update-only-session-audit.md).

### Versioning: contracts instead of modules (#227)

Moved to [Versioning: contracts instead of modules (#227)](decisions/updates/compatibility/0227-versioning-contracts-instead-modules.md).

### Updates: an interrupted update is settled when the machine starts (audit issue #246)

Moved to [Updates: an interrupted update is settled when the machine starts (audit issue #246)](decisions/updates/helper/0246-updates-interrupted-update-settled-when-machine-starts-audit.md).

### Updates: reading the release list (audit issue #213)

Moved to [Updates: reading the release list (audit issue #213)](decisions/updates/release-list/0213-updates-reading-release-list-audit-issue.md).

### Updates: the rollout judges a server after the helper's stability window (audit issue #211)

Moved to [Updates: the rollout judges a server after the helper's stability window (audit issue #211)](decisions/updates/rollout/0211-updates-rollout-judges-server-after-helper-s-stability.md).

### Updates: a hub without its status socket can still be updated (audit issue #312)

Moved to [Updates: a hub without its status socket can still be updated (audit issue #312)](decisions/updates/helper/0312-updates-hub-without-status-socket-can-still-be.md).

### Updates: concurrent stagings share the cache (audit issue #314)

Moved to [Updates: concurrent stagings share the cache (audit issue #314)](decisions/updates/helper/0314-updates-concurrent-stagings-share-cache-audit-issue.md).

### Hub backup: export in `storage`, stage first, restore at the backup's schema (#407, #408)

Moved to [Hub backup: export in `storage`, stage first, restore at the backup's schema (#407, #408)](decisions/data/backup/0407-hub-backup-export-storage-stage-first-restore-at.md).

### Alerts: the evaluator is a package of its own, and recovery is counted from the first clean evaluation (#404)

Moved to [Alerts: the evaluator is a package of its own, and recovery is counted from the first clean evaluation (#404)](decisions/monitoring/alerts/0404-alerts-evaluator-package-own-recovery-counted-from-first.md).

### API tokens: bearer branch, permission intersection and what a token never does (#406)

Moved to [API tokens: bearer branch, permission intersection and what a token never does (#406)](decisions/security/api-tokens/0406-api-tokens-bearer-branch-permission-intersection-what-token.md).

### Persistent metrics history: storage, flush and pruning (#405)

Moved to [Persistent metrics history: storage, flush and pruning (#405)](decisions/data/metrics-history/0405-persistent-metrics-history-storage-flush-pruning.md).

### Certificate end dates: kept, shown and warned about (audit issue #245)

Moved to [Certificate end dates: kept, shown and warned about (audit issue #245)](decisions/security/pki/0245-certificate-end-dates-kept-shown-warned-about-audit.md).

### A dead hub connection: keepalive, and gaps instead of a replay buffer (audit issue #222)

Moved to [A dead hub connection: keepalive, and gaps instead of a replay buffer (audit issue #222)](decisions/fleet/agents/0222-dead-hub-connection-keepalive-gaps-instead-replay-buffer.md).

### Replaying the reports of an outage (#334)

Moved to [Replaying the reports of an outage (#334)](decisions/fleet/agents/0334-replaying-reports-outage.md).

### Agent port: a global metrics budget, deny by default and a cap on live streams (audit issue #244)

Moved to [Agent port: a global metrics budget, deny by default and a cap on live streams (audit issue #244)](decisions/security/agent-port/0244-agent-port-global-metrics-budget-deny-by-default.md).

### Fuzz tests for the /proc parsers and the network rates (audit issue #228)

Moved to [Fuzz tests for the /proc parsers and the network rates (audit issue #228)](decisions/engineering/tests/0228-fuzz-tests-proc-parsers-network-rates-audit-issue.md).

### Containers: the agent reads its cgroup limits (#325)

Moved to [Containers: the agent reads its cgroup limits (#325)](decisions/fleet/agents/0325-containers-agent-reads-cgroup-limits.md).

### CPU unknown is null, not 0 (#340)

Moved to [CPU unknown is null, not 0 (#340)](decisions/monitoring/metrics/0340-cpu-unknown-null-not-0.md).

### An end-to-end test with the real binaries (audit issue #233)

Moved to [An end-to-end test with the real binaries (audit issue #233)](decisions/engineering/tests/0233-end-end-test-with-real-binaries-audit-issue.md).

### Certificate kinds: every certificate of the hub CA says what it is for (audit issue #316)

Moved to [Certificate kinds: every certificate of the hub CA says what it is for (audit issue #316)](decisions/security/pki/0316-certificate-kinds-every-certificate-hub-ca-says-what.md).

### Console: network reachability and following the log (#369)

Moved to [Console: network reachability and following the log (#369)](decisions/node-ops/console/0369-console-network-reachability-following-log.md).

### Console on an agent-only server: its own view (#434)

Moved to [Console on an agent-only server: its own view (#434)](decisions/node-ops/console/0434-console-agent-only-server-own-view.md).

### Updates: a local policy, reproducible builds and provenance (#215)

Moved to [Updates: a local policy, reproducible builds and provenance (#215)](decisions/supply-chain/signing/0215-updates-local-policy-reproducible-builds-provenance.md).

### Updates: a custom data_dir, SBOMs of the packages, the rebuild of a tag and the policy on the page (#378)

Moved to [Updates: a custom data_dir, SBOMs of the packages, the rebuild of a tag and the policy on the page (#378)](decisions/updates/helper/0378-updates-custom-datadir-sboms-packages-rebuild-tag-policy.md).

### Remote agents from the dashboard

Moved to [Remote agents from the dashboard](decisions/fleet/agents/2026-11-28-remote-agents-from-dashboard.md).

### Metrics for Prometheus (#389)

Moved to [Metrics for Prometheus (#389)](decisions/monitoring/metrics/0389-metrics-prometheus.md).

### System packages (apt): observe, then three fixed operations (#451)

Moved to [System packages (apt): observe, then three fixed operations (#451)](decisions/node-ops/packages/0451-system-packages-apt-observe-then-three-fixed-operations.md).

### Apt: the package `regulus`, chosen packages and live progress (#683, #711, #871)

Moved to [Apt: the package `regulus`, chosen packages and live progress (#683, #711, #871)](decisions/node-ops/packages/0683-apt-package-regulus-chosen-packages-live-progress.md).

### Updates: a PostgreSQL hub is not refused without a backup (#383)

Moved to [Updates: a PostgreSQL hub is not refused without a backup (#383)](decisions/updates/rollout/0383-updates-postgresql-hub-not-refused-without-backup.md).

### Browser tests: Playwright outside the dashboard project (#390)

Moved to [Browser tests: Playwright outside the dashboard project (#390)](decisions/engineering/tests/0390-browser-tests-playwright-outside-dashboard-project.md).

### The Servers list shows the node role (#429)

Moved to [The Servers list shows the node role (#429)](decisions/fleet/node-model/0429-servers-list-shows-node-role.md).

### The live indicator while the hub restarts (#435)

Moved to [The live indicator while the hub restarts (#435)](decisions/dashboard/behaviour/0435-live-indicator-while-hub-restarts.md).

### Updates: the executable keeps mode 0755 under the helper's umask (#448)

Moved to [Updates: the executable keeps mode 0755 under the helper's umask (#448)](decisions/updates/helper/0448-updates-executable-keeps-mode-0755-under-helper-s.md).

### Updates: a cancelled check is not a failed check (#453)

Moved to [Updates: a cancelled check is not a failed check (#453)](decisions/updates/release-list/0453-updates-cancelled-check-not-failed-check.md).

### Updates: a busy release server is asked again (#456)

Moved to [Updates: a busy release server is asked again (#456)](decisions/updates/release-list/0456-updates-busy-release-server-asked-again.md).

### Console: the remote agents action turns them off while they are on (#458)

Moved to [Console: the remote agents action turns them off while they are on (#458)](decisions/node-ops/console/0458-console-remote-agents-action-turns-them-off-while.md).

### Agents: `regulus agent set-hub` and hub recovery when the hub's address changes (#455, split into #974–#978)

Moved to [Agents: `regulus agent set-hub` and hub recovery when the hub's address changes (#455, split into #974–#978)](decisions/redundancy/recovery/0455-agents-regulus-agent-set-hub-hub-recovery-when.md).

### The plugin store has its own repository (2026-11-25)

Moved to [The plugin store has its own repository (2026-11-25)](decisions/ecosystem/store/2026-11-25-plugin-store-has-own-repository.md).

### Web UI: design system v3 (2026-11-25)

Moved to [Web UI: design system v3 (2026-11-25)](decisions/dashboard/design-system/2026-11-25-web-ui-design-system-v3.md).

### Web UI: the second version of the console design (2026-11-26)

Moved to [Web UI: the second version of the console design (2026-11-26)](decisions/dashboard/design-system/2026-11-26-web-ui-second-version-console-design.md).

### Verification status

Moved to [the verification log](verified-systems.md#verification-log) in `verified-systems.md`.

#### The `.rpm` (#235)

Moved to [The `.rpm` (#235)](decisions/supply-chain/packages/0235-rpm.md).

### Language: English only, GUI in English and Italian

Moved to [Language: English only, GUI in English and Italian](decisions/project/foundations/2026-11-28-language-english-only-gui-english-italian.md).

### Database: SQLite by default, PostgreSQL by configuration

Moved to [Database: SQLite by default, PostgreSQL by configuration](decisions/data/database/2026-11-28-database-sqlite-by-default-postgresql-by-configuration.md).

### Installer: the database choice (#123)

Moved to [Installer: the database choice (#123)](decisions/data/database/0123-installer-database-choice.md).

### Moving between SQLite and PostgreSQL (#124)

Moved to [Moving between SQLite and PostgreSQL (#124)](decisions/data/database/0124-moving-between-sqlite-postgresql.md).

### Regulus Access: direction (not final; epic #152)

Moved to [Regulus Access: direction (not final; epic #152)](decisions/access/direction/0152-regulus-access-direction-not-final-epic.md).

### Installer: a local PostgreSQL (#139)

Moved to [Installer: a local PostgreSQL (#139)](decisions/data/database/0139-installer-local-postgresql.md).

### GUI translations: dashboard mechanism (#125, proposal in progress)

Moved to [GUI translations: dashboard mechanism (#125, proposal in progress)](decisions/dashboard/i18n/0125-gui-translations-dashboard-mechanism.md).

Its items:

- [Console, the rest of the texts (#191)](decisions/node-ops/console/0191-console-rest-texts.md)
- [`cmd/regulus` texts are CLI, English only (#191)](decisions/dashboard/i18n/0191-cmd-regulus-texts-cli-english-only.md)
- [Setting errors carry a code (#318)](decisions/node-ops/console/0318-setting-errors-carry-code.md)
- [`config set` removes the temporary files a killed writer left (#399)](decisions/node-ops/console/0399-config-set-removes-temporary-files-killed-writer-left.md)
- [`keep_old_listen` runs only across the loopback change (#397)](decisions/security/web/0397-keepoldlisten-runs-only-across-loopback-change.md)
- [Package script fixes from the audit (#398)](decisions/supply-chain/packages/0398-package-script-fixes-from-audit.md)
- [The package lifecycle runs in CI (#400)](decisions/engineering/ci/0400-package-lifecycle-runs-ci.md)
- [Helper scripts and units, audit #402](decisions/supply-chain/packages/0402-helper-scripts-units-audit.md)
- [Signing identity across a move (#392)](decisions/supply-chain/signing/0392-signing-identity-across-move.md)
- [Plugin widgets run in a sandboxed frame, never in the dashboard's page (#315)](decisions/ecosystem/plugins/0315-plugin-widgets-run-sandboxed-frame-never-dashboard-s.md)
- [Alerts: evaluated on the hub, quiet by default, one delivery package (#386)](decisions/monitoring/alerts/0386-alerts-evaluated-hub-quiet-by-default-one-delivery.md)
- [Persistent metrics history: two tiers of buckets, written once a minute (#387)](decisions/data/metrics-history/0387-persistent-metrics-history-two-tiers-buckets-written-once.md)
- [API tokens: bearer, hashed, a subset of the owner, never step-up (#388)](decisions/security/api-tokens/0388-api-tokens-bearer-hashed-subset-owner-never-step.md)
- [Hub backup: one `age`-encrypted file, a portable export, restore offline from the console (#253)](decisions/data/backup/0253-hub-backup-one-age-encrypted-file-portable-export.md)
- [The rollout judges by the helper's result when the agent reports it (#337)](decisions/updates/rollout/0337-rollout-judges-by-helper-s-result-when-agent.md)
- [A refusal by the helper is known within a heartbeat (#411)](decisions/updates/rollout/0411-refusal-by-helper-known-within-heartbeat.md)
- [Virtual machines: do not build, for now (#300)](decisions/fleet/node-model/0300-virtual-machines-do-not-build-now.md) (partly superseded by [Virtual machines: build them after 1.0 (#632)](decisions/fleet/node-model/0632-virtual-machines.md))
- [Backup node: through the hub, ciphertext only (#166)](decisions/fleet/node-model/0166-backup-node-through-hub-ciphertext-only.md)
- [Firewall node: a later node type on nftables, read an existing firewall now (#284)](decisions/fleet/node-model/0284-firewall-node-later-node-type-nftables-read-existing.md)
- [Apps: Compose plus `x-regulus`, images by digest, requests an administrator approves (#288)](decisions/ecosystem/apps/0288-apps-compose-plus-x-regulus-images-by-digest.md)
- [Managers: scheduled jobs (#299)](decisions/ecosystem/managers/0299-managers-scheduled-jobs.md)
- [Managers: system updates (#298)](decisions/ecosystem/managers/0298-managers-system-updates.md)
- [Managers: UPS (#297)](decisions/ecosystem/managers/0297-managers-ups.md)
- [Managers: reverse proxy (#296)](decisions/ecosystem/managers/0296-managers-reverse-proxy.md)
- [Managers: backup manager (#295)](decisions/ecosystem/managers/0295-managers-backup-manager.md)
- [Managers: shares (#294)](decisions/ecosystem/managers/0294-managers-shares.md)
- [Managers: storage and volumes (#293)](decisions/ecosystem/managers/0293-managers-storage-volumes.md)
- [Managers: wake (#292)](decisions/ecosystem/managers/0292-managers-wake.md)
- [Managers: VPN (#291)](decisions/ecosystem/managers/0291-managers-vpn.md)
- [Managers: firewall (#290)](decisions/ecosystem/managers/0290-managers-firewall.md)
- [Managers: containers (#289)](decisions/ecosystem/managers/0289-managers-containers.md)
- [Managers: RAID (#285)](decisions/ecosystem/managers/0285-managers-raid.md)
- [Managers: the model (#287)](decisions/ecosystem/managers/0287-managers-model.md)
- [The hub has no log file; the Logs tab says where to read it without journald (#375)](decisions/node-ops/console/0375-hub-has-no-log-file-logs-tab-says.md)
- [What the hub names by an id is translated in the dashboard (#125)](decisions/dashboard/i18n/0125-what-hub-names-by-id-translated-dashboard.md)
- [The hub's other answers carry a code and arguments (#354)](decisions/dashboard/i18n/0354-hub-s-other-answers-carry-code-arguments.md)
- [The `detail` of an audit entry, and the messages of the helper and of a rollout, carry a code and arguments (#368, was #354 parts 1 and 3)](decisions/dashboard/i18n/0368-detail-audit-entry-messages-helper-rollout-carry-code.md)

### The plugin store: the client here, the catalog there (2026-11-25, proposed)

Moved to [The plugin store: the client here, the catalog there (2026-11-25, proposed)](decisions/ecosystem/store/2026-11-25-plugin-store-client-here-catalog-there-proposed.md).

### The store backend, read side (2026-11-26)

Moved to [The store backend, read side (2026-11-26)](decisions/ecosystem/store/2026-11-26-store-backend-read-side.md).

### The store backend, install, update and remove (2026-11-26)

Moved to [The store backend, install, update and remove (2026-11-26)](decisions/ecosystem/store/2026-11-26-store-backend-install-update-remove.md).

### The store reads the apps index (2026-12-06, #774)

Moved to [The store reads the apps index (2026-12-06, #774)](decisions/ecosystem/store/0774-store-reads-apps-index.md).

### Every app is listed, whatever its channel (2026-12-07)

Moved to [Every app is listed, whatever its channel (2026-12-07)](decisions/ecosystem/store/2026-12-07-every-app-listed-whatever-channel.md).

### Direction of 2026-11-26: dashboard, first plugin, apps, widgets, Docker (proposed, not designed)

Moved to [Direction of 2026-11-26: dashboard, first plugin, apps, widgets, Docker (proposed, not designed)](decisions/ecosystem/directions/2026-11-26-direction-dashboard-first-plugin-apps-widgets-docker-proposed.md).

### Plugins: manifest and runtime (#19)

Moved to [Plugins: manifest and runtime (#19)](decisions/ecosystem/plugins/0019-plugins-manifest-runtime.md).

### Plugins on the hub and their state (#262)

Moved to [Plugins on the hub and their state (#262)](decisions/ecosystem/plugins/0262-plugins-hub-their-state.md).

### Invalid plugins, the Health check and live plugin changes (#319)

Moved to [Invalid plugins, the Health check and live plugin changes (#319)](decisions/ecosystem/plugins/0319-invalid-plugins-health-check-live-plugin-changes.md).

### A plugin's page in the dashboard, and the bridge (#21, #261, minimal, 2026-11-26)

Moved to [A plugin's page in the dashboard, and the bridge (#21, #261, minimal, 2026-11-26)](decisions/ecosystem/plugins/0021-plugin-s-page-dashboard-bridge.md).

### Managers, backends and apps (epic #286, proposed)

Moved to [Managers, backends and apps (epic #286, proposed)](decisions/ecosystem/managers/0286-managers-backends-apps-epic-proposed.md).

### Web UI: the machine room direction (#91)

Moved to [Web UI: the machine room direction (#91)](decisions/dashboard/design-system/0091-web-ui-machine-room-direction.md).

### Changing a node's type, and guided installation (#164, #165, proposed)

Moved to [Changing a node's type, and guided installation (#164, #165, proposed)](decisions/fleet/node-model/0164-changing-node-s-type-guided-installation.md).

### Capabilities: consent is part of the model (audit issue #317)

Moved to [Capabilities: consent is part of the model (audit issue #317)](decisions/fleet/node-model/0317-capabilities-consent-part-model-audit-issue.md).

### SSH terminal: SSH with a key on the hub, one account per node, turned on at the node (2026-12-02)

Moved to [SSH terminal: SSH with a key on the hub, one account per node, turned on at the node (2026-12-02)](decisions/node-ops/terminal/2026-12-02-ssh-terminal-ssh-with-key-hub-one-account.md).

#### SSH terminal, hub side: how it was built (2026-12-02)

Moved to [SSH terminal, hub side: how it was built (2026-12-02)](decisions/node-ops/terminal/2026-12-02-ssh-terminal-hub-side-how-was-built.md).

### Web terminal and file browser (#236, #237, proposed; the terminal part superseded above)

Moved to [Web terminal and file browser (#236, #237, proposed; the terminal part superseded above)](decisions/node-ops/terminal/0236-web-terminal-file-browser.md).

### Network visibility: open ports and the traffic map (#282, #283, proposed)

Moved to [Network visibility: open ports and the traffic map (#282, #283, proposed)](decisions/node-ops/network/0282-network-visibility-open-ports-traffic-map.md).

### install.sh requires a valid signature, with the exact tag identity (#208)

Moved to [install.sh requires a valid signature, with the exact tag identity (#208)](decisions/supply-chain/signing/0208-install-sh-requires-valid-signature-with-exact-tag.md).

### The release workflow: build apart from signing (#206)

Moved to [The release workflow: build apart from signing (#206)](decisions/supply-chain/signing/0206-release-workflow-build-apart-from-signing.md).

### The embedded Sigstore root: not harmless when stale (#214, partly done)

Moved to [The embedded Sigstore root: not harmless when stale (#214, partly done)](decisions/supply-chain/signing/0214-embedded-sigstore-root-not-harmless-when-stale.md).

### Who can make a trusted release (#207, partly done)

Moved to [Who can make a trusted release (#207, partly done)](decisions/supply-chain/signing/0207-who-can-make-trusted-release.md).

### Load test of the hub (#234, partly done)

Moved to [Load test of the hub (#234, partly done)](decisions/engineering/measurement/0234-load-test-hub.md).

### What one node costs the hub: measured with real agents, over a full history (#606, 2026-11-30)

Moved to [What one node costs the hub: measured with real agents, over a full history (#606, 2026-11-30)](decisions/engineering/measurement/0606-what-one-node-costs-hub-measured-with-real.md).

### An update must bring the installation up to date, not only the executable (2026-11-26, #526)

Moved to [An update must bring the installation up to date, not only the executable (2026-11-26, #526)](decisions/updates/compatibility/0526-update-must-bring-installation-up-date-not-only.md).

### Web UI: the third version of the console design (2026-11-28)

Moved to [Web UI: the third version of the console design (2026-11-28)](decisions/dashboard/design-system/2026-11-28-web-ui-third-version-console-design.md).

### Colour themes (design, **proposed, waiting for the maintainer's agreement**, #516)

Moved to [Colour themes (design, **proposed, waiting for the maintainer's agreement**, #516)](decisions/dashboard/design-system/0516-colour-themes-design-proposed-waiting-maintainer-s-agreement.md).

### Web UI: building from v3.2 (2026-11-28, #558)

Moved to [Web UI: building from v3.2 (2026-11-28, #558)](decisions/dashboard/design-system/0558-web-ui-building-from-v3-2.md).

#### Store: the 2FA dialog and the plugins directory's mode (2026-11-28)

Moved to [Store: the 2FA dialog and the plugins directory's mode (2026-11-28)](decisions/ecosystem/store/2026-11-28-store-2fa-dialog-plugins-directory-s-mode.md).

### Removing a plugin, and repairing one (#573, 2026-11-29)

Moved to [Removing a plugin, and repairing one (#573, 2026-11-29)](decisions/ecosystem/plugins/0573-removing-plugin-repairing-one.md).

### The core's disk panel is reduced; page-only plugins are listed (0.4.1-beta.3, 2026-11-29)

Moved to [The core's disk panel is reduced; page-only plugins are listed (0.4.1-beta.3, 2026-11-29)](decisions/ecosystem/plugins/2026-11-29-core-s-disk-panel-reduced-page-only-plugins.md).

Its items:

- [The audit log is searched and filtered on the server (#565)](decisions/security/audit/0565-audit-log-searched-filtered-server.md)
- [The API and the chart ranges of the stored metrics history (#416)](decisions/data/metrics-history/0416-api-chart-ranges-stored-metrics-history.md)
- [The backup is made from the dashboard (#418)](decisions/data/backup/0418-backup-made-from-dashboard.md)
- [The Account page of the API tokens and the pruning of old rows (#417)](decisions/security/api-tokens/0417-account-page-api-tokens-pruning-old-rows.md)
- [The alerts API (#415)](decisions/monitoring/alerts/0415-alerts-api.md)
- [Delivery by email and signed webhooks (`internal/notify`) (#414)](decisions/monitoring/alerts/0414-delivery-by-email-signed-webhooks-internal-notify.md)
- [Remote agents turned on from the dashboard can be turned off (#459)](decisions/fleet/agents/0459-remote-agents-turned-from-dashboard-can-be-turned.md)
- [Agent certificate renewal (design and implementation) (#128)](decisions/security/pki/0128-agent-certificate-renewal-design-implementation.md)
- [Retiring a server: revoke, then uninstall (#391)](decisions/fleet/agents/0391-retiring-server-revoke-then-uninstall.md)

### The apps and automations repositories exist (2026-11-30, #588)

Moved to [The apps and automations repositories exist (2026-11-30, #588)](decisions/ecosystem/automations/0588-apps-automations-repositories-exist.md).

### Updates: an optional GitHub token for the release list (#447)

Moved to [Updates: an optional GitHub token for the release list (#447)](decisions/updates/release-list/0447-updates-optional-github-token-release-list.md).

### Updates: servers that have not reconnected after the hub restarted are listed as waiting (#531)

Moved to [Updates: servers that have not reconnected after the hub restarted are listed as waiting (#531)](decisions/updates/rollout/0531-updates-servers-that-have-not-reconnected-after-hub.md).

### Updates: moving to a less stable level asks first (#487)

Moved to [Updates: moving to a less stable level asks first (#487)](decisions/updates/release-list/0487-updates-moving-less-stable-level-asks-first.md).

### Updates: what an update leaves behind is shown, not rewritten (#254)

Moved to [Updates: what an update leaves behind is shown, not rewritten (#254)](decisions/updates/host-state/0254-updates-what-update-leaves-behind-shown-not-rewritten.md).

### The units of an agent: reported in the heartbeat, shown in the core, repaired through its own helper (#643, #707, #791)

Moved to [The units of an agent: reported in the heartbeat, shown in the core, repaired through its own helper (#643, #707, #791)](decisions/updates/host-state/0643-units-agent-reported-heartbeat-shown-core-repaired-through.md).

### Updates: the Repair button creates what is missing, through the update helper (#787)

Moved to [Updates: the Repair button creates what is missing, through the update helper (#787)](decisions/updates/host-state/0787-updates-repair-button-creates-what-missing-through-update.md).

### Dashboard front-end batch: twelve small issues in one pull request (#494, #571, #577, #578, #595, #596, #611, #614, #615, #617, #618, #619)

Moved to [Dashboard front-end batch: twelve small issues in one pull request (#494, #571, #577, #578, #595, #596, #611, #614, #615, #617, #618, #619)](decisions/dashboard/behaviour/0494-dashboard-front-end-batch-twelve-small-issues-one.md).

### Plugin check command, the index fixture and the pinned identity (#500, #501, #502, 2026-11-30)

Moved to [Plugin check command, the index fixture and the pinned identity (#500, #501, #502, 2026-11-30)](decisions/ecosystem/plugins/0500-plugin-check-command-index-fixture-pinned-identity.md).

### The dashboard shows only what a person can use (#621, #629)

Moved to [The dashboard shows only what a person can use (#621, #629)](decisions/security/web/0621-dashboard-shows-only-what-person-can-use.md).

### Lab: experimental options are browser-local (#598)

Moved to [Lab: experimental options are browser-local (#598)](decisions/dashboard/behaviour/0598-lab-experimental-options-browser-local.md).

### The dashboard is compressed at build time and split by page (#602)

Moved to [The dashboard is compressed at build time and split by page (#602)](decisions/dashboard/behaviour/0602-dashboard-compressed-at-build-time-split-by-page.md).

### Small machines: a memory limit and a budget chosen from the memory (#601)

Moved to [Small machines: a memory limit and a budget chosen from the memory (#601)](decisions/data/database/0601-small-machines-memory-limit-budget-chosen-from-memory.md).

### Alert channels: what the API never says (#650)

Moved to [Alert channels: what the API never says (#650)](decisions/monitoring/alerts/0650-alert-channels-what-api-never-says.md).

### Agent certificate renewal: a new key, and the pair in one file (#653)

Moved to [Agent certificate renewal: a new key, and the pair in one file (#653)](decisions/security/pki/0653-agent-certificate-renewal-new-key-pair-one-file.md).

### A test plugin that breaks on purpose, and a key that keeps it out of the store (#627)

Moved to [A test plugin that breaks on purpose, and a key that keeps it out of the store (#627)](decisions/ecosystem/plugins/0627-test-plugin-that-breaks-purpose-key-that-keeps.md).

### Plugins are on the hubs only: the agent-side runtime is removed (#566)

Moved to [Plugins are on the hubs only: the agent-side runtime is removed (#566)](decisions/ecosystem/plugins/0566-plugins-hubs-only-agent-side-runtime-removed.md).

### Phone scenarios in the browser test, and what they found (#637)

Moved to [Phone scenarios in the browser test, and what they found (#637)](decisions/engineering/tests/0637-phone-scenarios-browser-test-what-they-found.md).

### Release levels and numbers (2026-12-02)

Moved to [Release levels and numbers (2026-12-02)](decisions/project/releases/2026-12-02-release-levels-numbers.md).

### The terminals of the node window: canvas renderer, OSC 777 chains and sessions that are never remounted (2026-12-02)

Moved to [The terminals of the node window: canvas renderer, OSC 777 chains and sessions that are never remounted (2026-12-02)](decisions/node-ops/terminal/2026-12-02-terminals-node-window-canvas-renderer-osc-777-chains.md).

### Restart and shut down a node: a fixed-operation root helper, a planned stop kept in memory (2026-12-03)

Moved to [Restart and shut down a node: a fixed-operation root helper, a planned stop kept in memory (2026-12-03)](decisions/node-ops/power/2026-12-03-restart-shut-down-node-fixed-operation-root-helper.md).

### Terminal over plain HTTP: an administrator's switch in Settings, Security (2026-12-03)

Moved to [Terminal over plain HTTP: an administrator's switch in Settings, Security (2026-12-03)](decisions/security/web/2026-12-03-terminal-over-plain-http-administrator-s-switch-settings.md).

### The plugin SDK is a module of its own, with its own path (#463, 2026-12-04)

Moved to [The plugin SDK is a module of its own, with its own path (#463, 2026-12-04)](decisions/ecosystem/plugins/0463-plugin-sdk-module-own-with-own-path.md).

### Notifications: ntfy as a kind of channel, private by construction (#724 to #726, 2026-12-04)

Moved to [Notifications: ntfy as a kind of channel, private by construction (#724 to #726, 2026-12-04)](decisions/monitoring/alerts/0724-notifications-ntfy-as-kind-channel-private-by-construction.md).

### Direction of 2026-12-04: apps across nodes (proposed, not designed)

Moved to [Direction of 2026-12-04: apps across nodes (proposed, not designed)](decisions/ecosystem/directions/2026-12-04-direction-apps-across-nodes-proposed-not-designed.md).

### Apps: Docker detection and install, custom apps, a root helper for the runtime, any node (#737 to #740, #748, #410, 2026-12-06)

Moved to [Apps: Docker detection and install, custom apps, a root helper for the runtime, any node (#737 to #740, #748, #410, 2026-12-06)](decisions/ecosystem/apps/0737-apps-docker-detection-install-custom-apps-root-helper.md).

### Direction of 2026-12-06: the Store section, automations across nodes, opaque addresses (proposed, not agreed)

Moved to [Direction of 2026-12-06: the Store section, automations across nodes, opaque addresses (proposed, not agreed)](decisions/ecosystem/directions/2026-12-06-direction-store-section-automations-across-nodes-opaque-addresses.md).

#### The Store section (#793, with #584, #475)

Moved to [The Store section (#793, with #584, #475)](decisions/ecosystem/store/0793-store-section.md).

#### Docker on nodes (#795, #796)

Moved to [Docker on nodes (#795, #796)](decisions/ecosystem/apps/0795-docker-nodes.md).

#### The profile of an account (#864, 2026-12-09)

Moved to [The profile of an account (#864, 2026-12-09)](decisions/security/authentication/0864-profile-account.md).

#### Custom apps and the store (#797, #798, #802)

Moved to [Custom apps and the store (#797, #798, #802)](decisions/ecosystem/apps/0797-custom-apps-store.md).

#### Automations across nodes (#803, Regulus-Automations#6)

Moved to [Automations across nodes (#803, Regulus-Automations#6)](decisions/ecosystem/automations/0803-automations-across-nodes.md).

#### The node window (#799, #800)

Moved to [The node window (#799, #800)](decisions/dashboard/behaviour/0799-node-window.md).

#### Opaque addresses (#801)

Moved to [Opaque addresses (#801)](decisions/dashboard/behaviour/0801-opaque-addresses.md).

### Automated apps: read in the hub, installed as a custom app, Store request by hand (#810 to #818, 2026-12-07)

Moved to [Automated apps: read in the hub, installed as a custom app, Store request by hand (#810 to #818, 2026-12-07)](decisions/ecosystem/apps/0810-automated-apps-read-hub-installed-as-custom-app.md).

### Web UI: components first (2026-12-08)

Moved to [Web UI: components first (2026-12-08)](decisions/dashboard/design-system/2026-12-08-web-ui-components-first.md).

### Web UI: one set of form, badge, table, tab and dialog components (2026-12-09, #848 to #852)

Moved to [Web UI: one set of form, badge, table, tab and dialog components (2026-12-09, #848 to #852)](decisions/dashboard/design-system/0848-web-ui-one-set-form-badge-table-tab.md).

### Settings against design V4: draw what is missing, disable it, say why (2026-12-08)

Moved to [Settings against design V4: draw what is missing, disable it, say why (2026-12-08)](decisions/dashboard/design-system/2026-12-08-settings-against-design-v4-draw-what-missing-disable.md).

### The node window updates one node: the same hub calls, apt marked at the end, Update all in an order (2026-12-08)

Moved to [The node window updates one node: the same hub calls, apt marked at the end, Update all in an order (2026-12-08)](decisions/node-ops/packages/2026-12-08-node-window-updates-one-node-same-hub-calls.md).

### Check now in three places; the release is checked from the node (2026-12-08)

Moved to [Check now in three places; the release is checked from the node (2026-12-08)](decisions/dashboard/behaviour/2026-12-08-check-now-three-places-release-checked-from-node.md).

### Group updates from the Nodes page (#883)

Moved to [Group updates from the Nodes page (#883)](decisions/dashboard/behaviour/0883-group-updates-from-nodes-page.md).

### Dashboard as V4: bento cards and a picker, no drag and resize (#819, stacked PR 3/3)

Moved to [Dashboard as V4: bento cards and a picker, no drag and resize (#819, stacked PR 3/3)](decisions/dashboard/design-system/0819-dashboard-as-v4-bento-cards-picker-no-drag.md).

### Updates: no rollout while the hub's own update is not finished (#823)

Moved to [Updates: no rollout while the hub's own update is not finished (#823)](decisions/updates/rollout/0823-updates-no-rollout-while-hub-s-own-update.md).

### SSH terminal: a real login before the key leaves, closing on the event, and 2.5 MiB per session (#678, #679, #680, #684, 2026-12-10)

Moved to [SSH terminal: a real login before the key leaves, closing on the event, and 2.5 MiB per session (#678, #679, #680, #684, 2026-12-10)](decisions/node-ops/terminal/0678-ssh-terminal-real-login-before-key-leaves-closing.md).

### Database: Check now runs the checks of `regulus db check` (#884)

Moved to [Database: Check now runs the checks of `regulus db check` (#884)](decisions/data/database/0884-database-check-now-runs-checks-regulus-db-check.md).

### API tokens explain themselves, and have a guide (#776, #778, 2026-12-10)

Moved to [API tokens explain themselves, and have a guide (#776, #778, 2026-12-10)](decisions/security/api-tokens/0776-api-tokens-explain-themselves-have-guide.md).

### API tokens: rename, note, rotate and revoke all (#780, 2026-12-10)

Moved to [API tokens: rename, note, rotate and revoke all (#780, 2026-12-10)](decisions/security/api-tokens/0780-api-tokens-rename-note-rotate-revoke-all.md).

### Apps: the validator accepts the requests of the design (#760)

Moved to [Apps: the validator accepts the requests of the design (#760)](decisions/ecosystem/apps/0760-apps-validator-accepts-requests-design.md).

### Passkeys (#50)

Moved to [Passkeys (#50)](decisions/security/authentication/0050-passkeys.md).

### The agent protocol may drop a reserved field (#662)

Moved to [The agent protocol may drop a reserved field (#662)](decisions/updates/compatibility/0662-agent-protocol-may-drop-reserved-field.md).

### Hub backup: scheduled and pre-update backups, and the restore from the dashboard (#651)

Moved to [Hub backup: scheduled and pre-update backups, and the restore from the dashboard (#651)](decisions/data/backup/0651-hub-backup-scheduled-pre-update-backups-restore-from.md).

### Server inventory: a new permission, a fingerprint, the hub keeps the last one (#62, 2026-12-10)

Moved to [Server inventory: a new permission, a fingerprint, the hub keeps the last one (#62, 2026-12-10)](decisions/node-ops/inventory/0062-server-inventory-new-permission-fingerprint-hub-keeps-last.md).

### Disk health: S.M.A.R.T. through an opt-in read-only root helper, a long history on the hub (#149)

Moved to [Disk health: S.M.A.R.T. through an opt-in read-only root helper, a long history on the hub (#149)](decisions/node-ops/disks/0149-disk-health-s-m-r-t-through-opt.md).

### API reference metadata lives in OpenAPI extensions (#779)

Moved to [API reference metadata lives in OpenAPI extensions (#779)](decisions/security/api-tokens/0779-api-reference-metadata-lives-openapi-extensions.md).

### Apps: lifecycle fixes, helper re-verification, updates with rollback, and fleet Store status (#805–#807, #845, #892–#896, 2026-12-10)

Moved to [Apps: lifecycle fixes, helper re-verification, updates with rollback, and fleet Store status (#805–#807, #845, #892–#896, 2026-12-10)](decisions/ecosystem/apps/0805-apps-lifecycle-fixes-helper-re-verification-updates-with.md).

### Configurable step-up confirmation window and role-based 2FA policy (#702)

Moved to [Configurable step-up confirmation window and role-based 2FA policy (#702)](decisions/security/authentication/0702-configurable-step-up-confirmation-window-role-based-2fa.md).

### Agent secured mode: internal encryption and integrity protection (#975, design)

Moved to [Agent secured mode: internal encryption and integrity protection (#975, design)](decisions/security/pki/0975-agent-secured-mode-internal-encryption-integrity-protection.md).

### Agent LAN auto-discovery and hub planned-update notice (#976, design)

Moved to [Agent LAN auto-discovery and hub planned-update notice (#976, design)](decisions/redundancy/discovery/0976-agent-lan-auto-discovery-hub-planned-update-notice.md).

### Guided hub migration: address/IP migration and primary-to-backup switch (#977, design)

Moved to [Guided hub migration: address/IP migration and primary-to-backup switch (#977, design)](decisions/redundancy/migration/0977-guided-hub-migration-address-ip-migration-primary-backup.md).

### Principles above decisions (#980, 2026-12-13 and 2026-12-14)

Moved to [Principles above decisions (#980, 2026-12-13 and 2026-12-14)](decisions/project/governance/0980-principles-above-decisions.md).
