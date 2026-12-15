import type { Agent, AutomatedAnalysis } from "../../api";
import { useT, type MessageKey } from "../../i18n";
import { Button, Field, FormGrid, Input, Row, Select, Text } from "../../components";
import { nodeOptions } from "../nodeOptions";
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
            options={servers.length === 0 ? [{ value: "", label: t("apps.node.hub", { name: "hub" }) }] : nodeOptions(servers, t)}
          />
        </Field>
      </FormGrid>
      <p id="auto-name-hint" className="hint m-0">
        {t("apps.custom.nameHint")}
      </p>
      <Field id="auto-desc" label={t("apps.automated.description")}>
        <Input type="text" value={b.description} placeholder={t("apps.automated.description.hint")} onChange={(e) => b.setDescription(e.target.value)} />
      </Field>

      <div className="editor-step-card">
        <Row justify="between" wrap>
          <Text as="strong" size="md">{t("apps.automated.github")}</Text>
          <Button variant="cta" className="builder-analyze-btn" disabled={busy || repo.trim() === ""} aria-busy={working === "analyze"} onClick={() => void b.analyze()}>
            {working === "analyze" ? t("apps.automated.analyzing") : t("apps.automated.analyze")}
          </Button>
        </Row>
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
        <p role="note" className="notice m-0">
          <strong>{t("apps.automated.publicOnly")}</strong> {t("apps.automated.publicOnly.body")}
        </p>
      </div>

      {analysis && (
        <div className="editor-step-card" aria-label={t("apps.automated.found")}>
          <span className="form-label">{t("apps.automated.found")}</span>
          <Text as="p" tone="muted" size="sm" flush>
            {t("apps.automated.source", { repo: `${analysis.source.owner}/${analysis.source.repo}`, ref: analysis.source.ref, files: analysis.source.files.join(", ") })}
          </Text>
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
        <Row justify="between" wrap mb={10}>
          <Text as="strong" tone="ink" size="md">{t("apps.automated.hybrid")}</Text>
          <span className="alpha-pill">{t("apps.automated.hybrid.pill")}</span>
        </Row>
        <Text as="div" tone="muted" size="xs" mb={10}>{t("apps.automated.hybrid.body")}</Text>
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
