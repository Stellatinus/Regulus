import type { Agent } from "../../api";
import { useT } from "../../i18n";
import { CheckResult } from "../../AppsShared";
import type { AutomatedMeta } from "../../automatedApps";
import { Button, PageHeader } from "../../components";
import { DocumentView } from "./DocumentView";
import { SettingsCards } from "./SettingsCards";
import { SourceStep } from "./SourceStep";
import { useBuilder } from "./useBuilder";

// The builder of an automated app (#812), drawn as design V4 draws "Crea Nuova
// App Custom": a screen of its own with two columns. On the left the name, the
// server and the repository; on the right every setting the hub found in the
// repository's Docker files, each variable with an optional description and a
// flag for private information. Only public repositories are supported. The hub
// reads the repository (POST /api/apps/automated/analyze); installing is the
// custom install of a Compose file the hub renders from the values. The state
// is in useBuilder, the left column in SourceStep, the settings in
// SettingsCards, the single-document view in DocumentView.
export function AutomatedAppBuilder({ node, servers, onClose, onInstalled }: { node: string; servers: Agent[]; onClose: () => void; onInstalled: (meta: AutomatedMeta) => void }) {
  const t = useT();
  const b = useBuilder(node, onInstalled);
  const { analysis, view, working, missing, nameOK, result, error } = b;

  return (
    <section className="apps-panel automated-builder" aria-labelledby="automated-title">
      <PageHeader
        level={3}
        muted
        id="automated-title"
        title={t("apps.automated.title")}
        subtitle={t("apps.automated.subtitle")}
        actions={
        <div style={{ display: "flex", alignItems: "center", gap: 8, flexWrap: "wrap" }}>
          <Button variant="action" disabled={working === "install"} onClick={onClose}>
            {t("apps.automated.back")}
          </Button>
          <Button variant="cta" disabled={!b.canInstall} aria-busy={working === "install"} onClick={() => void b.install()}>
            {working === "install" ? t("apps.automated.installing") : t("apps.automated.install")}
          </Button>
        </div>
        }
      />

      <div style={{ display: "flex", justifyContent: "flex-end", gap: 12, flexWrap: "wrap", marginBottom: 18 }}>
        <div className="segmented-tabs" role="group" aria-label={t("apps.automated.view")}>
          <Button className="seg-tab" aria-current={view === "ui" ? "page" : undefined} onClick={() => b.setView("ui")}>
            {t("apps.automated.view.ui")}
          </Button>
          <Button className="seg-tab" aria-current={view === "doc" ? "page" : undefined} disabled={!analysis} onClick={() => void b.showDocument()}>
            {t("apps.automated.view.doc")}
          </Button>
        </div>
      </div>

      <div className="builder-shell">
        <SourceStep b={b} servers={servers} />

        <div className="editor-panel">
          {view === "ui" ? (
            <>
              <div>
                <strong style={{ fontSize: 13.5 }}>{t("apps.automated.settings")}</strong>
                <div style={{ fontSize: 11.5, color: "var(--muted)" }}>{t("apps.automated.settings.hint")}</div>
              </div>
              {!analysis && <p className="muted">{t("apps.automated.empty")}</p>}
              {analysis && <SettingsCards b={b} />}
            </>
          ) : (
            <DocumentView incomplete={missing.length > 0 || !nameOK} doc={b.doc} rendering={working === "render"} />
          )}
        </div>
      </div>

      {missing.length > 0 && analysis && (
        <p role="status" className="hint">
          {t("apps.automated.missing", { list: missing.map((r) => r.key).join(", ") })}
        </p>
      )}
      {result && <CheckResult t={t} result={result} />}
      {error && (
        <div role="alert" className="notice error">
          <p>{error.text}</p>
          {error.output && (
            <details>
              <summary>{t("apps.error.output")}</summary>
              <pre className="mono">{error.output}</pre>
            </details>
          )}
        </div>
      )}
    </section>
  );
}
