import type { Agent, AutomatedAnalysis } from "../../api";
import { useT, type MessageKey } from "../../i18n";
import { Button, Field, FormGrid, Input, Notice, Select } from "../../components";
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
      <FormGrid>
        <Field id="auto-name" label={t("apps.automated.name")}>
          <Input type="text" value={name} placeholder="my-app" spellCheck={false} autoComplete="off" aria-invalid={name !== "" && !nameOK} aria-describedby="auto-name-hint" onChange={(e) => b.setName(e.target.value)} />
        </Field>
        <Field id="auto-node" label={t("apps.automated.node")}>
          <Select
            value={b.target}
            onChange={(e) => b.setTarget(e.target.value)}
            disabled={servers.length < 2}
            options={
              servers.length === 0
                ? [{ value: "", label: t("apps.node.hub", { name: "hub" }) }]
                : servers.map((s) => {
                    const isHub = s.role === "hub";
                    const label = s.name || s.hostname || s.id;
                    return { value: isHub ? "" : s.id, label: isHub ? t("apps.node.hub", { name: label }) : label };
                  })
            }
          />
        </Field>
      </FormGrid>
      <p id="auto-name-hint" className="hint" style={{ margin: 0 }}>
        {t("apps.custom.nameHint")}
      </p>
      <Field id="auto-desc" label={t("apps.automated.description")}>
        <Input type="text" value={b.description} placeholder={t("apps.automated.description.hint")} onChange={(e) => b.setDescription(e.target.value)} />
      </Field>

      <div className="editor-step-card">
        <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 8, flexWrap: "wrap" }}>
          <strong style={{ fontSize: 13 }}>{t("apps.automated.github")}</strong>
          <Button variant="cta" style={{ height: 31, padding: "0 11px" }} disabled={busy || repo.trim() === ""} aria-busy={working === "analyze"} onClick={() => void b.analyze()}>
            {working === "analyze" ? t("apps.automated.analyzing") : t("apps.automated.analyze")}
          </Button>
        </div>
        <Field id="auto-repo" label={t("apps.automated.url")}>
          <Input mono type="text" value={repo} placeholder="https://github.com/owner/project" spellCheck={false} autoComplete="off" onChange={(e) => b.setRepo(e.target.value)} />
        </Field>
        <FormGrid>
          <Field id="auto-branch" label={t("apps.automated.branch")}>
            <Input mono type="text" value={b.branch} placeholder={t("apps.automated.branch.hint")} spellCheck={false} onChange={(e) => b.setBranch(e.target.value)} />
          </Field>
          <Field id="auto-folder" label={t("apps.automated.folder")}>
            <Input mono type="text" value={b.folder} placeholder={t("apps.automated.folder.hint")} spellCheck={false} onChange={(e) => b.setFolder(e.target.value)} />
          </Field>
        </FormGrid>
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
                {c.image ? <span className="mono"> · {c.image}</span> : <span className="muted"> · {t("apps.automated.noImage")}</span>}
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
        {analysis?.components.some((c) => c.image_resolution?.status === "no_image") && <Notice kind="warn">{t("apps.automated.hybrid.noImage")}</Notice>}
        <FormGrid>
          <Field label={t("apps.automated.hybrid.image")}>
            <Input mono type="text" disabled placeholder="ghcr.io/org/app:latest" tabIndex={-1} />
          </Field>
          <Field label={t("apps.automated.hybrid.tag")}>
            <Input mono type="text" disabled placeholder="v1.0.0-stable" tabIndex={-1} />
          </Field>
        </FormGrid>
      </div>
    </div>
  );
}
