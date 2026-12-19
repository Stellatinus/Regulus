# Apps: a first-run step an app can declare (#761)

- **Status:** decided
- **Issues:** #761, #288, #733
- **Date:** 2026-12-19
- **Principles:** ECO-1, ECO-4, SEC-4, ARCH-3, UX-2

Some apps start locked down by default (for example `ntfy` with `auth-default-access: deny-all`) and require a one-time setup command inside the container (such as `ntfy user add` or `ntfy token add`) before anyone can log in.

## Decision (Option A)

1. **Allow-listed command declared by the app:** `x-regulus` may declare a fixed first-run command (explicit argv, never a shell string and never arbitrary `docker exec` for the administrator). Regulus validates it at manifest parse time (`ECO-4`, `ARCH-3`).
2. **Runs once after the first healthy start:** the container manager executes the command once inside the app's container after its first healthy start.
3. **Secrets and one-time result:** any secret inputs come from `{{ secret.<name> }}` (generated or typed) and are never logged (`SEC-4`). Any generated credential or token returned by the step is shown **once** to the administrator in the dashboard (like ntfy channel tokens in `docs/notifications.md`).
4. **Audit, failure, re-run, and move:** every run produces an audit entry (`app_first_run` / `app_first_run_failed`). On failure, the app remains installed and the dashboard surfaces the error with an explicit re-run action. Moving an app to another node (#733) carries its volumes, so the first-run step does not re-run automatically.

## Alternative rejected

- **App-specific secret hashing/token generators in Regulus core** (for example computing bcrypt hashes or `tk_` tokens in Go): rejected because Regulus core must stay app-agnostic (`ECO-1`) rather than embedding per-app credential formats.

Full design: [`docs/apps.md`](../../../apps.md#first-run-step-761-design).
