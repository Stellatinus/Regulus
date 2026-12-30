import { useState } from "react";
import { type AppsApp } from "../api";
import { useT } from "../i18n";
import { Dialog, Field, Hint, Input, Radio } from "../components";

export function RemoveDialog({
  app,
  otherApps = [],
  onClose,
  onYes,
}: {
  app: AppsApp;
  otherApps?: AppsApp[];
  onClose: () => void;
  onYes: (deleteData: boolean) => void;
}) {
  const t = useT();
  const [del, setDel] = useState(false);
  const [typed, setTyped] = useState("");
  const ok = !del || typed.trim().toLowerCase() === app.id.toLowerCase();
  const volNames = Array.from(new Set((app.volumes ?? []).map((v) => v.source || v.target).filter(Boolean)));
  const usedElsewhere = new Set(otherApps.filter((x) => x.id !== app.id).flatMap((x) => x.images ?? []));
  const images = Array.from(new Set(app.images ?? []));
  const unusedImages = images.filter((i) => !usedElsewhere.has(i));
  const sharedImages = images.filter((i) => usedElsewhere.has(i));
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
      <Hint>{t("apps.remove.willDeleteAlways", { name: app.id })}</Hint>
      <Radio name="apps-data" checked={!del} onChange={() => setDel(false)} label={t("apps.remove.keep", { name: app.id })} />
      {!del && (
        <Hint>
          {volNames.length > 0 ? t("apps.remove.keptList", { volumes: volNames.join(", ") }) : t("apps.remove.keptListNoVolumes")}
        </Hint>
      )}
      <Radio name="apps-data" checked={del} onChange={() => setDel(true)} label={t("apps.remove.delete")} />
      {del && (
        <>
          <Hint>
            {volNames.length > 0
              ? t("apps.remove.deletedDataList", { name: app.id, volumes: volNames.join(", ") })
              : t("apps.remove.deletedDataNoVolumes", { name: app.id })}
          </Hint>
          {unusedImages.length > 0 && <Hint>{t("apps.remove.imagesUnused", { images: unusedImages.join(", ") })}</Hint>}
          {sharedImages.length > 0 && <Hint>{t("apps.remove.imagesShared", { images: sharedImages.join(", ") })}</Hint>}
          <Field label={t("apps.remove.type", { name: app.id })} labelCase="preserve">
            <Input value={typed} onChange={(e) => setTyped(e.target.value)} spellCheck={false} autoComplete="off" />
          </Field>
        </>
      )}
    </Dialog>
  );
}
