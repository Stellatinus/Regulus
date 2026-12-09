import { useState } from "react";
import { type AppsApp } from "../api";
import { useT } from "../i18n";
import { Dialog, Field, Input, Radio } from "../components";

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
      <Radio name="apps-data" checked={!del} onChange={() => setDel(false)} label={t("apps.remove.keep", { name: app.id })} />
      <Radio name="apps-data" checked={del} onChange={() => setDel(true)} label={t("apps.remove.delete")} />
      {del && (
        <Field label={t("apps.remove.type", { name: app.id })}>
          <Input value={typed} onChange={(e) => setTyped(e.target.value)} spellCheck={false} autoComplete="off" />
        </Field>
      )}
    </Dialog>
  );
}
