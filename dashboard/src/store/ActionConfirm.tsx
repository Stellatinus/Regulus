import { type StorePlugin, type StoreVersion } from "../api";
import { useLanguage, useT } from "../i18n";
import { Dialog, StatusBadge } from "../components";
import { Action, needsOf, offered, providersOf } from "./logic";

// ActionConfirm is what a card's button asks before it acts: the permissions
// and the needs of the version about to be installed, or the removal. It
// shows what the description page shows, so the card is never a way around it.
export function ActionConfirm({ plugin: p, action, onCancel, onConfirm }: { plugin: StorePlugin; action: Action; onCancel: () => void; onConfirm: () => void }) {
  const t = useT();
  const v = offered(p);
  const needs = needsOf(v);
  const remove = action === "remove";
  return (
    <Dialog
      title={remove ? t("store.confirmRemove.title", { name: p.name }) : t(action === "update" ? "store.confirmUpdate.title" : "store.confirmInstall.title", { name: p.name, version: v?.version ?? "" })}
      description={remove ? t("store.confirmRemove.body", { name: p.name }) : undefined}
      className="store-detail"
      role="alertdialog"
      onClose={onCancel}
      cancelLabel={t("store.confirmRemove.no")}
      danger={remove}
      submitLabel={remove ? t("store.confirmRemove.yes", { name: p.name }) : t(action === "update" ? "store.confirmUpdate.yes" : "store.confirmInstall.yes", { name: p.name })}
      onConfirm={onConfirm}
    >
      {!remove && <PermissionsAndNeeds version={v} needs={needs} />}
    </Dialog>
  );
}

// UnmetNeeds says which non-optional needs no installed plugin provides, and
// names the plugins of the catalog that offer them (#518).
export function UnmetNeeds({ needs, plugins }: { needs: string[]; plugins: StorePlugin[] }) {
  const t = useT();
  if (needs.length === 0) return null;
  return (
    <div className="prereq-block">
      <span className="prereq-label">{t("store.detail.unmet")}</span>
      <ul className="plain">
        {needs.map((capability) => {
          const providers = providersOf(capability, plugins).map((p) => p.name);
          return (
            <li key={capability}>
              {t("store.unmet.need", { capability })}{" "}
              {providers.length > 0 ? t("store.unmet.providers", { providers: providers.join(", ") }) : t("store.unmet.noProvider")}
            </li>
          );
        })}
      </ul>
    </div>
  );
}

// PermissionsAndNeeds is what a version asks for, shown before it is installed:
// the permissions it takes and the capabilities it needs, in the design's
// prerequisite block.
export function PermissionsAndNeeds({ version: v, needs }: { version: StoreVersion | undefined; needs: ReturnType<typeof needsOf> }) {
  const t = useT();
  const { lang } = useLanguage();
  return (
    <>
      <div className="prereq-block">
        <span className="prereq-label">{t("store.detail.permissions")}</span>
        <p className="store-note-inline">{t("store.detail.permissionsNote")}</p>
        {v?.permissions && v.permissions.length > 0 ? (
          <ul className="plain">
            {v.permissions.map((perm) => (
              <li key={perm.id}>
                <StatusBadge variant="tag" as="code">{perm.id}</StatusBadge>{" "}
                {lang === "it" && perm.description_i18n?.it ? perm.description_i18n.it : perm.description_i18n?.en || perm.description}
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
