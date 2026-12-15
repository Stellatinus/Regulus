# Metrics for Prometheus (#389)

- **Status:** decided
- **Issues:** #389
- **Date:** 2026-11-28 (first in git history)
- **Principles:** SEC-1, SEC-6, ENG-6, ENG-7, ENG-1
- **Moved from:** `docs/decisions.md`, "Metrics for Prometheus (#389)" (#990)

`GET /metrics` serves the hub's figures and the latest figures of each connected server in the Prometheus text format ([Metrics for Prometheus](../../../metrics.md)). Choices:

- **Hand-written, no library.** The text format is a `# HELP` and `# TYPE` line per metric and one `name{labels} value` line per sample; `internal/hub/prometheus.go` writes it in about 60 lines and a test checks every line against the grammar. The official client library would add a dependency tree and a registry for a few dozen figures that the hub already holds in memory; it is worth reconsidering if histograms are ever needed.
- **Off by default, a separate bearer token.** The endpoint is outside `/api/` and outside the session login, because a scraper cannot sign in. It is served only with `prometheus.enabled` and a token of at least 32 characters in `REGULUS_PROMETHEUS_TOKEN` (the environment only, like the database password: never in the file, masked by `regulus config`, the hub refuses to start without it). The token is compared in constant time (on SHA-256 hashes, so its length does not leak) and a refusal sends nothing but `401`. A scoped API token would be better than one shared secret; API tokens were later built in [#388](../../security/api-tokens/0388-api-tokens-bearer-hashed-subset-owner-never-step.md) and [#406](../../security/api-tokens/0406-api-tokens-bearer-branch-permission-intersection-what-token.md), and whether a scoped token replaces `prometheus.token` is #394. The listener is loopback by default, so the port is not open to a network unless the administrator opens it.
- **Labels: `id` and `server`.** `id` never changes, `server` is the display name for people. Disks add `mount` and `filesystem`, networks `interface`. A rename of a server makes a new series with the same `id`; queries that must survive a rename match on `id`.
- **Cardinality is bounded in the hub:** at most 32 filesystems and 16 interfaces per server, the first ones of the report, and `regulus_server_series_cut` shows when some were left out. Without a bound one server with hundreds of container mounts would decide the size of the monitoring system.
- **Counters are per process**, so they restart at 0 with the hub; database latency is the last measured value (the 15-second ping and the once-a-minute presence write), not a histogram: a scrape every 15 to 60 seconds sees a sample of it, not all of it.
- **Not verified:** a scrape by a real Prometheus. The format is checked by a grammar test, not by `promtool check metrics` (the `[Test]` issue is #394, which also asks whether a scoped token should replace the shared one).
