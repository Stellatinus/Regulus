import { useMemo, useState } from "react";
import { useT } from "./i18n";
import { Modal } from "./components";
import { buildStoreRequest, initialPrivate, PRIVATE_MARK, STORE_REPO, type AutomatedMeta } from "./automatedApps";

// The dialog of "Request to add it to the Store" (#813), as design V4 draws
// "Proponi al Regulus Store": every setting with a checkbox for private
// information, a preview of the text, and the buttons. Regulus sends nothing: the
// button copies the formatted text and opens GitHub's new-issue page of the
// Store's repository, where the person submits it with their own account.
// Opening the issue by itself is a later step (#814).

export function StoreRequestDialog({ meta, onClose }: { meta: AutomatedMeta; onClose: () => void }) {
  const t = useT();
  // The flags start where the person left them, plus what looks private.
  const [fields, setFields] = useState(() => meta.fields.map((f) => ({ ...f, private: initialPrivate(f) })));
  const [copied, setCopied] = useState(false);
  const text = useMemo(() => buildStoreRequest({ ...meta, fields }), [meta, fields]);

  const toggle = (id: string, on: boolean) => {
    setCopied(false);
    setFields((list) => list.map((f) => (f.id === id ? { ...f, private: on } : f)));
  };

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(text.body);
      setCopied(true);
    } catch {
      setCopied(false);
    }
  };
  const open = () => {
    void copy();
    window.open(text.url, "_blank", "noopener,noreferrer");
  };

  return (
    <Modal labelId="store-request-title" onClose={onClose} className="issue-modal">
      <div className="issue-head">
        <div>
          <h3 id="store-request-title">{t("apps.store.title", { name: meta.id })}</h3>
          <p>{t("apps.store.subtitle", { repo: STORE_REPO })}</p>
        </div>
        <button type="button" className="action-btn" aria-label={t("apps.store.close")} onClick={onClose}>
          ✕
        </button>
      </div>
      <div className="issue-body">
        <div>
          <span className="form-label" style={{ display: "block", marginBottom: 8 }}>
            {t("apps.store.pick")}
          </span>
          {fields.length === 0 ? (
            <p className="muted">{t("apps.store.noFields")}</p>
          ) : (
            <div className="issue-list">
              {fields.map((f) => (
                <label key={f.id} className="setting-row">
                  <span className="mono" style={{ fontSize: 12, overflowWrap: "anywhere" }}>
                    {f.kind.toUpperCase()} · {f.key} = {f.private ? "••••••••" : f.value || t("apps.store.empty")}
                  </span>
                  <span className="personal-flag">
                    <input type="checkbox" checked={f.private} aria-label={t("apps.store.flag", { name: f.key })} onChange={(e) => toggle(f.id, e.target.checked)} /> {t("apps.store.flagLabel")}
                  </span>
                </label>
              ))}
            </div>
          )}
          <p className="hint">{t("apps.store.descriptionsNote")}</p>
        </div>
        <div>
          <span className="form-label" style={{ display: "block", marginBottom: 6 }}>
            {t("apps.store.preview", { mark: PRIVATE_MARK })}
          </span>
          <pre className="console-box" aria-label={t("apps.store.previewLabel")} style={{ maxHeight: 220 }}>
            {text.body}
          </pre>
        </div>
        {text.tooLong && <p role="note" className="notice">{t("apps.store.tooLong")}</p>}
        <p role="note" className="notice" style={{ margin: 0 }}>
          {t("apps.store.sendsNothing")}
        </p>
        {copied && <p role="status" className="hint">{t("apps.store.copied")}</p>}
        <div style={{ display: "flex", justifyContent: "flex-end", gap: 8, flexWrap: "wrap" }}>
          <button type="button" className="action-btn" onClick={onClose}>
            {t("apps.store.cancel")}
          </button>
          <button type="button" className="action-btn" onClick={() => void copy()}>
            {t("apps.store.copy")}
          </button>
          <button type="button" className="primary-cta-btn" onClick={open}>
            {t("apps.store.open")}
          </button>
        </div>
      </div>
    </Modal>
  );
}
