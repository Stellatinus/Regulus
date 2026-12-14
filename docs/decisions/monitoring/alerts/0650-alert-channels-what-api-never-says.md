# Alert channels: what the API never says (#650)

- **Status:** decided
- **Issues:** #650
- **Date:** 2026-12-01 (first in git history)
- **Principles:** to be filled in by #1000
- **Moved from:** `docs/decisions.md`, "Alert channels: what the API never says (#650)" (#990)

The channels API (`internal/hub/alerts_channels.go`) treats a channel as something that decides where information about the servers goes: `alerts.manage` for the list as well as for changes, step-up for every change and for the test, and tokens never pass it. Secrets go in and never out (`*_set` flags; a generated webhook secret once). **A failed test returns a code and nothing of the reason**: the delivery's error can carry a host, a path or the URL that holds the token, and a person with a stolen session could use the reason to probe the network, so even the log line holds only the channel's name and kind. The test is limited to one every ten seconds for the hub as a whole, because it is an outbound connection to a host the caller names. The audit event is one (`alert_channel_changed`) whose `code` says the action, so the dashboard translates each in both languages without the action word being English; it names the *fields* changed, never a value.
