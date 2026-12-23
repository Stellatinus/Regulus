import { type AppsRuntime, type AppsRuntimeOp } from "../api";
import { useT, type MessageKey } from "../i18n";
import { Button, Dialog, DialogActions, Text, Notice } from "../components";

// `op` is an install of the runtime that the hub keeps for the machine (#796):
// while it runs the card says so and offers nothing; when it failed it says why.
// "Ready" is only said for `rt.ready`, which the hub sets after the helper asked
// the Docker service; between the install and that answer the card says so.
export function RuntimeCard({ rt, op, opFailedText, disabled, busy, onInstall, onRefresh }: { rt: AppsRuntime; op?: AppsRuntimeOp; opFailedText?: string; disabled: boolean; busy: string | null; onInstall: () => void; onRefresh: () => void }) {
  const t = useT();
  let tone: "ok" | "warn" = "warn";
  let text: string;
  const v = rt.version ?? "?";
  const c = rt.compose_version ?? "?";
  const installing = op?.state === "running";
  if (installing) {
    text = t("apps.runtime.installing");
  } else if (rt.ready) {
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
  const canInstall = (!rt.installed || !rt.compose) && !installing;
  return (
    <div className={`apps-runtime ${tone}`} role="group" aria-label={t("apps.runtime.title")} aria-busy={installing || undefined}>
      <span className="ws-section-title">{t("apps.runtime.title")}</span>
      <p>{text}</p>
      {installing && <Text as="p" tone="muted" role="status">{t(`apps.runtime.step.${op?.step === "waiting_for_helper" ? "waiting_for_helper" : "working"}` as MessageKey)}</Text>}
      {op?.state === "failed" && !installing && <Notice kind="error" box as="p" role="alert">{t("apps.runtime.opFailed", { text: opFailedText ?? op.message ?? "" })}</Notice>}
      {op?.state === "done" && !rt.ready && rt.installed && rt.compose && !rt.checked && <Text as="p" tone="muted">{t("apps.runtime.opDone")}</Text>}
      {canInstall && !rt.install.supported && <Text as="p" tone="muted">{t("apps.runtime.unsupported", { distro: rt.install.distro || "?" })}</Text>}
      <DialogActions>
        {canInstall && rt.install.supported && (
          <Button variant="primary" disabled={disabled} aria-busy={busy === "runtime"} onClick={onInstall}>
            {rt.installed ? t("apps.runtime.installCompose") : t("apps.runtime.install")}
          </Button>
        )}
        <Button disabled={disabled || installing} aria-busy={busy === "refresh"} onClick={onRefresh}>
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
      <Text as="ul" mono>
        {!rt.installed && (rt.install.packages ?? []).map((p) => <li key={p}>{p}</li>)}
        {!rt.compose && <li>{t("apps.runtime.confirmCompose", { packages: (rt.install.compose_packages ?? []).join(", ") })}</li>}
      </Text>
    </Dialog>
  );
}
