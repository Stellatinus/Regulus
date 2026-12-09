import { useEffect, useRef } from "react";
import { type StorePlugin, type StoreVersion } from "../api";
import { useT } from "../i18n";
import { Button, StatusBadge } from "../components";
import { Action, needsOf, offered } from "./logic";

// ActionConfirm is what a card's button asks before it acts: the permissions
// and the needs of the version about to be installed, or the removal. It
// shows what the description page shows, so the card is never a way around it.
export function ActionConfirm({ plugin: p, action, onCancel, onConfirm }: { plugin: StorePlugin; action: Action; onCancel: () => void; onConfirm: () => void }) {
  const t = useT();
  const ref = useRef<HTMLDialogElement>(null);
  const v = offered(p);
  useEffect(() => {
    const d = ref.current;
    if (d && typeof d.showModal === "function" && !d.open) d.showModal();
    else if (d && !d.open) d.setAttribute("open", "");
  }, []);
  const needs = needsOf(v);
  const remove = action === "remove";
  return (
    <dialog ref={ref} className="store-detail" role="alertdialog" aria-labelledby="store-action-title" onClose={onCancel} onCancel={onCancel}>
      {remove ? (
        <>
          <h3 id="store-action-title" className="catalog-name">
            {t("store.confirmRemove.title", { name: p.name })}
          </h3>
          <p className="catalog-desc">{t("store.confirmRemove.body", { name: p.name })}</p>
        </>
      ) : (
        <>
          <h3 id="store-action-title" className="catalog-name">
            {t(action === "update" ? "store.confirmUpdate.title" : "store.confirmInstall.title", { name: p.name, version: v?.version ?? "" })}
          </h3>
          <PermissionsAndNeeds version={v} needs={needs} />
        </>
      )}
      <div className="store-detail-actions">
        <Button className="install-btn" onClick={onCancel}>
          {t("store.confirmRemove.no")}
        </Button>
        <Button className={`install-btn${remove ? " danger-ghost" : ""}`} onClick={onConfirm}>
          {remove ? t("store.confirmRemove.yes", { name: p.name }) : t(action === "update" ? "store.confirmUpdate.yes" : "store.confirmInstall.yes", { name: p.name })}
        </Button>
      </div>
    </dialog>
  );
}

// PermissionsAndNeeds is what a version asks for, shown before it is installed:
// the permissions it takes and the capabilities it needs, in the design's
// prerequisite block.
export function PermissionsAndNeeds({ version: v, needs }: { version: StoreVersion | undefined; needs: ReturnType<typeof needsOf> }) {
  const t = useT();
  return (
    <>
      <div className="prereq-block">
        <span className="prereq-label">{t("store.detail.permissions")}</span>
        <p className="store-note-inline">{t("store.detail.permissionsNote")}</p>
        {v?.permissions && v.permissions.length > 0 ? (
          <ul className="plain">
            {v.permissions.map((perm) => (
              <li key={perm.id}>
                <StatusBadge variant="tag" as="code">{perm.id}</StatusBadge> {perm.description}
              </li>
            ))}
          </ul>
        ) : (
          <p className="store-note-inline">{t("store.detail.noPermissions")}</p>
        )}
      </div>
      <div className="prereq-block">
        <span className="prereq-label">{t("store.detail.needs")}</span>
        {needs.length === 0 ? (
          <p className="store-note-inline">{t("store.detail.none")}</p>
        ) : (
          <div className="prereq-pills">
            {needs.map((n) => (
              <StatusBadge key={n.capability} variant="tag">
                {n.optional ? t("store.detail.needsOptional", { capability: n.capability }) : n.capability}
              </StatusBadge>
            ))}
          </div>
        )}
      </div>
    </>
  );
}
