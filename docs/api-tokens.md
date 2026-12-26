# API tokens

An **API token** lets a script, a cron job or another program use the hub's HTTP API without signing in as a person. It belongs to a user and can do at most what that user can do **now**. It can never replace the password for the actions that ask for it again (step-up), such as making another token, changing accounts or starting an update.

Make one in **Settings → Account and security → API tokens**. The secret is shown once. This guide shows how to use it. For the routes themselves, see the [HTTP API](http-api.md) and the OpenAPI file served at `/api/openapi.yaml`.

## Make one

1. Open **Settings → Account and security → API tokens** and choose **Make a token**.
2. Give it a name you will recognize later (`nightly-backup`, `grafana-reader`) and only the permissions the program needs. The read-only ones are ticked by default.
3. Choose how long it may live (90 days by default). Only a token manager (`tokens.manage`) may make one that never expires.
4. Copy the secret at once: the hub stores only its hash and can never show it again.

A user needs `tokens.create` to make and manage their own tokens. `tokens.manage` (an administrator by default) also lists and revokes everybody's tokens. A token can never hold `users.manage`, `roles.manage` or `tokens.manage`.

## Use it

Send the secret in the `Authorization` header, never in the URL:

```sh
export HUB=https://hub.example.com
export TOKEN=rgt_…
curl -fsS -H "Authorization: Bearer $TOKEN" "$HUB/api/agents"
```

In a script, keep the secret out of the file and out of the process list. Here it is read from the environment, which must be protected:

```sh
#!/bin/sh
set -eu
: "${HUB:?}" ; : "${TOKEN:?}"
curl -fsS -H "Authorization: Bearer $TOKEN" "$HUB/api/agents" |
  jq -r '.[] | [.id, .status, .version] | @tsv'
```

A cron job that acknowledges the open alerts (it needs `alerts.acknowledge`):

```cron
*/10 * * * * regulus  . /etc/regulus-token.env; \
  curl -fsS -X POST -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"note":"acknowledged by the nightly job"}' "$HUB/api/alerts/42/acknowledge"
```

A request that changes something must be JSON, as it is for a browser. The origin rule of `POST` does not apply to a token, because a browser never adds a bearer header by itself. A cookie on the same request is ignored: the token is the only identity.

Python with `requests`:

```python
import os
import requests

hub, token = os.environ["HUB"], os.environ["TOKEN"]
for agent in requests.get(f"{hub}/api/agents", headers={"Authorization": f"Bearer {token}"}, timeout=30).json():
    print(agent["id"], agent["status"])

for alert in requests.get(f"{hub}/api/alerts", headers={"Authorization": f"Bearer {token}"}, timeout=30).json():
    print(alert["name"], alert["state"])
```

A failed call raises `requests.HTTPError` with the status; read the JSON body for the hub's `code` (see *Refusals and limits* below).

## What it may do

The permissions are chosen when the token is made, from the ones its owner holds. At every request the hub uses the **intersection** of the token's list and the owner's permissions at that moment: a role taken away narrows or ends the token at once, and a disabled owner's tokens answer `401`.

| Route (examples) | Permission a token may hold |
|---|---|
| `GET /api/agents`, `GET /api/agents/{id}/metrics`, `GET /api/agents/{id}/history` | `servers.read` |
| `GET /api/disks`, the inventory of the servers | `inventory.read` |
| `GET /api/alerts` | `alerts.read` |
| `GET /api/plugins` | `plugins.manage` (it was `servers.read`, [#1266](https://github.com/Stellatinus/Regulus/issues/1266); the same permission also lets a token pin and unpin a plugin version) |
| `POST /api/alerts/{id}/acknowledge` | `alerts.acknowledge` |
| `GET /api/audit` | `audit.read` |
| `GET /api/updates` | `core.update` |
| `PATCH /api/agents/{id}` (rename a server) | `servers.manage` |
| `POST /api/backup` | refused: step-up |
| `POST /api/tokens`, `GET /api/tokens` | refused: no token holds `tokens.create` or `tokens.manage` |
| `/api/account/*`, `/api/auth/me`, `/api/stream` | refused: for a browser session only |

The complete list is in `internal/hub/openapi.yaml` (also served at `/api/openapi.yaml`): each route states its permission, and `security` shows whether a bearer token is accepted.

## Refusals and limits

- A wrong, revoked or expired token, or one whose owner is disabled, answers `401` with `WWW-Authenticate: Bearer error="invalid_token"`. It counts as one failed attempt on the caller's address, like a wrong password.
- A token that is valid but lacks the permission answers `403`.
- A route that needs step-up answers `403` with `code: step_up_not_available_to_tokens`, even when the owner confirmed the password a moment before. Use a browser session for those actions.
- A token has its own rate limit: 20 requests a second with a burst of 100 by default, then `429` with `Retry-After`.
- The two-factor policy of the owner applies: an owner who must set up two-factor first gets `403` until they do.

## Rename, note and rotate

A token can be renamed and given a note (up to 200 characters) at any time:
`PATCH /api/tokens/{id}` with `{name, note}`. The change is audited
(`api_token_changed`, with the fields that changed).

**Rotate** makes a new token with the same name, note, permissions and life,
shows its secret once, and lets the old one live for a grace period (24 hours
by default, at most 7 days) before it ends:
`POST /api/tokens/{id}/rotate` with `{grace_hours}`. The old token's expiry is
moved to the end of the grace period (never past its original expiry), and the
audit log records `api_token_rotated` with both prefixes. Use rotation to
replace a token that is about to expire without a gap.

**Revoke all of an account's tokens** in one call:
`POST /api/users/{username}/tokens/revoke` (needs `tokens.manage`).

## Activity of one token

Each row links to **Recent activity** filtered by the token's prefix, so the
entries `api_token_created`, `api_token_used`, `api_token_revoked`,
`api_token_rotated` and `api_token_changed` of that token are one click away.
The audit entry of a use carries the method and the path.

## Expiry

The list shows an "expires in N days" badge while a token is within 14 days of
its end. An alert before expiry (`token_expiring`) is not implemented yet.

## Good practice

- One token per program, named after it, with the smallest permissions and the shortest life that works.
- Keep the secret in an environment file owned by the service user (mode `600`), a secret manager, or the systemd unit's `EnvironmentFile=`, never in a repository, a command line or a URL.
- Rotate by making a new token, moving the program to it, then revoking the old one from the list.
- Revoke a token as soon as the program or the person no longer needs it; revocation takes effect on the next request.
- The list shows the last use (at most once a minute) and the address it came from, which helps to spot a forgotten job or a leaked secret.

## Audit

Making, using (for requests that change something), failing and revoking a token writes audit events: `api_token_created`, `api_token_used`, `api_token_auth_failed`, `api_token_expired` and `api_token_revoked`. They never contain the secret.

## `GET /metrics` is not a token

`GET /metrics` looks like an API route but is a separate, public path for Prometheus (not under `/api/`, no login). It has its own bearer token, configured as `prometheus.token` / `REGULUS_PROMETHEUS_TOKEN`, and it serves only the figures, not the dashboard or the rest of the API. An API token is not accepted there, and the Prometheus token is not accepted on `/api/`. See [Metrics for Prometheus](metrics.md).

## What was checked

The page reflects the routes and permissions in `internal/auth/apitoken.go`, `internal/hub/api.go` and the dashboard's `ApiTokens.tsx`, and the strings in the interface. The examples were **not** run against a real hub in this change; a token against a real hub behind a proxy is still the open `[Test]` of [#388](https://github.com/Stellatinus/Regulus/issues/388).
