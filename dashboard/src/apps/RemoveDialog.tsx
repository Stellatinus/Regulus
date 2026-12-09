import { useState } from "react";
import { type AppsApp } from "../api";
import { useT } from "../i18n";
import { Button, Modal, Field, Input, Radio } from "../components";

export function RemoveDialog({ app, onClose, onYes }: { app: AppsApp; onClose: () => void; onYes: (deleteData: boolean) => void }) {
  const t = useT();
  const [del, setDel] = useState(false);
  const [typed, setTyped] = useState("");
  const ok = !del || typed === app.id;
  return (
    <Modal labelId="apps-remove-title" onClose={onClose}>
      <h3 id="apps-remove-title">{t("apps.remove.title", { name: app.title || app.id })}</h3>
      <p>{t("apps.remove.body")}</p>
      <Radio name="apps-data" checked={!del} onChange={() => setDel(false)} label={t("apps.remove.keep", { name: app.id })} />
      <Radio name="apps-data" checked={del} onChange={() => setDel(true)} label={t("apps.remove.delete")} />
      {del && (
        <Field label={t("apps.remove.type", { name: app.id })}>
          <Input value={typed} onChange={(e) => setTyped(e.target.value)} spellCheck={false} autoComplete="off" />
        </Field>
      )}
      <div className="dialog-actions">
        <Button variant="danger-solid" disabled={!ok} onClick={() => onYes(del)}>
          {t("apps.remove.yes")}
        </Button>
        <Button onClick={onClose}>
          {t("apps.remove.cancel")}
        </Button>
      </div>
    </Modal>
  );
}
