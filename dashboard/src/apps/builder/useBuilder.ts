import { useMemo, useRef, useState } from "react";
import {
  analyzeAutomatedApp,
  installCustomApp,
  renderAutomatedApp,
  resolveAutomatedImage,
  type ImageResolution,
  type AutomatedAnalysis,
  type AutomatedRender,
} from "../../api";
import { useT } from "../../i18n";
import { APPS_ANSWER_DEADLINE_MS, appsErrorText, NAME_RE, NoAnswer, withDeadline } from "../../AppsShared";
import { forgetPrivateValues, metaFieldOf, saveAutomatedMeta, type AutomatedMeta } from "../../automatedApps";
import { defaultName, metaFieldFromRow, repoAddress, type Row, type View } from "./helpers";

// useBuilder holds the state of the automated app builder (#812) and what it
// does: read the repository (analyze), render the Compose document and install.
// The screen only draws what it returns.
export function useBuilder(node: string, onInstalled: (meta: AutomatedMeta) => void) {
  const t = useT();
  const [name, setName] = useState("");
  const [target, setTarget] = useState(node);
  const [description, setDescription] = useState("");
  const [repo, setRepo] = useState("");
  const [branch, setBranch] = useState("");
  const [folder, setFolder] = useState("");
  const [webPort, setWebPort] = useState("");
  const [webPath, setWebPath] = useState("");
  const [analysis, setAnalysis] = useState<AutomatedAnalysis | null>(null);
  const [rows, setRows] = useState<Row[]>([]);
  const [view, setView] = useState<View>("ui");
  const [doc, setDoc] = useState<AutomatedRender | null>(null);
  const [result, setResult] = useState<AutomatedRender | null>(null);
  const [working, setWorking] = useState<"analyze" | "render" | "install" | null>(null);
  const [error, setError] = useState<{ text: string; output: string } | null>(null);
  // What the registry said about each image field, by field id (#1183).
  const [images, setImages] = useState<Record<string, ImageResolution>>({});
  const [resolving, setResolving] = useState<string | null>(null);
  const extraN = useRef(0);

  const nameOK = NAME_RE.test(name);
  const live = rows.filter((r) => !r.removed);
  const missing = live.filter((r) => r.required && r.value.trim() === "");
  const services = useMemo(() => Array.from(new Set(rows.filter((r) => !r.extra && r.service).map((r) => r.service as string))), [rows]);

  const patch = (id: string, change: Partial<Row>) => {
    setDoc(null);
    setResult(null);
    // A changed image is no longer the one that was read.
    if (change.value !== undefined) setImages((m) => (id in m ? Object.fromEntries(Object.entries(m).filter(([k]) => k !== id)) : m));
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
      setImages(imageReadings(a));
      setRows(a.fields.map((f) => ({ ...metaFieldOf(f), required: f.required })));
      if (!name) setName(defaultName(a.source.repo));
    } catch (err) {
      setAnalysis(null);
      setImages({});
      setRows([]);
      setError(appsErrorText(t, err));
    }
    setWorking(null);
  };

  // resolveImage reads the image the person typed from its registry; a digest
  // that comes back replaces the tag in the field, because the digest is what
  // gets installed. Nothing is made up: an unreadable registry says so.
  const resolveImage = async (id: string) => {
    const row = rows.find((r) => r.id === id);
    const value = row?.value.trim() ?? "";
    if (!row || value === "" || id in images) return;
    setResolving(id);
    try {
      const res = await resolveAutomatedImage(value);
      if (res?.status) {
        setImages((m) => ({ ...m, [id]: res }));
        if ((res.status === "resolved" || res.status === "checked") && res.pinned) {
          setDoc(null);
          setRows((list) => list.map((r) => (r.id === id && r.value.trim() === value ? { ...r, value: res.pinned as string } : r)));
        }
      }
    } catch {
      setImages((m) => ({ ...m, [id]: { status: "not_resolved", image: value, reason: "unreachable" } }));
    }
    setResolving(null);
  };

  const sourceText = () => (analysis ? `${analysis.source.url}@${analysis.source.ref}` : "");
  const parsedWebPort = Number.parseInt(webPort.trim(), 10);
  const body = () => ({
    name,
    template: analysis?.template ?? "",
    values: Object.fromEntries(rows.filter((r) => !r.extra && !r.removed).map((r) => [r.id, r.value])),
    removed: rows.filter((r) => !r.extra && r.removed).map((r) => r.id),
    extra: rows.filter((r) => r.extra && r.key.trim() !== "").map((r) => ({ service: r.service ?? services[0] ?? "", key: r.key.trim(), value: r.value })),
    source: sourceText(),
    ...(webPort.trim() !== "" && Number.isFinite(parsedWebPort) ? { web_port: parsedWebPort } : {}),
    ...(webPort.trim() !== "" && webPath.trim() !== "" ? { web_path: webPath.trim() } : {}),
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

  return {
    name, setName, target, setTarget, description, setDescription,
    repo, setRepo, branch, setBranch, folder, setFolder,
    webPort, setWebPort: (v: string) => { setDoc(null); setWebPort(v); },
    webPath, setWebPath: (v: string) => { setDoc(null); setWebPath(v); },
    images, resolving, resolveImage,
    analysis, live, missing, services, view, setView, doc, result, working, error,
    nameOK, busy, canInstall, patch, remove, analyze, showDocument, install, addVariable,
  };
}

export type Builder = ReturnType<typeof useBuilder>;

// imageReadings is what the hub read about the image of each service, by the id
// of the field that holds it.
function imageReadings(a: AutomatedAnalysis): Record<string, ImageResolution> {
  const out: Record<string, ImageResolution> = {};
  for (const f of a.fields) {
    if (f.kind !== "image") continue;
    const info = a.components.find((c) => c.service === f.service)?.image_resolution;
    if (info) out[f.id] = info;
  }
  return out;
}
