import { useCallback, useEffect, useMemo, useState } from "react";
import { useT } from "./i18n";
import { Button, Card, Input, Table, Tag } from "./components";

interface Operation {
  method: string;
  path: string;
  permissions: string[];
  stepUp: boolean;
  tokens: boolean;
}

// Parse the hub's own OpenAPI file into the operations it lists. The file is
// YAML, but only the parts written by the hub are read, so a small parser is
// enough and no library is needed.
function parseOperations(text: string): Operation[] {
  const lines = text.split(/\r?\n/);
  const ops: Operation[] = [];
  let currentPath = "";
  let i = 0;
  while (i < lines.length) {
    const pathMatch = lines[i].match(/^  (\/.*):$/);
    if (pathMatch) {
      currentPath = pathMatch[1];
      i++;
      continue;
    }
    const methodMatch = lines[i].match(/^    (get|post|put|patch|delete):$/);
    if (methodMatch && currentPath) {
      const method = methodMatch[1].toUpperCase();
      const op: Operation = {
        method,
        path: currentPath,
        permissions: [],
        stepUp: false,
        tokens: true,
      };
      // Read the keys of this operation until the next path or method.
      let j = i + 1;
      while (
        j < lines.length &&
        !/^  \//.test(lines[j]) &&
        !/^    (get|post|put|patch|delete):$/.test(lines[j])
      ) {
        const perm = lines[j].match(/^      x-regulus-permission:\s*$/);
        if (perm) {
          let k = j + 1;
          while (k < lines.length && /^\s+-\s+/.test(lines[k])) {
            const item = lines[k].match(/^\s+-\s+(.+)$/);
            if (item) op.permissions.push(item[1].trim());
            k++;
          }
          j = k;
          continue;
        }
        const permInline = lines[j].match(/^      x-regulus-permission:\s*\[\s*\]\s*$/);
        if (permInline) {
          op.permissions = [];
          j++;
          continue;
        }
        const step = lines[j].match(/^      x-regulus-step-up:\s*(true|false)\s*$/);
        if (step) {
          op.stepUp = step[1] === "true";
          j++;
          continue;
        }
        const tok = lines[j].match(/^      x-regulus-tokens:\s*(true|false)\s*$/);
        if (tok) {
          op.tokens = tok[1] === "true";
          j++;
          continue;
        }
        j++;
      }
      ops.push(op);
      i = j;
      continue;
    }
    i++;
  }
  return ops;
}

export function ApiReference() {
  const t = useT();
  const [text, setText] = useState("");
  const [error, setError] = useState("");
  const [query, setQuery] = useState("");
  const [copied, setCopied] = useState("");

  useEffect(() => {
    const controller = new AbortController();
    fetch("/api/openapi.yaml", { credentials: "same-origin", signal: controller.signal })
      .then((r) => {
        if (!r.ok) throw new Error(String(r.status));
        return r.text();
      })
      .then(setText)
      .catch((e) => {
        if (e?.name !== "AbortError") setError(String(e));
      });
    return () => controller.abort();
  }, []);

  const ops = useMemo(() => parseOperations(text), [text]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return ops;
    return ops.filter((o) => {
      const hay = [o.method, o.path, ...o.permissions].join(" ").toLowerCase();
      return hay.includes(q);
    });
  }, [ops, query]);

  const copyCurl = useCallback((op: Operation) => {
    const base = window.location.origin;
    const token = "rgt_...";
    const lines = [`curl -sS -H 'Authorization: Bearer ${token}'`];
    if (op.method !== "GET") lines.push(`-X ${op.method}`);
    if (op.method !== "GET" && op.method !== "DELETE") {
      lines.push("-H 'Content-Type: application/json'");
      lines.push("-d '{}'");
    }
    lines.push(`${base}${op.path}`);
    const cmd = lines.join(" ");
    navigator.clipboard?.writeText(cmd).then(() => {
      setCopied(op.method + " " + op.path);
      window.setTimeout(() => setCopied(""), 1500);
    });
  }, []);

  return (
    <Card as="section" headingId="api-reference-heading" title={t("account.apiReference.title")}>
      <p>{t("account.apiReference.desc")}</p>
      <FieldLike label={t("account.apiReference.search")}>
        <Input value={query} onChange={(e) => setQuery(e.target.value)} />
      </FieldLike>
      {error && <p>{error}</p>}
      {!text && !error && <p>{t("account.loading")}</p>}
      {text && (
        <Table
          rows={filtered}
          rowKey={(o) => o.method + " " + o.path}
          columns={[
            { key: "method", header: "Method", render: (o) => o.method },
            { key: "path", header: "Path", className: "mono wrap", render: (o) => o.path },
            {
              key: "permission",
              header: "Permission",
              className: "wrap",
              render: (o) =>
                o.permissions.length === 0 ? (
                  <span className="hint">—</span>
                ) : (
                  o.permissions.map((p) => (
                    <Tag key={p} variant="redesign">
                      {p}
                    </Tag>
                  ))
                ),
            },
            {
              key: "flags",
              header: "Access",
              render: (o) => (
                <>
                  {o.stepUp && (
                    <Tag variant="redesign">{t("account.apiReference.needsPassword")}</Tag>
                  )}
                  {!o.tokens && (
                    <Tag variant="redesign">{t("account.apiReference.notForTokens")}</Tag>
                  )}
                  {!o.stepUp && o.tokens && <span className="hint">token OK</span>}
                </>
              ),
            },
            {
              key: "curl",
              header: "",
              render: (o) => (
                <Button onClick={() => copyCurl(o)}>
                  {copied === o.method + " " + o.path
                    ? t("account.apiReference.copied")
                    : t("account.apiReference.copyCurl")}
                </Button>
              ),
            },
          ]}
        />
      )}
    </Card>
  );
}

// Small wrapper to keep the search field labelled without importing Field typing.
function FieldLike({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <label className="field">
      <span>{label}</span>
      {children}
    </label>
  );
}
