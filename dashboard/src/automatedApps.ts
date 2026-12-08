// What the dashboard keeps about an automated app after it is created (#810,
// #818): the repository it came from and its settings with the description the
// person wrote for each, so that "Request to add it to the Store" works later.
// It is kept in this browser (like the Services switches, #474) until the hub
// can keep it (#818); a setting that looks private is kept WITHOUT its value.
// And the text of the Store request (#813): what it says, with every field the
// person marked as private information replaced by a mark.

import type { AutomatedField, AutomatedFieldKind } from "./api";

// Where a Store request goes: the repository of apps. Nothing is sent by
// Regulus: the person opens GitHub's new-issue page and submits it.
export const STORE_REPO = "Stellatinus/Regulus-Apps";

// The mark that stands for a value flagged as private information. English on
// purpose: the issue is read by the maintainers of the Store.
export const PRIVATE_MARK = "‹private information›";

// A GitHub address with more than this many characters may be refused; the text
// is then copied and the page opened empty.
export const MAX_ISSUE_URL = 7000;

// One setting of an automated app as the person left it.
export interface MetaField {
  id: string;
  kind: AutomatedFieldKind;
  service?: string;
  key: string;
  value: string;
  description: string;
  // The person's flag: private information.
  private: boolean;
  // The hub's reading found the name or the value looks private.
  hint?: boolean;
  // Typed by hand in the builder, not found in the repository.
  extra?: boolean;
}

export interface AutomatedMeta {
  id: string; // the app's name (its id)
  node: string; // "" is the hub's own machine
  description: string;
  source: { url: string; ref: string; compose_path?: string };
  fields: MetaField[];
  created_at: string;
}

const STORAGE_KEY = "regulus.automatedApps";

type Book = Record<string, AutomatedMeta>;

const bookKey = (node: string, id: string) => `${node}|${id}`;

function readBook(): Book {
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY);
    const data = raw ? (JSON.parse(raw) as unknown) : {};
    return data && typeof data === "object" ? (data as Book) : {};
  } catch {
    return {};
  }
}

// forget drops the value of what looks private before it is kept: a password
// typed in the builder must not stay in the browser.
export function forgetPrivateValues(meta: AutomatedMeta): AutomatedMeta {
  return { ...meta, fields: meta.fields.map((f) => (f.private || f.hint ? { ...f, value: "" } : f)) };
}

export function saveAutomatedMeta(meta: AutomatedMeta): void {
  try {
    const book = readBook();
    book[bookKey(meta.node, meta.id)] = meta;
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(book));
  } catch {
    // a browser that keeps nothing: the app is created all the same
  }
}

export function loadAutomatedMeta(node: string, id: string): AutomatedMeta | null {
  return readBook()[bookKey(node, id)] ?? null;
}

export function forgetAutomatedMeta(node: string, id: string): void {
  try {
    const book = readBook();
    delete book[bookKey(node, id)];
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(book));
  } catch {
    // nothing to do
  }
}

// ---- the Store request ----

const HOST_PATH = /^(\/|~)/;

// initialPrivate says whether a setting starts flagged in the request dialog: the
// person flagged it, the hub's reading found it looks private (a secret by its
// name, an e-mail or IP address, an address with a password in it), or it is a
// path of the host. The person decides in the end.
export const initialPrivate = (f: MetaField): boolean => f.private || !!f.hint || (f.kind === "volume" && HOST_PATH.test(f.value));

// cell is a value for a table cell of Markdown: one line, no pipe.
function cell(s: string, max = 160): string {
  const one = s.replace(/\s+/g, " ").replace(/\|/g, "\\|").replace(/`/g, "'").trim();
  return one.length > max ? `${one.slice(0, max)}…` : one;
}

function code(s: string): string {
  return s === "" ? "" : `\`${cell(s)}\``;
}

const shown = (f: MetaField) => (f.private ? PRIVATE_MARK : f.value);

export interface StoreRequestText {
  title: string;
  body: string;
  // The address of GitHub's new-issue page, with the text when it fits.
  url: string;
  // True when the text is too long for an address: copy it and paste.
  tooLong: boolean;
  // The number of settings whose value left out.
  hidden: number;
}

// buildStoreRequest formats the request. A field flagged private has its value
// replaced by PRIVATE_MARK in the table and left out (null) of the JSON block;
// descriptions are sent as the person wrote them (the dialog says so).
export function buildStoreRequest(meta: AutomatedMeta): StoreRequestText {
  const title = `[Store request] ${meta.id}`;
  const services = Array.from(new Set(meta.fields.filter((f) => !f.extra && f.service).map((f) => f.service as string)));
  const rows: string[] = [];
  for (const s of services) {
    const mine = meta.fields.filter((f) => f.service === s);
    const image = mine.find((f) => f.kind === "image");
    const ports = mine.filter((f) => f.kind === "port").map((f) => f.key);
    const mounts = mine.filter((f) => f.kind === "volume").map((f) => f.key);
    rows.push(`| ${cell(s)} | ${image ? code(shown(image)) : ""} | ${cell(ports.join(", "))} | ${cell(mounts.join(", "))} |`);
  }
  const settings = meta.fields.map(
    (f) => `| ${cell(f.service ?? "")} | ${f.kind} | ${code(f.key)} | ${f.private ? PRIVATE_MARK : code(f.value)} | ${cell(f.description)} |`,
  );
  const payload = {
    regulus_store_request: 1,
    name: meta.id,
    description: meta.description,
    source: meta.source,
    fields: meta.fields.map((f) => ({
      kind: f.kind,
      service: f.service ?? null,
      key: f.key,
      value: f.private ? null : f.value,
      private: f.private,
      description: f.description,
    })),
  };
  const hidden = meta.fields.filter((f) => f.private).length;
  const body = [
    `## Store request: ${meta.id}`,
    "",
    meta.description.trim() === "" ? "_No description given._" : meta.description.trim(),
    "",
    `**Source:** ${meta.source.url} (reference \`${cell(meta.source.ref)}\`${meta.source.compose_path ? `, file \`${cell(meta.source.compose_path)}\`` : ""})`,
    "**Made with:** an automated app of Regulus",
    `**Fields marked as private information:** ${hidden}${hidden > 0 ? ` (their values are replaced by ${PRIVATE_MARK})` : ""}`,
    "",
    "### Components",
    "",
    "| Service | Image | Ports (container side) | Mounted at |",
    "|---|---|---|---|",
    ...rows,
    "",
    "### Settings",
    "",
    "| Service | Kind | Name | Value | Description |",
    "|---|---|---|---|---|",
    ...settings,
    "",
    "<details><summary>Machine-readable</summary>",
    "",
    "```json",
    JSON.stringify(payload, null, 2).replace(/```/g, "'''"),
    "```",
    "",
    "</details>",
    "",
  ].join("\n");
  const base = `https://github.com/${STORE_REPO}/issues/new`;
  const full = `${base}?title=${encodeURIComponent(title)}&body=${encodeURIComponent(body)}`;
  const tooLong = full.length > MAX_ISSUE_URL;
  return { title, body, url: tooLong ? `${base}?title=${encodeURIComponent(title)}` : full, tooLong, hidden };
}

// metaFieldOf turns a field of the hub's reading into one of the builder.
export function metaFieldOf(f: AutomatedField, over: Partial<MetaField> = {}): MetaField {
  return { id: f.id, kind: f.kind, service: f.service || undefined, key: f.key, value: f.value, description: "", private: false, hint: f.private_hint || undefined, ...over };
}
