import { type AppsApp } from "../api";
import { useT, type MessageKey } from "../i18n";
import { Button, DialogActions, StatusBadge, Table } from "../components";
import { loadAutomatedMeta, type AutomatedMeta } from "../automatedApps";
import { portText } from "../AppsShared";

export function AppsTable({ apps, disabled, onControl, onRemove, node, onRequest }: { apps: AppsApp[]; disabled: boolean; onControl: (a: AppsApp, action: "start" | "stop" | "restart") => void; onRemove: (a: AppsApp) => void; node: string; onRequest: (m: AutomatedMeta) => void }) {
  const t = useT();
  return (
    <Table
      rows={apps}
      rowKey={(a) => a.id}
      columns={[
        {
          key: "app",
          header: t("apps.column.app"),
          className: "mono",
          render: (a) => (
            <>
              {a.title || a.id}
              {a.custom && <span className="seg-count"> {loadAutomatedMeta(node, a.id) ? t("apps.automated.chip") : t("apps.custom.chip")}</span>}
            </>
          ),
        },
        {
          key: "state",
          header: t("apps.column.state"),
          render: (a) => {
            const sev = a.status === "running" ? "connected" : a.status === "stopped" ? "stale" : "offline";
            return (
              <StatusBadge variant="pill" state={sev} dot={false}>
                {t(`apps.state.${a.status}` as MessageKey)}
              </StatusBadge>
            );
          },
        },
        {
          key: "ports",
          header: t("apps.column.ports"),
          className: "mono",
          render: (a) => ((a.ports ?? []).length === 0 ? "–" : (a.ports ?? []).map((p) => <div key={`${p.service}${portText(p)}`}>{portText(p)}</div>)),
        },
        {
          key: "actions",
          header: t("apps.column.actions"),
          render: (a) => {
            const name = a.title || a.id;
            const label = (action: "start" | "stop" | "restart" | "remove") => t("apps.action.of", { action: t(`apps.action.${action}` as MessageKey), name });
            const meta = loadAutomatedMeta(node, a.id);
            return (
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
            );
          },
        },
      ]}
    />
  );
}
