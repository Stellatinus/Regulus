import { useState } from "react";
import { type AppsApp } from "../api";
import { useT } from "../i18n";
import { Button, Modal } from "../components";

export function RemoveDialog({ app, onClose, onYes }: { app: AppsApp; onClose: () => void; onYes: (deleteData: boolean) => void }) {
  const t = useT();
  const [del, setDel] = useState(false);
  const [typed, setTyped] = useState("");
  const ok = !del || typed === app.id;
  return (
    <Modal labelId="apps-remove-title" onClose={onClose}>
      <h3 id="apps-remove-title">{t("apps.remove.title", { name: app.title || app.id })}</h3>
      <p>{t("apps.remove.body")}</p>
      <label>
        <input type="radio" name="apps-data" checked={!del} onChange={() => setDel(false)} /> {t("apps.remove.keep", { name: app.id })}
      </label>
      <label>
        <input type="radio" name="apps-data" checked={del} onChange={() => setDel(true)} /> {t("apps.remove.delete")}
      </label>
      {del && (
        <label>
          {t("apps.remove.type", { name: app.id })}
          <input value={typed} onChange={(e) => setTyped(e.target.value)} spellCheck={false} autoComplete="off" />
        </label>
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
