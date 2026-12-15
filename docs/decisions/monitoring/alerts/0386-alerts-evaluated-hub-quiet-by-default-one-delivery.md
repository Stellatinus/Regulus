# Alerts: evaluated on the hub, quiet by default, one delivery package (#386)

- **Status:** partly done
- **Issues:** #386
- **Date:** 2026-11-28 (first in git history)
- **Principles:** SEC-6, ARCH-6
- **Moved from:** `docs/decisions.md`, a bullet under "GUI translations: dashboard mechanism (#125, proposal in progress)" (#990)

- **Alerts: evaluated on the hub, quiet by default, one delivery package (#386).** Rules read data the hub already has (presence, the last report, the metrics history, certificate dates, rollout state, the active-hub lock); nothing new runs on the servers. Defaults fire only after a duration (an offline agent after 5 minutes, a disk at 90% for 10 minutes), CPU and memory are off until an administrator sets a threshold, and a server that is offline raises that one alert and no others. One message per change of state, with a recovery time against flapping and an optional reminder. Email and webhooks live in one package that #112 and #157 reuse, and a channel lists which kinds of event it takes. Applies SEC-6 to the SMTP password and the webhook secrets. A hub that is down raises nothing: that is #112, and the advice for a single hub is an external check of `/healthz`. Full design in [alerts.md](../../../alerts.md).

**Built:** the evaluator ([Alerts: the evaluator is a package of its own](0404-alerts-evaluator-package-own-recovery-counted-from-first.md), #404), delivery by email and webhooks (#414), the API, permissions and audit events (#415), the channels API (#650) and the ntfy channel with *Settings, Notifications* (#724 to #727). **Not built:** the Alerts page (there is none in `dashboard/src/`) and the forms for email and webhook channels. The choices made while building the evaluator are in the #404 file, not here.
