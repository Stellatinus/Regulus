import { type StoreSource } from "../api";
import { StatusBadge } from "../components";
import { formatAgo } from "../format";
import { useT, type MessageKey } from "../i18n";
import { sourceClass } from "./logic";

export function SourceList({ sources }: { sources: StoreSource[] }) {
  const t = useT();
  if (sources.length === 0) return null;
  return (
    <section className="store-sources" aria-label={t("store.sources")}>
      <div className="ws-section-head">
        <span className="ws-section-title">{t("store.sources")}</span>
      </div>
      <div className="specs-panel">
        {sources.map((s) => (
          <div key={s.name} className="spec-row store-source">
            <span className="spec-key">
              <strong>{s.name}</strong>
              <span className={`type-badge ${s.trust === "official" ? "plugin" : "automation"}`}>{t(`store.source.trust.${s.trust === "official" ? "official" : "custom"}` as MessageKey)}</span>
            </span>
            <span className="spec-val">
              {s.state === "ok" && s.issued_at && <span>{t("store.source.issued", { when: formatAgo(s.issued_at) })}</span>}
              <StatusBadge variant="pill" state={sourceClass[s.state] ?? "offline"} dot={false}>{t(`store.source.${s.state}` as MessageKey)}</StatusBadge>
            </span>
          </div>
        ))}
      </div>
      {sources
        .filter((s) => s.state !== "ok")
        .map((s) => (
          <p key={s.name} role="alert" className="offline-banner">
            {s.error && <>{s.error} </>}
            {t(s.state === "expired" ? "store.source.expiredHint" : "store.source.errorHint")}
          </p>
        ))}
    </section>
  );
}
