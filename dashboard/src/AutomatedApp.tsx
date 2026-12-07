import { useMemo, useRef, useState } from "react";
import {
  analyzeAutomatedApp,
  installCustomApp,
  renderAutomatedApp,
  type Agent,
  type AutomatedAnalysis,
  type AutomatedRender,
} from "./api";
import { useT, type MessageKey } from "./i18n";
import { APPS_ANSWER_DEADLINE_MS, appsErrorText, CheckResult, NAME_RE, NoAnswer, withDeadline } from "./AppsShared";
import { forgetPrivateValues, metaFieldOf, saveAutomatedMeta, type AutomatedMeta, type MetaField } from "./automatedApps";

// The builder of an automated app (#812), drawn as design V4 draws "Crea Nuova
// App Custom": a screen of its own with two columns. On the left the name, the
// server and the repository; on the right every setting the hub found in the
// repository's Docker files, each variable with an optional description and a
// flag for private information. Only public repositories are supported. The hub
// reads the repository (POST /api/apps/automated/analyze); installing is the
// custom install of a Compose file the hub renders from the values.

// repoAddress is the address the hub is asked about: the repository, and the
// branch or tag and the folder when they are given.
export function repoAddress(repo: string, branch: string, folder: string): string {
  const base = repo.trim().replace(/\/+$/, "");
  const b = branch.trim();
  const f = folder.trim().replace(/^\/+|\/+$/g, "");
  if (!b && !f) return base;
  return `${base}/tree/${encodeURIComponent(b || "HEAD")}${f ? `/${f}` : ""}`;
}

// defaultName is an app name made from the repository's name.
export function defaultName(repo: string): string {
  const n = repo.toLowerCase().replace(/[^a-z0-9_-]+/g, "-").replace(/^[-_]+|[-_]+$/g, "");
  return NAME_RE.test(n) ? n : "";
}

interface Row extends MetaField {
  removed?: boolean;
  required?: boolean;
}

type View = "ui" | "doc";

// metaFieldFromRow is the part of a row that is kept with the app.
function metaFieldFromRow(r: Row): MetaField {
  return { id: r.id, kind: r.kind, service: r.service, key: r.key, value: r.value, description: r.description, private: r.private, hint: r.hint, extra: r.extra };
}

