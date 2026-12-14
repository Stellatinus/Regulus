# Alerts: the evaluator is a package of its own, and recovery is counted from the first clean evaluation (#404)

- **Status:** decided
- **Issues:** #404
- **Date:** 2026-11-28 (first in git history)
- **Principles:** UPD-6, ARCH-6
- **Moved from:** `docs/decisions.md`, "Alerts: the evaluator is a package of its own, and recovery is counted from the first clean evaluation (#404)" (#990)

The design of [#386](0386-alerts-evaluated-hub-quiet-by-default-one-delivery.md) (docs/alerts.md) is implemented up to the evaluator. Choices beyond it:

- **`internal/alerts` reads nothing.** The hub hands it a `Snapshot` and it returns changes to a `Notifier`; that keeps the state machine testable on a fake clock and lets delivery (`internal/notify`), the API and the Alerts page be built on `Engine` without touching the rules.
- **Pending state is in memory, alerts are in the table.** How long a condition has held is not stored: after a restart a condition waits its duration again, which can only delay an alert, never repeat one. What is open is in the database and is not announced again.
- **Recovery starts at the first evaluation that finds the condition false**, and is at least a minute. An evaluation that does not look at a subject (its server is not reporting) neither counts for nor against it.
- **Rules are rows, defaults are written once.** An administrator's setting survives an upgrade (UPD-6); the cost is that a changed default does not reach existing installations.
- **A raise on an acknowledged alert is silent.** The design says an acknowledged alert sends nothing more until it resolves; a person who wants the news of a worse state can read the list. Revisit if it proves wrong.
- **Not done here**: delivery, the API, the permissions `alerts.*`, the audit events, the Alerts page, `[Test]`. Delivery, the API, the permissions and the audit events were built later (#414, #415, #650); what is still missing for the whole design is listed in the #386 file.
