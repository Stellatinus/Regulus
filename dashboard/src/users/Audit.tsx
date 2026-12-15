import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { fetchAudit, type AuditEntry, type AuditQuery } from "../api";
import { formatAgo } from "../format";
import { auditEntryDetail, eventText, eventsWithText } from "../hubTexts";
import { AUDIT_GROUPS, type AuditGroup } from "../auditGroups";
import { useT } from "../i18n";
import { Button, Notice, Table, Input, Select, Field } from "../components";
import type { MessageKey } from "../i18n";
import { errorMessage, useApiList } from "../useApiList";

const GROUP_LABEL: Record<AuditGroup, MessageKey> = {
  security: "users.auditGroup.security",
  nodes: "users.auditGroup.nodes",
  accounts: "users.auditGroup.accounts",
  plugins: "users.auditGroup.plugins",
  other: "users.auditGroup.other",
};

// Audit is Recent activity: a toolbar (search, refresh, filter), the chips of
// the event groups and the entries. The hub's API cannot filter yet, so the
// search and the filters work on the entries loaded (the last 100); #514 says
// the server side is a separate issue.
// AUDIT_PAGE is how many entries one request asks for.
const AUDIT_PAGE = 100;

export function Audit() {
  const t = useT();
  const [search, setSearch] = useState(() => {
    const q = window.location.hash.split("?")[1];
    return q ? new URLSearchParams(q).get("q") ?? "" : "";
  });
  const [account, setAccount] = useState("");
  const [group, setGroup] = useState<AuditGroup | "all">("all");
  // The hub searches and filters every entry it keeps (#565); the text is sent
  // once typing pauses.
  const [needle, setNeedle] = useState("");
  useEffect(() => {
    const id = window.setTimeout(() => setNeedle(search.trim()), 300);
    return () => window.clearTimeout(id);
  }, [search]);
  const query = useMemo<AuditQuery>(
    () => ({
      actor: account || undefined,
      group: group === "all" ? undefined : group,
      q: needle || undefined,
      // The hub knows English event names only: the events whose text in this language contains the search go with it (#654).
      events: needle ? eventsWithText(t, needle) : undefined,
    }),
    [account, group, needle, t],
  );
  const load = useCallback((signal: AbortSignal) => fetchAudit(AUDIT_PAGE, signal, query), [query]);
  const plain = !query.actor && !query.group && !query.q && !query.events?.length;
  const [entries, reload] = useApiList(load, plain ? "audit" : undefined);
  // Older pages, appended by "Load more". They belong to the first page that
  // preceded them (`base`) and count for nothing once a new query or a refresh
  // replaces it.
  const [olderState, setOlder] = useState<{ base: unknown; items: AuditEntry[]; done: boolean; busy: boolean; error: string }>({
    base: null,
    items: [],
    done: false,
    busy: false,
    error: "",
  });
  const older = olderState.base === entries ? olderState : { base: entries, items: [], done: false, busy: false, error: "" };
  const [filterOpen, setFilterOpen] = useState(false);
  const filterWrapper = useRef<HTMLDivElement>(null);
  const filterButton = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    if (!filterOpen) return;
    const onDown = (e: MouseEvent) => {
      if (filterWrapper.current && !filterWrapper.current.contains(e.target as Node)) setFilterOpen(false);
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        setFilterOpen(false);
        filterButton.current?.focus();
      }
    };
    document.addEventListener("mousedown", onDown);
    window.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDown);
      window.removeEventListener("keydown", onKey);
    };
  }, [filterOpen]);

  const items = useMemo(() => (entries.kind === "ready" ? [...entries.items, ...older.items] : []), [entries, older.items]);
  // The accounts offered are the ones seen so far: they are kept while a
  // filter narrows the list, or the chosen account would be the only one left.
  const [seen, setSeen] = useState<string[]>([]);
  const unseen = [...items.map((a) => a.actor), account].filter((a) => a && !seen.includes(a));
  if (unseen.length > 0) setSeen([...seen, ...new Set(unseen)]);
  const accounts = useMemo(() => [...seen].sort((x, y) => x.localeCompare(y)), [seen]);
  const groups = AUDIT_GROUPS;
  const active = (account ? 1 : 0) + (group !== "all" ? 1 : 0);
  const shown = items;
  const canLoadMore = entries.kind === "ready" && !older.done && items.length > 0 && items.length % AUDIT_PAGE === 0;
  const loadMore = () => {
    const last = items[items.length - 1];
    if (!last) return;
    const base = entries;
    const mine = (o: typeof olderState) => (o.base === base ? o : { base, items: [], done: false, busy: false, error: "" });
    setOlder((o) => ({ ...mine(o), busy: true, error: "" }));
    fetchAudit(AUDIT_PAGE, undefined, { ...query, before: last.id }).then(
      (page) => setOlder((o) => ({ base, items: [...mine(o).items, ...page], done: page.length < AUDIT_PAGE, busy: false, error: "" })),
      (err: unknown) => setOlder((o) => ({ ...mine(o), busy: false, error: errorMessage(err) })),
    );
  };
  const clear = () => {
    setAccount("");
    setGroup("all");
  };

  return (
    // The Admin tab above the page already says "Recent activity": no heading
    // here, or the same text would show twice. The section keeps the name for
    // screen readers.
    <section aria-label={t("users.audit.title")} className="panel">
      <div className="control-bar audit-bar">
        <div className="search-box">
          <span className="search-icon" aria-hidden="true">
            <svg width="16" height="16" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" focusable="false">
              <circle cx="9" cy="9" r="5.5" />
              <path d="M13.5 13.5L17 17" />
            </svg>
          </span>
          <Input
            className="search-input"
            type="search"
            role="searchbox"
            aria-label={t("users.audit.search")}
            placeholder={t("users.audit.search")}
            autoComplete="off"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
          />
        </div>
        <div className="control-actions">
          <Button className="icon-btn square-btn" aria-label={t("users.audit.refresh")} title={t("users.audit.refresh")} onClick={reload}>
            <svg width="16" height="16" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false">
              <path d="M16.5 8A6.5 6.5 0 0 0 5 5.6L3.5 7.2M3.5 3.5v3.7h3.7" />
              <path d="M3.5 12A6.5 6.5 0 0 0 15 14.4l1.5-1.6M16.5 16.5v-3.7h-3.7" />
            </svg>
          </Button>
          <div className="filter-wrapper" ref={filterWrapper}>
            <Button
              ref={filterButton}
              className={`icon-btn${filterOpen || active > 0 ? " active" : ""}`}
              aria-haspopup="true"
              aria-expanded={filterOpen}
              aria-controls={filterOpen ? "audit-filter" : undefined}
              title={t("users.audit.filterTitle")}
              onClick={() => setFilterOpen((v) => !v)}
            >
              <svg width="16" height="16" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" aria-hidden="true" focusable="false">
                <path d="M3.5 5.5h13M6 10h8M8.5 14.5h3" />
              </svg>
              <span className="filter-btn-label">{t("users.audit.filterButton")}</span>
              {active > 0 && (
                <span className="filter-badge" aria-label={t("users.audit.filtersActive", { count: active })}>
                  {active}
                </span>
              )}
            </Button>
            {filterOpen && (
              <div id="audit-filter" className="floating-menu filter-popover open" role="group" aria-label={t("users.audit.filterTitle")}>
                <Field label={t("users.audit.account")}>
                  <Select value={account} onChange={(e) => setAccount(e.target.value)}
                    options={[
                      { value: "", label: t("users.audit.allAccounts") },
                      ...accounts.map((a) => ({ value: a, label: a })),
                    ]}
                  />
                </Field>
                <Field label={t("users.audit.group")}>
                  <Select value={group} onChange={(e) => setGroup(e.target.value as AuditGroup | "all")}
                    options={[
                      { value: "all", label: t("users.audit.groupAll") },
                      ...groups.map((g) => ({ value: g, label: t(GROUP_LABEL[g]) })),
                    ]}
                  />
                </Field>
                {active > 0 && (
                  <Button className="popover-reset-btn" onClick={clear}>
                    {t("users.audit.clearFilters")}
                  </Button>
                )}
              </div>
            )}
          </div>
        </div>
      </div>
      {groups.length > 0 && (
        <div className="store-cat-pills audit-chips" role="group" aria-label={t("users.audit.group")}>
          <Button className="filter-chip" aria-pressed={group === "all"} onClick={() => setGroup("all")}>
            {t("users.audit.groupAll")}
          </Button>
          {groups.map((g) => (
            <Button key={g} className="filter-chip" aria-pressed={group === g} onClick={() => setGroup(g)}>
              {t(GROUP_LABEL[g])}
            </Button>
          ))}
        </div>
      )}
      {entries.kind === "loading" && <p>{t("users.loading")}</p>}
      {entries.kind === "error" && <Notice kind="error">{t("users.audit.loadFailed", { message: entries.message })}</Notice>}
      {entries.kind === "ready" && entries.items.length === 0 && !(account || group !== "all" || needle) && <p>{t("users.audit.empty")}</p>}
      {entries.kind === "ready" && entries.items.length === 0 && (account || group !== "all" || needle) && <p>{t("users.audit.noMatch")}</p>}
      {entries.kind === "ready" && shown.length > 0 && (
        <Table
          rows={shown}
          rowKey={(a) => String(a.id)}
          columns={[
            { key: "when", header: t("users.audit.when"), render: (a) => formatAgo(a.at, undefined, t) },
            { key: "who", header: t("users.audit.who"), render: (a) => a.actor || "–" },
            { key: "event", header: t("users.audit.event"), render: (a) => eventText(t, a.event) },
            { key: "target", header: t("users.audit.target"), render: (a) => a.target || "–" },
            { key: "from", header: t("users.audit.from"), className: "mono", render: (a) => a.remote || "–" },
            { key: "detail", header: t("users.audit.detail"), className: "wrap", render: (a) => (a.detail ? auditEntryDetail(t, a) : "–") },
          ]}
        />
      )}
      {older.error && <Notice kind="error">{t("users.audit.loadFailed", { message: older.error })}</Notice>}
      {canLoadMore && (
        <p>
          <Button className="btn" disabled={older.busy} onClick={loadMore}>
            {older.busy ? t("users.audit.loadingMore") : t("users.audit.loadMore")}
          </Button>
        </p>
      )}
    </section>
  );
}
