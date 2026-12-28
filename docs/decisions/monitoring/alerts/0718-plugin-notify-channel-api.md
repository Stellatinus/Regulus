# Channel providers: notify.channel@1 plugin API (#718, #1232)

- **Status:** decided
- **Issues:** #718, #1232
- **Date:** 2026-12-28
- **Principles:** ECO-8, ECO-2, SEC-6, SEC-11, UPD-1, UPD-6

## Decision

1. **Plugin capability and manifest (`notify.channel@1`).** A plugin that provides a notification channel kind declares `provides: ["notify.channel@1"]` and a `notify_channel` block (`kind`, `fields` with `name`, `type`, `secret`, `required`, `label`) in `plugin.yaml` (`internal/plugin/manifest.go`).
2. **Delivery contract (`PluginNotifyChannelService`).** The plugin serves `PluginNotifyChannelService.Deliver` on its Unix socket (`REGULUS_PLUGIN_SOCKET`). The hub's `Dispatcher` keeps all queueing, retries, rate limits, and audit events, and seals channel secrets under `secret.key` (`SEC-6`), passing rendered text plus decrypted settings/secrets only at delivery time.
3. **No plugin UI code in Settings (`SEC-11`).** The dashboard draws the channel form from the manifest's `notify_channel.fields` schema.
4. **Core `ntfy` removal and upgrade path (#1232).** Built-in `ntfy` is removed from `internal/notify` and the core channels API (`ECO-8`). Existing `kind = 'ntfy'` rows in `notify_channels` are preserved and migrated on read (`UPD-1`, `UPD-6`) into `PluginSettings` / `PluginSecrets` (`topic`, `token`) with `RequiresPlugin = "ntfy"` so they work seamlessly once the `ntfy` plugin is installed and are never silently dropped.
5. **No installation used `ntfy` when the built-in kind was removed.** The maintainer confirmed it on 2026-12-28 and accepted that the update does not install the plugin. This holds for this removal only: later changes must not assume that nobody uses a feature (`UPD-1`, `UPD-6`).
