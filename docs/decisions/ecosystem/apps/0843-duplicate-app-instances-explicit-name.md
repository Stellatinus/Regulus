# Duplicate app instances require an explicit instance name (#843)

- **Status:** decided
- **Issues:** #843
- **Date:** 2026-12-28
- **Principles:** ECO-3, ECO-5, UPD-5, UPD-6, ENG-5, UX-2

## Decision

Installing a second instance of the same software (whether a custom app alongside a Store app, two custom apps, or two Store installs) is **allowed only with an explicit, distinct instance name** (for example `radarr` and `radarr-kids`).

1. **Recognition and refusal on collision.** An installed app is keyed by its instance id (`<id>`), which determines the Compose project name (`regulus-<id>`), directory (`/var/lib/regulus-apps/<id>/`), named volumes, and secrets. When an install targets a node that already has an app with the same id, the install is refused (`apps_already_installed`) and the dialog explains the collision and asks for a distinct instance name. When a different instance id uses the same image repository as an existing app, it is allowed as a separate instance.
2. **Full isolation per instance.** Each instance has its own Compose project name (`regulus-<id>`), `/var/lib/regulus-apps/<id>/` directory, named volumes, `secrets.json`, published host ports (collisions refused at validation, #745), backup entry, and update policy.
3. **Updates and backups.** Catalog and automatic updates match each Store-installed instance independently by its instance id and recorded catalog `source`/`app_id`; custom instances are never touched by catalog updates. Backups are taken and restored per instance id.
4. **Existing installations.** Pre-existing pairs on a node are left untouched (`UPD-6`) and continue to be listed and managed by their `/var/lib/regulus-apps/<id>/` directory.
