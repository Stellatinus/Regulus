import { type AppsApp } from "../api";
import { useT, type MessageKey } from "../i18n";
import { Button, Card, CardGrid, DialogActions, Hint, SettingRow, StatusBadge, Switch, Text } from "../components";
import { loadAutomatedMeta, type AutomatedMeta } from "../automatedApps";
import { portText } from "../AppsShared";

// appWebTarget computes the reachable browser URL for an app that declares
// x-regulus.publish, or the reason the Open button stays disabled (#893).
export function appWebTarget(app: AppsApp, node: string, address?: string): { url?: string; disabledReason?: MessageKey } {
  if (!app.publish) return {};
  const ports = app.ports ?? [];
  const pubPort = String(app.publish.port);
  const match = ports.find((p) => p.container === pubPort && p.host && p.host !== "0");
  if (!match || !match.host) {
    return { disabledReason: "apps.open.noPort" };
  }
  const bind = match.bind_address?.trim();
  const isRemote = node !== "" && node !== "local";
  let host = isRemote ? (address ?? "").trim() : window.location.hostname;
  if ((bind === "127.0.0.1" || bind === "::1" || bind === "localhost") && (isRemote || (host !== "127.0.0.1" && host !== "localhost" && host !== "::1"))) {
    return { disabledReason: "apps.open.localOnly" };
  }
  if (app.status !== "running") {
    return { disabledReason: "apps.open.notRunning" };
  }
  if (!host) {
    return { disabledReason: "apps.open.noAddress" };
  }
  if (host.includes(":") && !host.startsWith("[")) {
    host = `[${host}]`;
  }
  return { url: `http://${host}:${match.host}${app.publish.path ?? ""}` };
}

// The installed apps as a grid of cards, one per app (#794), like the rest of
// the Installed view: the name, its state, its ports and what can be done.
export function AppCards({
  apps,
  disabled,
  onControl,
  onRemove,
  node,
  address,
  onRequest,
  onUpdate,
  onReinstall,
  onToggleUpdateConfirm,
}: {
  apps: AppsApp[];
  disabled: boolean;
  onControl: (a: AppsApp, action: "start" | "stop" | "restart") => void;
  onRemove: (a: AppsApp) => void;
  node: string;
  address?: string;
  onRequest: (m: AutomatedMeta) => void;
  onUpdate?: (a: AppsApp) => void;
  onReinstall?: (a: AppsApp) => void;
  onToggleUpdateConfirm?: (a: AppsApp, confirm: boolean) => void;
}) {
  const t = useT();
  return (
    <CardGrid>
      {apps.map((a) => {
        const name = a.title || a.id;
        const label = (action: "start" | "stop" | "restart" | "remove" | "open" | "update" | "reinstall") => t("apps.action.of", { action: t(`apps.action.${action}` as MessageKey), name });
        const meta = loadAutomatedMeta(node, a.id);
        const sev = a.status === "running" ? "connected" : a.status === "stopped" ? "stale" : "offline";
        const ports = a.ports ?? [];
        const web = appWebTarget(a, node, address);
        return (
          <Card
            key={a.id}
            as="section"
            headingId={`app-${a.id}`}
            title={
              <>
                {name}
                {a.custom && <span className="seg-count"> {meta ? t("apps.automated.chip") : t("apps.custom.chip")}</span>}
                {a.update_available && <span className="seg-count"> {t("apps.update.available", { version: a.update_available })}</span>}
              </>
            }
          >
            <StatusBadge variant="pill" state={sev} dot={false}>
              {t(`apps.state.${a.status}` as MessageKey)}
            </StatusBadge>
            {a.update_available && a.update_confirm && <Hint>{t("apps.update.confirmNeeded")}</Hint>}
            {!a.update_available && a.update_digest_notice && <Hint>{t("apps.update.digestNotice", { version: a.version ?? "" })}</Hint>}
            {!a.custom && a.reinstall_needed && (
              <Hint>{t(a.reinstall_available !== false ? "apps.reinstall.needed" : "apps.reinstall.manualNeeded")}</Hint>
            )}
            {ports.length > 0 && (
              <Text as="div" tone="muted" mono>
                {ports.map((p) => (
                  <div key={`${p.service}${portText(p)}`}>{portText(p)}</div>
                ))}
              </Text>
            )}
            {!a.custom && onToggleUpdateConfirm && (
              <SettingRow
                id={`app-confirm-${a.id}`}
                label={t("apps.update.confirmLabel")}
                hint={t(a.update_confirm_source === "override" ? "apps.update.confirmHintOverride" : "apps.update.confirmHintCatalog")}
              >
                <Switch
                  id={`app-confirm-${a.id}`}
                  checked={!!a.update_confirm}
                  disabled={disabled}
                  label={t("apps.update.confirmOf", { name })}
                  onChange={(next) => onToggleUpdateConfirm(a, next)}
                />
              </SettingRow>
            )}
            <DialogActions>
              {a.publish && (
                <Button
                  className="install-btn"
                  disabled={disabled || !web.url}
                  title={web.disabledReason ? t(web.disabledReason) : undefined}
                  aria-label={label("open")}
                  onClick={() => web.url && window.open(web.url, "_blank", "noopener,noreferrer")}
                >
                  {t("apps.action.open")}
                </Button>
              )}
              {a.update_available && onUpdate && (
                <Button className="install-btn" disabled={disabled} aria-label={label("update")} onClick={() => onUpdate(a)}>
                  {t("apps.action.update")}
                </Button>
              )}
              {!a.custom && a.reinstall_needed && a.reinstall_available !== false && onReinstall && (
                <Button className="install-btn" disabled={disabled} aria-label={label("reinstall")} onClick={() => onReinstall(a)}>
                  {t("apps.action.reinstall")}
                </Button>
              )}
              {a.status !== "running" && (
                <Button className="install-btn" disabled={disabled} aria-label={label("start")} onClick={() => onControl(a, "start")}>
                  {t("apps.action.start")}
                </Button>
              )}
              {a.status !== "stopped" && a.status !== "missing" && (
                <Button className="install-btn" disabled={disabled} aria-label={label("stop")} onClick={() => onControl(a, "stop")}>
                  {t("apps.action.stop")}
                </Button>
              )}
              {a.status !== "stopped" && a.status !== "missing" && (
                <Button className="install-btn" disabled={disabled} aria-label={label("restart")} onClick={() => onControl(a, "restart")}>
                  {t("apps.action.restart")}
                </Button>
              )}
              {meta && (
                <Button className="install-btn" aria-label={t("apps.store.request.of", { name })} onClick={() => onRequest(meta)}>
                  {t("apps.store.request")}
                </Button>
              )}
              <Button className="install-btn danger-ghost" disabled={disabled} aria-label={label("remove")} onClick={() => onRemove(a)}>
                {t("apps.action.remove")}
              </Button>
            </DialogActions>
          </Card>
        );
      })}
    </CardGrid>
  );
}
