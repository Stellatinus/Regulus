import { useEffect, useState } from "react";
import { applyAppSettings, fetchAppSettings, type AppSettingsView } from "../api";
import { Dialog, Field, Hint, Input, Notice, Stack, Text } from "../components";
import { useLanguage, useT } from "../i18n";

export interface AppSettingsDialogProps {
  appId: string;
  appName: string;
  node?: string;
  onClose: () => void;
  onSaved: () => void;
}

export function AppSettingsDialog({
  appId,
  appName,
  node,
  onClose,
  onSaved,
}: AppSettingsDialogProps) {
  const t = useT();
  const { lang } = useLanguage();
  const [view, setView] = useState<AppSettingsView | null>(null);
  const [values, setValues] = useState<Record<string, string>>({});
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);

  useEffect(() => {
    const ac = new AbortController();
    fetchAppSettings(appId, node, ac.signal)
      .then((res) => {
        setView(res);
        const init: Record<string, string> = {};
        for (const f of res.fields) {
          init[f.id] = f.type === "secret" ? "" : (f.value ?? "");
        }
        setValues(init);
      })
      .catch((e) => {
        if (!ac.signal.aborted) {
          setErr(e instanceof Error ? e.message : String(e));
        }
      });
    return () => ac.abort();
  }, [appId, node]);

  const recreatePending =
    view?.fields.some((f) => {
      if (!f.requires_recreate) return false;
      if (f.type === "secret") return (values[f.id] ?? "").trim() !== "";
      return (values[f.id] ?? "") !== (f.value ?? "");
    }) ?? false;

  async function handleSave() {
    setBusy(true);
    setErr(null);
    try {
      await applyAppSettings(appId, values, node);
      onSaved();
      onClose();
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Dialog
      title={t("apps.settings.title", { name: appName })}
      onClose={onClose}
      onConfirm={handleSave}
      submitLabel={t("apps.settings.save")}
      cancelLabel={t("apps.settings.cancel")}
      submitDisabled={!view || view.fields.length === 0}
      busy={busy}
      error={err}
    >
      <Stack gap={3}>
        {view && view.fields.length === 0 && (
          <Text tone="muted">{t("apps.settings.empty")}</Text>
        )}
        {view?.fields.map((f) => {
          const label = lang === "it" && f.label_it ? f.label_it : f.label_en;
          return (
            <Field key={f.id} label={label}>
              <Input
                type={f.type === "secret" ? "password" : f.type === "port" ? "number" : "text"}
                value={values[f.id] ?? ""}
                onChange={(e) => setValues((prev) => ({ ...prev, [f.id]: e.target.value }))}
                autoComplete="off"
              />
              {f.type === "secret" && f.secret_set && (
                <Hint>{t("apps.settings.secretSet")}</Hint>
              )}
            </Field>
          );
        })}
        {recreatePending && (
          <Notice box kind="warn">
            {t("apps.settings.recreateWarning")}
          </Notice>
        )}
      </Stack>
    </Dialog>
  );
}
