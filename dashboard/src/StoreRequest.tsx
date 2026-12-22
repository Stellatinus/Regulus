import { useMemo, useState } from "react";
import { useT } from "./i18n";
import { Button, Checkbox, DetailsDialog, Hint, Text, Notice } from "./components";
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
    <DetailsDialog
      title={t("apps.store.title", { name: meta.id })}
      description={t("apps.store.subtitle", { repo: STORE_REPO })}
      onClose={onClose}
      className="issue-modal"
      footer={
        <>
          <Button variant="action" onClick={onClose}>
            {t("apps.store.cancel")}
          </Button>
          <Button variant="action" onClick={() => void copy()}>
            {t("apps.store.copy")}
          </Button>
          <Button variant="cta" onClick={open}>
            {t("apps.store.open")}
          </Button>
        </>
      }
    >
      <div className="issue-body">
        <div>
          <Text className="form-label block" mb={8}>
            {t("apps.store.pick")}
          </Text>
          {fields.length === 0 ? (
            <Text as="p" tone="muted">{t("apps.store.noFields")}</Text>
          ) : (
            <div className="issue-list">
              {fields.map((f) => (
                <div key={f.id} className="setting-row">
                  <Text mono size={12} breakAll>
                    {f.kind.toUpperCase()} · {f.key} = {f.private ? "••••••••" : f.value || t("apps.store.empty")}
                  </Text>
                  <Checkbox labelClassName="personal-flag" checked={f.private} aria-label={t("apps.store.flag", { name: f.key })} onChange={(e) => toggle(f.id, e.target.checked)} label={t("apps.store.flagLabel")} />
                </div>
              ))}
            </div>
          )}
          <Hint>{t("apps.store.descriptionsNote")}</Hint>
        </div>
        <div>
          <Text className="form-label block" mb={6}>
            {t("apps.store.preview", { mark: PRIVATE_MARK })}
          </Text>
          <Text as="pre" className="console-box" aria-label={t("apps.store.previewLabel")} maxHeight={220}>
            {text.body}
          </Text>
        </div>
        {text.tooLong && <Notice kind="info" box as="p" role="note">{t("apps.store.tooLong")}</Notice>}
        <Notice kind="info" box as="p" role="note" flush>
          {t("apps.store.sendsNothing")}
        </Notice>
        {copied && <p role="status" className="hint">{t("apps.store.copied")}</p>}
      </div>
    </DetailsDialog>
  );
}
