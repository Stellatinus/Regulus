import { NAME_RE } from "../../AppsShared";
import type { MetaField } from "../../automatedApps";

// The pure helpers and the types of the automated app builder (#812).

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

export interface Row extends MetaField {
  removed?: boolean;
  required?: boolean;
}

export type View = "ui" | "doc";

// metaFieldFromRow is the part of a row that is kept with the app.
export function metaFieldFromRow(r: Row): MetaField {
  return { id: r.id, kind: r.kind, service: r.service, key: r.key, value: r.value, description: r.description, private: r.private, hint: r.hint, extra: r.extra };
}