export function AutomatedAppBuilder({ node, servers, onClose, onInstalled }: { node: string; servers: Agent[]; onClose: () => void; onInstalled: (meta: AutomatedMeta) => void }) {
  const t = useT();
  const [name, setName] = useState("");
  const [target, setTarget] = useState(node);
  const [description, setDescription] = useState("");
  const [repo, setRepo] = useState("");
  const [branch, setBranch] = useState("");
  const [folder, setFolder] = useState("");
  const [analysis, setAnalysis] = useState<AutomatedAnalysis | null>(null);
  const [rows, setRows] = useState<Row[]>([]);
  const [view, setView] = useState<View>("ui");
  const [doc, setDoc] = useState<AutomatedRender | null>(null);
  const [result, setResult] = useState<AutomatedRender | null>(null);
  const [working, setWorking] = useState<"analyze" | "render" | "install" | null>(null);
  const [error, setError] = useState<{ text: string; output: string } | null>(null);
  const extraN = useRef(0);

  const nameOK = NAME_RE.test(name);
  const live = rows.filter((r) => !r.removed);
  const missing = live.filter((r) => r.required && r.value.trim() === "");
  const services = useMemo(() => Array.from(new Set(rows.filter((r) => !r.extra && r.service).map((r) => r.service as string))), [rows]);

  const patch = (id: string, change: Partial<Row>) => {
    setDoc(null);
    setResult(null);
    setRows((list) => list.map((r) => (r.id === id ? { ...r, ...change } : r)));
  };
  const remove = (r: Row) => (r.extra ? setRows((list) => list.filter((x) => x.id !== r.id)) : patch(r.id, { removed: true }));

  const analyze = async () => {
    setWorking("analyze");
    setError(null);
    setResult(null);
    setDoc(null);
    try {
      const a = await analyzeAutomatedApp(repoAddress(repo, branch, folder));
      setAnalysis(a);
      setRows(a.fields.map((f) => ({ ...metaFieldOf(f), required: f.required })));
      if (!name) setName(defaultName(a.source.repo));
    } catch (err) {
      setAnalysis(null);
      setRows([]);
      setError(appsErrorText(t, err));
    }
    setWorking(null);
  };

  const sourceText = () => (analysis ? `${analysis.source.url}@${analysis.source.ref}` : "");
  const body = () => ({
    name,
    template: analysis?.template ?? "",
    values: Object.fromEntries(rows.filter((r) => !r.extra && !r.removed).map((r) => [r.id, r.value])),
    removed: rows.filter((r) => !r.extra && r.removed).map((r) => r.id),
    extra: rows.filter((r) => r.extra && r.key.trim() !== "").map((r) => ({ service: r.service ?? services[0] ?? "", key: r.key.trim(), value: r.value })),
    source: sourceText(),
  });

  const showDocument = async () => {
    setView("doc");
    if (!analysis || !nameOK || missing.length > 0 || doc) return;
    setWorking("render");
    setError(null);
    try {
      setDoc(await renderAutomatedApp(body(), target));
    } catch (err) {
      setError(appsErrorText(t, err));
    }
    setWorking(null);
  };

  const install = async () => {
    setWorking("install");
    setError(null);
    try {
      const res = await renderAutomatedApp(body(), target);
      setDoc(res);
      setResult(res);
      if (!res.ok) {
        setWorking(null);
        return;
      }
      await withDeadline(installCustomApp(name, res.compose, target), APPS_ANSWER_DEADLINE_MS);
      const meta: AutomatedMeta = forgetPrivateValues({
        id: name,
        node: target,
        description,
        source: { url: analysis?.source.url ?? "", ref: analysis?.source.ref ?? "", compose_path: analysis?.source.compose_path },
        fields: rows.filter((r) => !r.removed).map((r) => metaFieldFromRow(r)),
        created_at: new Date().toISOString(),
      });
      saveAutomatedMeta(meta);
      onInstalled(meta);
      return;
    } catch (err) {
      setError(err instanceof NoAnswer ? { text: t("apps.noAnswer"), output: "" } : appsErrorText(t, err));
    }
    setWorking(null);
  };

  const addVariable = () => {
    extraN.current += 1;
    setDoc(null);
    setRows((list) => [...list, { id: `extra.${extraN.current}`, kind: "env", service: services[0], key: "", value: "", description: "", private: false, extra: true }]);
  };

  const busy = working !== null;
  const canInstall = !busy && analysis !== null && nameOK && missing.length === 0;
  const images = live.filter((r) => r.kind === "image");
  const ports = live.filter((r) => r.kind === "port");
  const envs = live.filter((r) => r.kind === "env");
  const vars = live.filter((r) => r.kind === "var");
  const vols = live.filter((r) => r.kind === "volume");
  const multi = services.length > 1;

  const noteText = (n: AutomatedAnalysis["notes"][number]) => {
    const key = `apps.automated.note.${n.code}` as MessageKey;
    const text = t(key, { service: n.service ?? "", ...(n.args ?? {}) });
    return text === key ? n.message : text;
  };

  const flag = (r: Row) => (
    <label className="personal-flag" title={t("apps.automated.private.hint")}>
      <input type="checkbox" checked={r.private} onChange={(e) => patch(r.id, { private: e.target.checked })} /> {t("apps.automated.private")}
    </label>
  );
  const del = (r: Row) => (
    <button type="button" className="action-btn" style={{ padding: "4px 7px", color: "var(--rose-ink)" }} aria-label={t("apps.automated.remove", { name: r.key || r.id })} onClick={() => remove(r)}>
      ✕
    </button>
  );
  const describe = (r: Row) => (
    <input
      className="form-input describe"
      type="text"
      placeholder={t("apps.automated.describe")}
      aria-label={t("apps.automated.describeOf", { name: r.key || r.id })}
      value={r.description}
      onChange={(e) => patch(r.id, { description: e.target.value })}
    />
  );
  const svcLabel = (r: Row) => (multi && r.service ? <span className="muted"> · {r.service}</span> : null);

  return (
    <section className="apps-panel automated-builder" aria-labelledby="automated-title">
      <div className="section-header">
        <div>
          <h3 id="automated-title">{t("apps.automated.title")}</h3>
          <p className="muted">{t("apps.automated.subtitle")}</p>
        </div>
        <div style={{ display: "flex", alignItems: "center", gap: 8, flexWrap: "wrap" }}>
          <button type="button" className="action-btn" disabled={working === "install"} onClick={onClose}>
            {t("apps.automated.back")}
          </button>
          <button type="button" className="primary-cta-btn" disabled={!canInstall} aria-busy={working === "install"} onClick={() => void install()}>
            {working === "install" ? t("apps.automated.installing") : t("apps.automated.install")}
          </button>
        </div>
      </div>

      <div style={{ display: "flex", justifyContent: "flex-end", gap: 12, flexWrap: "wrap", marginBottom: 18 }}>
        <div className="segmented-tabs" role="group" aria-label={t("apps.automated.view")}>
          <button type="button" className="seg-tab" aria-current={view === "ui" ? "page" : undefined} onClick={() => setView("ui")}>
            {t("apps.automated.view.ui")}
          </button>
          <button type="button" className="seg-tab" aria-current={view === "doc" ? "page" : undefined} disabled={!analysis} onClick={() => void showDocument()}>
            {t("apps.automated.view.doc")}
          </button>
        </div>
      </div>

      <div className="builder-shell">
        <div className="editor-panel">
          <div className="form-grid-2">
            <div className="form-field">
              <label className="form-label" htmlFor="auto-name">
                {t("apps.automated.name")}
              </label>
              <input id="auto-name" className="form-input" type="text" value={name} placeholder="my-app" spellCheck={false} autoComplete="off" aria-invalid={name !== "" && !nameOK} aria-describedby="auto-name-hint" onChange={(e) => setName(e.target.value)} />
            </div>
            <div className="form-field">
              <label className="form-label" htmlFor="auto-node">
                {t("apps.automated.node")}
              </label>
              <select id="auto-node" className="form-select" value={target} onChange={(e) => setTarget(e.target.value)} disabled={servers.length < 2}>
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
            <input id="auto-desc" className="form-input" type="text" value={description} placeholder={t("apps.automated.description.hint")} onChange={(e) => setDescription(e.target.value)} />
          </div>

          <div className="editor-step-card">
            <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between", gap: 8, flexWrap: "wrap" }}>
              <strong style={{ fontSize: 13 }}>{t("apps.automated.github")}</strong>
              <button type="button" className="primary-cta-btn" style={{ height: 31, padding: "0 11px" }} disabled={busy || repo.trim() === ""} aria-busy={working === "analyze"} onClick={() => void analyze()}>
                {working === "analyze" ? t("apps.automated.analyzing") : t("apps.automated.analyze")}
              </button>
            </div>
            <div className="form-field">
              <label className="form-label" htmlFor="auto-repo">
                {t("apps.automated.url")}
              </label>
              <input id="auto-repo" className="form-input mono" type="text" value={repo} placeholder="https://github.com/owner/project" spellCheck={false} autoComplete="off" onChange={(e) => setRepo(e.target.value)} />
            </div>
            <div className="form-grid-2">
              <div className="form-field">
                <label className="form-label" htmlFor="auto-branch">
                  {t("apps.automated.branch")}
                </label>
                <input id="auto-branch" className="form-input mono" type="text" value={branch} placeholder={t("apps.automated.branch.hint")} spellCheck={false} onChange={(e) => setBranch(e.target.value)} />
              </div>
              <div className="form-field">
                <label className="form-label" htmlFor="auto-folder">
                  {t("apps.automated.folder")}
                </label>
                <input id="auto-folder" className="form-input mono" type="text" value={folder} placeholder={t("apps.automated.folder.hint")} spellCheck={false} onChange={(e) => setFolder(e.target.value)} />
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

        <div className="editor-panel">
          {view === "ui" ? (
            <>
              <div>
                <strong style={{ fontSize: 13.5 }}>{t("apps.automated.settings")}</strong>
                <div style={{ fontSize: 11.5, color: "var(--muted)" }}>{t("apps.automated.settings.hint")}</div>
              </div>
              {!analysis && <p className="muted">{t("apps.automated.empty")}</p>}
              {analysis && (
                <>
                  <div className="editor-step-card">
                    <span className="form-label" style={{ color: "var(--chart-cpu)" }}>
                      {t("apps.automated.package")}
                    </span>
                    {images.map((r) => (
                      <div key={r.id} className="form-field">
                        <label className="form-label" htmlFor={`f-${r.id}`}>
                          {t("apps.automated.image")}
                          {svcLabel(r)}
                        </label>
                        <input id={`f-${r.id}`} className="form-input mono" type="text" value={r.value} placeholder="ghcr.io/org/app:1.0" spellCheck={false} aria-invalid={r.required && r.value.trim() === ""} onChange={(e) => patch(r.id, { value: e.target.value })} />
                        {r.required && r.value.trim() === "" && <span className="hint">{t("apps.automated.image.needed")}</span>}
                      </div>
                    ))}
                    {ports.length === 0 && <p className="muted" style={{ margin: 0, fontSize: 12 }}>{t("apps.automated.noPorts")}</p>}
                    {ports.map((r) => (
                      <div key={r.id} className="config-field">
                        <div className="config-kv-row" style={{ gridTemplateColumns: "1fr 1fr auto" }}>
                          <span className="mono" style={{ fontSize: 11.5 }}>
                            {t("apps.automated.port", { port: r.key })}
                            {svcLabel(r)}
                          </span>
                          <input className="form-input mono" type="text" inputMode="numeric" value={r.value} placeholder={t("apps.automated.port.none")} aria-label={t("apps.automated.port.of", { port: r.key })} onChange={(e) => patch(r.id, { value: e.target.value })} />
                          {del(r)}
                        </div>
                      </div>
                    ))}
                  </div>

                  <div className="editor-step-card">
                    <div style={{ display: "flex", alignItems: "center", justifyContent: "space-between" }}>
                      <span className="form-label" style={{ color: "var(--violet-ink)" }}>
                        {t("apps.automated.env")}
                      </span>
                      <button type="button" className="action-btn" style={{ padding: "3px 9px", fontSize: 11 }} onClick={addVariable}>
                        {t("apps.automated.env.add")}
                      </button>
                    </div>
                    {envs.length === 0 && <p className="muted" style={{ margin: 0, fontSize: 12 }}>{t("apps.automated.env.none")}</p>}
                    {envs.map((r) => (
                      <div key={r.id} className="config-field">
                        <div className="config-kv-row">
                          <input className="form-input mono" type="text" placeholder={t("apps.automated.key")} aria-label={t("apps.automated.key")} readOnly={!r.extra} value={r.key} onChange={(e) => patch(r.id, { key: e.target.value })} title={multi ? r.service : undefined} />
                          <input className="form-input mono" type="text" placeholder={t("apps.automated.value")} aria-label={t("apps.automated.valueOf", { name: r.key || r.id })} value={r.value} aria-invalid={r.required && r.value.trim() === ""} onChange={(e) => patch(r.id, { value: e.target.value })} />
                          {flag(r)}
                          {del(r)}
                        </div>
                        {describe(r)}
                      </div>
                    ))}
                    {vars.length > 0 && <span className="form-label">{t("apps.automated.vars")}</span>}
                    {vars.map((r) => (
                      <div key={r.id} className="config-field">
                        <div className="config-kv-row">
                          <input className="form-input mono" type="text" readOnly aria-label={t("apps.automated.key")} value={r.key} />
                          <input className="form-input mono" type="text" placeholder={t("apps.automated.value")} aria-label={t("apps.automated.valueOf", { name: r.key })} value={r.value} aria-invalid={r.required && r.value.trim() === ""} onChange={(e) => patch(r.id, { value: e.target.value })} />
                          {flag(r)}
                          {del(r)}
                        </div>
                        {describe(r)}
                      </div>
                    ))}
                  </div>

                  <div className="editor-step-card">
                    <span className="form-label" style={{ color: "var(--amber-ink)" }}>
                      {t("apps.automated.volumes")}
                    </span>
                    {vols.length === 0 && <p className="muted" style={{ margin: 0, fontSize: 12 }}>{t("apps.automated.volumes.none")}</p>}
                    {vols.map((r) => (
                      <div key={r.id} className="config-field">
                        <div className="config-kv-row">
                          <input className="form-input mono" type="text" placeholder="./data" aria-label={t("apps.automated.volume.of", { path: r.key })} value={r.value} onChange={(e) => patch(r.id, { value: e.target.value })} />
                          <span className="mono" style={{ fontSize: 11.5 }}>
                            → {r.key}
                            {svcLabel(r)}
                          </span>
                          {flag(r)}
                          {del(r)}
                        </div>
                        {describe(r)}
                      </div>
                    ))}
                  </div>
                </>
              )}
            </>
          ) : (
            <>
              <div>
                <strong style={{ fontSize: 13.5 }}>{t("apps.automated.doc.title")}</strong>
                <div style={{ fontSize: 11.5, color: "var(--muted)" }}>{t("apps.automated.doc.hint")}</div>
              </div>
              {missing.length > 0 || !nameOK ? (
                <p className="muted">{t("apps.automated.doc.incomplete")}</p>
              ) : (
                <textarea className="code-editor-area" readOnly spellCheck={false} aria-label={t("apps.automated.doc.title")} value={doc?.compose ?? ""} placeholder={working === "render" ? t("apps.automated.rendering") : ""} />
              )}
            </>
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
