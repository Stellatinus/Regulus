import type { Agent, AutomatedAnalysis } from "../../api";
import { useT, type MessageKey } from "../../i18n";
import { Button } from "../../components";
import type { Builder } from "./useBuilder";

// The left column of the builder: the name, the server, the repository with
// its branch and folder and the *Analyze* button, what the hub found, and the
// hybrid mode that the design draws but is not active.
export function SourceStep({ b, servers }: { b: Builder; servers: Agent[] }) {
  const t = useT();
  const { analysis, name, nameOK, working, busy, repo } = b;

  const noteText = (n: AutomatedAnalysis["notes"][number]) => {
    const key = `apps.automated.note.${n.code}` as MessageKey;
    const text = t(key, { service: n.service ?? "", ...(n.args ?? {}) });
    return text === key ? n.message : text;
  };

  return (
    <div className="editor-panel">
      <div className="form-grid-2">
        <div className="form-field">
          <label className="form-label" htmlFor="auto-name">
            {t("apps.automated.name")}
          </label>
          <input id="auto-name" className="form-input" type="text" value={name} placeholder="my-app" spellCheck={false} autoComplete="off" aria-invalid={name !== "" && !nameOK} aria-describedby="auto-name-hint" onChange={(e) => b.setName(e.target.value)} />
        </div>
        <div className="form-field">
          <label className="form-label" htmlFor="auto-node">
            {t("apps.automated.node")}
          </label>
          <select id="auto-node" className="form-select" value={b.target} onChange={(e) => b.setTarget(e.target.value)} disabled={servers.length < 2}>
            {servers.length === 0 && <option value="">{t("apps.node.hub", { name: "hub" })}</option>}
            {servers.map((s) => {
              const isHub = s.role === "hub";
              const label = s.name || s.hostname || s.id;
              return (
                <option key={s.id} value={isHub ? "" : s.id}>
                  {isHub ? t("apps.node.hub", { name: label }) : label}
                </option>
              );
            })}
          </select>
        </div>
      </div>
      <p id="auto-name-hint" className="hint" style={{ margin: 0 }}>
        {t("apps.custom.nameHint")}
      </p>
      <div className="form-field">
        <label className="form-label" htmlFor="auto-desc">
          {t("apps.automated.description")}
        </label>
        <input id="auto-desc" className="form-input" type="text" value={b.description} placeholder={t("apps.automated.description.hint")} onChange={(e) => b.setDescription(e.target.value)} />
      </div>

      <div className="editor-step-card">
        <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 8, flexWrap: "wrap" }}>
          <strong style={{ fontSize: 13 }}>{t("apps.automated.github")}</strong>
          <Button variant="cta" style={{ height: 31, padding: "0 11px" }} disabled={busy || repo.trim() === ""} aria-busy={working === "analyze"} onClick={() => void b.analyze()}>
            {working === "analyze" ? t("apps.automated.analyzing") : t("apps.automated.analyze")}
          </Button>
        </div>
        <div className="form-field">
          <label className="form-label" htmlFor="auto-repo">
            {t("apps.automated.url")}
          </label>
          <input id="auto-repo" className="form-input mono" type="text" value={repo} placeholder="https://github.com/owner/project" spellCheck={false} autoComplete="off" onChange={(e) => b.setRepo(e.target.value)} />
        </div>
        <div className="form-grid-2">
          <div className="form-field">
            <label className="form-label" htmlFor="auto-branch">
              {t("apps.automated.branch")}
            </label>
            <input id="auto-branch" className="form-input mono" type="text" value={b.branch} placeholder={t("apps.automated.branch.hint")} spellCheck={false} onChange={(e) => b.setBranch(e.target.value)} />
          </div>
          <div className="form-field">
            <label className="form-label" htmlFor="auto-folder">
              {t("apps.automated.folder")}
            </label>
            <input id="auto-folder" className="form-input mono" type="text" value={b.folder} placeholder={t("apps.automated.folder.hint")} spellCheck={false} onChange={(e) => b.setFolder(e.target.value)} />
          </div>
        </div>
        <p role="note" className="notice" style={{ margin: 0 }}>
          <strong>{t("apps.automated.publicOnly")}</strong> {t("apps.automated.publicOnly.body")}
        </p>
      </div>

      {analysis && (
        <div className="editor-step-card" aria-label={t("apps.automated.found")}>
          <span className="form-label">{t("apps.automated.found")}</span>
          <p className="muted" style={{ margin: 0, fontSize: 12 }}>
            {t("apps.automated.source", { repo: `${analysis.source.owner}/${analysis.source.repo}`, ref: analysis.source.ref, files: analysis.source.files.join(", ") })}
          </p>
          <ul className="automated-components">
            {analysis.components.map((c) => (
              <li key={c.service}>
                <strong className="mono">{c.service}</strong>
                {c.image ? <span className="mono"> · {c.image}</span> : <span className="muted"> · {t("apps.automated.builtFromSource")}</span>}
                <span className="muted">
                  {" "}
                  · {t("apps.automated.counts", { ports: c.ports.length, volumes: c.volumes.length })}
                  {c.depends_on.length > 0 ? ` · ${t("apps.automated.dependsOn", { list: c.depends_on.join(", ") })}` : ""}
                </span>
              </li>
            ))}
          </ul>
          {analysis.notes.length > 0 && (
            <>
              <span className="form-label">{t("apps.automated.notes")}</span>
              <ul className="automated-notes">
                {analysis.notes.map((n, i) => (
                  <li key={`${n.code}${i}`}>{noteText(n)}</li>
                ))}
              </ul>
            </>
          )}
        </div>
      )}

      {/* Hybrid mode: drawn by the design, not active (the build-or-release question, #815). */}
      <div className="alpha-overlay-box" aria-disabled="true">
        <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 8, marginBottom: 10, flexWrap: "wrap" }}>
          <strong style={{ fontSize: 13, color: "var(--ink)" }}>{t("apps.automated.hybrid")}</strong>
          <span className="alpha-pill">{t("apps.automated.hybrid.pill")}</span>
        </div>
        <div style={{ fontSize: 11.5, color: "var(--muted)", marginBottom: 10 }}>{t("apps.automated.hybrid.body")}</div>
        <div className="form-grid-2">
          <div className="form-field">
            <span className="form-label">{t("apps.automated.hybrid.image")}</span>
            <input className="form-input mono" type="text" disabled placeholder="ghcr.io/org/app:latest" tabIndex={-1} />
          </div>
          <div className="form-field">
            <span className="form-label">{t("apps.automated.hybrid.tag")}</span>
            <input className="form-input mono" type="text" disabled placeholder="v1.0.0-stable" tabIndex={-1} />
          </div>
        </div>
      </div>
    </div>
  );
}
