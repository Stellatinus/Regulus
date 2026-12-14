# API tokens explain themselves, and have a guide (#776, #778, 2026-12-10)

- **Status:** decided
- **Issues:** #776, #778
- **Date:** 2026-12-10
- **Principles:** to be filled in by #998
- **Moved from:** `docs/decisions.md`, "API tokens explain themselves, and have a guide (#776, #778, 2026-12-10)" (#990)

- **The card starts from the use, not the form.** The page opens with what a token is for (a script, a cron job, a monitoring system), the rule that it never replaces the password for the sensitive actions, and a link to the API reference. A user with no tokens gets an empty state and a **+ Make a token** button, and the form is a dialog instead of an always-open form, so the page is readable before the first token exists.
- **The secret comes with a line that works here.** The box shows the token, a copy button and `curl -H "Authorization: Bearer …" <this hub>/api/agents` built from `window.location.origin`, not a made-up host. The address is the one the browser reached, which behind a reverse proxy is the public one; nothing is stored.
- **Creation time and state.** The list gained a *Created* column and a state badge (active, expired, revoked) computed from `expires_at` and `revoked_at`; the hub already kept both, so no migration was needed. Only an active token offers Revoke.
- **The guide is a separate page.** `docs/api-tokens.md` has the steps, the `curl`, shell, cron and Python examples, the permission table, the refusals (`401`, `403`, `step_up_not_available_to_tokens`, `429`), the good practices and the audit events, linked from the documentation index, the HTTP API page and the glossary. The examples were not run against a real hub in this change; the open `[Test]` of #388 is still the proof of a token against a real hub behind a proxy.
