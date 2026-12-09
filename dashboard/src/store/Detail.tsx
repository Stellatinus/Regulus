import { useEffect, useRef, useState } from "react";
import { diagnoseStorePlugin, type StoreDiagnosis, type StoreProgress, type StorePlugin } from "../api";
import { useT, type MessageKey } from "../i18n";
import { Button, StatusBadge } from "../components";
import { PermissionsAndNeeds } from "./ActionConfirm";
import { ActionStatus } from "./ActionStatus";
import { CatalogIcon, Channel } from "./PluginCard";
import { storeErrorText } from "./errors";
import { Action, ActionNotice, Working, hasUpdate, needsOf, offered } from "./logic";

export function Detail({
  plugin: p,
  canInstall,
  working,
  notice,
  progress,
  repairFirst,
  onRun,
  onClose,
}: {
  plugin: StorePlugin;
  canInstall: boolean;
  working: Working | null;
  notice: ActionNotice | null;
  progress: StoreProgress | null;
  repairFirst: boolean;
  onRun: (p: StorePlugin, action: Action, version?: string) => Promise<void>;
  onClose: () => void;
}) {
  const t = useT();
  const ref = useRef<HTMLDialogElement>(null);
  const [confirmRemove, setConfirmRemove] = useState(false);
  // Repair (#573) first says what is wrong, and changes nothing until asked.
  const [repair, setRepair] = useState<{ state: "checking" } | { state: "ready"; diagnosis: StoreDiagnosis } | { state: "error"; message: string } | null>(
    repairFirst ? { state: "checking" } : null,
  );
  const v = offered(p);
  const busy = working !== null;
  useEffect(() => {
    const d = ref.current;
    if (d && typeof d.showModal === "function" && !d.open) d.showModal();
    else if (d && !d.open) d.setAttribute("open", "");
  }, []);

  const diagnose = () =>
    diagnoseStorePlugin(p.id).then(
      (diagnosis) => setRepair({ state: "ready", diagnosis }),
      (err: unknown) => setRepair({ state: "error", message: storeErrorText(t, err) }),
    );
  const startRepair = () => {
    setRepair({ state: "checking" });
    void diagnose();
  };

  useEffect(() => {
    if (repairFirst) void diagnose();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const needs = needsOf(v);
  return (
    <dialog ref={ref} className="store-detail" aria-labelledby="store-detail-title" onClose={onClose} onCancel={onClose}>
      <div className="catalog-head">
        <div className="catalog-identity">
          <CatalogIcon plugin={p} />
          <div>
            <h3 id="store-detail-title" className="catalog-name">
              {p.name}
            </h3>
            <div className="catalog-sub">
              {t("store.card.from", { source: p.source })} · {p.id}
            </div>
          </div>
        </div>
        {v && <Channel channel={v.channel} />}
      </div>
      {p.description && <p className="catalog-desc">{p.description}</p>}
      {p.homepage && (
        <p className="store-note-inline" style={{ marginTop: 8 }}>
          <a href={p.homepage} target="_blank" rel="noreferrer noopener">
            {t("store.detail.homepage")}
          </a>
        </p>
      )}

      <PermissionsAndNeeds version={v} needs={needs} />
      <div className="prereq-block">
        <span className="prereq-label">{t("store.detail.provides")}</span>
        {v?.provides && v.provides.length > 0 ? (
          <div className="prereq-pills">
            {v.provides.map((x) => (
              <StatusBadge key={x} variant="tag">
                {x}
              </StatusBadge>
            ))}
          </div>
        ) : (
          <p className="store-note-inline">{t("store.detail.none")}</p>
        )}
      </div>

      <div className="prereq-block">
        <span className="prereq-label">{t("store.detail.versions")}</span>
        <div className="specs-panel">
          {p.versions.map((ver) => (
            <div key={ver.version} className={`spec-row${ver.compatible && !ver.yanked ? "" : " incompatible"}`} aria-disabled={!ver.compatible || ver.yanked}>
              <span className="spec-key">
                <strong className="mono">{ver.version}</strong> <Channel channel={ver.channel} />
              </span>
              <span className="spec-val">
                {ver.yanked && <>{t("store.detail.yanked")}</>}
                {!ver.compatible && (ver.incompatible_reason ? t("store.detail.incompatible", { reason: ver.incompatible_reason }) : t("store.detail.incompatibleNoReason"))}
              </span>
            </div>
          ))}
        </div>
      </div>

      <ActionStatus working={working} notice={notice} progress={progress} />
      {confirmRemove && p.installed && (
        <div role="alertdialog" aria-labelledby="store-remove-title" className="update-card">
          <h4 id="store-remove-title" className="update-title">
            {t("store.confirmRemove.title", { name: p.name })}
          </h4>
          <p className="update-desc">{t("store.confirmRemove.body", { name: p.name })}</p>
          <div className="store-detail-actions">
            <Button className="install-btn" onClick={() => setConfirmRemove(false)} disabled={busy}>
              {t("store.confirmRemove.no")}
            </Button>
            <Button
              className="install-btn danger-ghost"
              disabled={busy}
              onClick={() => {
                setConfirmRemove(false);
                void onRun(p, "remove");
              }}
            >
              {t("store.confirmRemove.yes", { name: p.name })}
            </Button>
          </div>
        </div>
      )}
      {repair && (
        <div role="alertdialog" aria-labelledby="store-repair-title" className="update-card">
          <h4 id="store-repair-title" className="update-title">
            {t("store.confirmRepair.title", { name: p.name })}
          </h4>
          {repair.state === "checking" && (
            <p role="status" className="update-desc">
              {t("store.confirmRepair.checking")}
            </p>
          )}
          {repair.state === "error" && (
            <p role="alert" className="update-desc">
              {t("store.confirmRepair.failed", { name: p.name, message: repair.message })}
            </p>
          )}
          {repair.state === "ready" &&
            (repair.diagnosis.findings.length === 0 ? (
              <p className="update-desc">{t("store.confirmRepair.healthy", { name: p.name })}</p>
            ) : (
              <>
                <p className="update-desc">{t("store.confirmRepair.found")}</p>
                <ul className="plain" style={{ marginTop: 8 }}>
                  {repair.diagnosis.findings.map((f) => (
                    <li key={f.code}>{t(`store.finding.${f.code}` as MessageKey)}</li>
                  ))}
                </ul>
                <p className="update-desc">{t("store.confirmRepair.body")}</p>
              </>
            ))}
          <div className="store-detail-actions">
            <Button className="install-btn" onClick={() => setRepair(null)} disabled={busy}>
              {t("store.confirmRemove.no")}
            </Button>
            {repair.state === "ready" && repair.diagnosis.findings.some((f) => f.code !== "hand_installed") && (
              <Button
                className="install-btn"
                disabled={busy}
                onClick={() => {
                  setRepair(null);
                  void onRun(p, "repair");
                }}
              >
                {t("store.confirmRepair.yes", { name: p.name })}
              </Button>
            )}
          </div>
        </div>
      )}
      <div className="store-detail-actions">
        <Button className="install-btn" onClick={onClose}>
          {t("store.detail.close")}
        </Button>
        {p.installed && (
          <Button className="install-btn" disabled={!canInstall || busy} onClick={startRepair}>
            {working?.action === "repair" && working.id === p.id ? t("store.repairing") : t("store.repair")}
          </Button>
        )}
        {p.installed && (
          <Button className="install-btn danger-ghost" disabled={!canInstall || busy} onClick={() => setConfirmRemove(true)}>
            {working?.action === "remove" && working.id === p.id ? t("store.removing") : t("store.remove")}
          </Button>
        )}
        {p.installed ? (
          hasUpdate(p) && v ? (
            <Button className="install-btn" disabled={!canInstall || busy} aria-busy={busy} onClick={() => void onRun(p, "update", v.version)}>
              {working?.action === "update" && working.id === p.id ? t("store.updating") : t("store.updateTo", { version: v.version })}
            </Button>
          ) : null
        ) : (
          <Button className="install-btn" disabled={!canInstall || !v || busy} aria-busy={busy} onClick={() => v && void onRun(p, "install", v.version)}>
            {working?.action === "install" && working.id === p.id ? t("store.installing") : v ? t("store.installVersion", { version: v.version }) : t("store.install")}
          </Button>
        )}
      </div>
    </dialog>
  );
}
