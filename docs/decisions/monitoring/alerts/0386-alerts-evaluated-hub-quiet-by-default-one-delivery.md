# Alerts: evaluated on the hub, quiet by default, one delivery package (#386)

- **Status:** decided
- **Issues:** #386
- **Date:** 2026-11-28 (first in git history)
- **Principles:** to be filled in by #1000
- **Moved from:** `docs/decisions.md`, "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **Alerts: evaluated on the hub, quiet by default, one delivery package (#386).** Rules read data the hub already has (presence, the last report, the metrics history, certificate dates, rollout state, the active-hub lock); nothing new runs on the servers. Defaults fire only after a duration (an offline agent after 5 minutes, a disk at 90% for 10 minutes), CPU and memory are off until an administrator sets a threshold, and a server that is offline raises that one alert and no others. One message per change of state, with a recovery time against flapping and an optional reminder. Email and webhooks live in one package that #112 and #157 reuse, and a channel lists which kinds of event it takes. The SMTP password and webhook secrets are stored encrypted with `secret.key`, never in `config.yaml`. A hub that is down raises nothing: that is #112, and the advice for a single hub is an external check of `/healthz`. Full design in `docs/alerts.md`.
