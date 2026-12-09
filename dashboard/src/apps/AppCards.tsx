import { type AppsApp } from "../api";
import { useT, type MessageKey } from "../i18n";
import { Button, Card, DialogActions, StatusBadge } from "../components";
import { loadAutomatedMeta, type AutomatedMeta } from "../automatedApps";
import { portText } from "../AppsShared";

// The installed apps as a grid of cards, one per app (#794), like the rest of
// the Installed view: the name, its state, its ports and what can be done.
export function AppCards({ apps, disabled, onControl, onRemove, node, onRequest }: { apps: AppsApp[]; disabled: boolean; onControl: (a: AppsApp, action: "start" | "stop" | "restart") => void; onRemove: (a: AppsApp) => void; node: string; onRequest: (m: AutomatedMeta) => void }) {
  const t = useT();
  return (
    <div className="apps-grid">
      {apps.map((a) => {
        const name = a.title || a.id;
        const label = (action: "start" | "stop" | "restart" | "remove") => t("apps.action.of", { action: t(`apps.action.${action}` as MessageKey), name });
        const meta = loadAutomatedMeta(node, a.id);
        const sev = a.status === "running" ? "connected" : a.status === "stopped" ? "stale" : "offline";
        const ports = a.ports ?? [];
        return (
          <Card
            key={a.id}
            as="section"
            headingId={`app-${a.id}`}
            title={
              <>
                {name}
                {a.custom && <span className="seg-count"> {meta ? t("apps.automated.chip") : t("apps.custom.chip")}</span>}
              </>
            }
          >
            <StatusBadge variant="pill" state={sev} dot={false}>
              {t(`apps.state.${a.status}` as MessageKey)}
            </StatusBadge>
            {ports.length > 0 && (
              <div className="mono muted">
                {ports.map((p) => (
                  <div key={`${p.service}${portText(p)}`}>{portText(p)}</div>
                ))}
              </div>
            )}
            <DialogActions>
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
    </div>
  );
}
