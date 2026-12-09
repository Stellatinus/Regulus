import { type AppsRuntime } from "../api";
import { useT } from "../i18n";
import { Button, Dialog, DialogActions } from "../components";

export function RuntimeCard({ rt, disabled, busy, onInstall, onRefresh }: { rt: AppsRuntime; disabled: boolean; busy: string | null; onInstall: () => void; onRefresh: () => void }) {
  const t = useT();
  let tone: "ok" | "warn" = "warn";
  let text: string;
  const v = rt.version ?? "?";
  const c = rt.compose_version ?? "?";
  if (rt.ready) {
    tone = "ok";
    text = t("apps.runtime.ready", { version: v, compose: c });
  } else if (!rt.installed) {
    text = rt.podman ? t("apps.runtime.podman") : t("apps.runtime.missingDocker");
  } else if (!rt.compose) {
    text = t("apps.runtime.missingCompose", { version: v });
  } else if (!rt.checked) {
    text = t("apps.runtime.notChecked", { version: v, compose: c });
  } else {
    text = t("apps.runtime.daemonDown", { version: v });
  }
  const canInstall = !rt.installed || !rt.compose;
  return (
    <div className={`apps-runtime ${tone}`} role="group" aria-label={t("apps.runtime.title")}>
      <span className="ws-section-title">{t("apps.runtime.title")}</span>
      <p>{text}</p>
      {canInstall && !rt.install.supported && <p className="muted">{t("apps.runtime.unsupported", { distro: rt.install.distro || "?" })}</p>}
      <DialogActions>
        {canInstall && rt.install.supported && (
          <Button variant="primary" disabled={disabled} aria-busy={busy === "runtime"} onClick={onInstall}>
            {rt.installed ? t("apps.runtime.installCompose") : t("apps.runtime.install")}
          </Button>
        )}
        <Button disabled={disabled} aria-busy={busy === "refresh"} onClick={onRefresh}>
          {t("apps.refresh")}
        </Button>
      </DialogActions>
    </div>
  );
}

export function RuntimeConfirm({ rt, onClose, onYes }: { rt: AppsRuntime; onClose: () => void; onYes: () => void }) {
  const t = useT();
  return (
    <Dialog
      title={t("apps.runtime.confirmTitle")}
      description={t("apps.runtime.confirmBody", { distro: rt.install.distro || "?", manager: rt.install.manager || "?" })}
      onClose={onClose}
      submitVariant="primary"
      submitLabel={t("apps.runtime.confirmYes")}
      onConfirm={onYes}
      cancelLabel={t("apps.custom.cancel")}
    >
      <ul className="mono">
        {!rt.installed && (rt.install.packages ?? []).map((p) => <li key={p}>{p}</li>)}
        {!rt.compose && <li>{t("apps.runtime.confirmCompose", { packages: (rt.install.compose_packages ?? []).join(", ") })}</li>}
      </ul>
    </Dialog>
  );
}
