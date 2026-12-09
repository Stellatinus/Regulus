import { useState } from "react";
import { type AppsApp } from "../api";
import { useT } from "../i18n";
import { Dialog } from "../components";

export function RemoveDialog({ app, onClose, onYes }: { app: AppsApp; onClose: () => void; onYes: (deleteData: boolean) => void }) {
  const t = useT();
  const [del, setDel] = useState(false);
  const [typed, setTyped] = useState("");
  const ok = !del || typed === app.id;
  return (
    <Dialog
      title={t("apps.remove.title", { name: app.title || app.id })}
      description={t("apps.remove.body")}
      onClose={onClose}
      cancelLabel={t("apps.remove.cancel")}
      danger="solid"
      submitLabel={t("apps.remove.yes")}
      submitDisabled={!ok}
      onConfirm={() => onYes(del)}
    >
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
    </Dialog>
  );
}
