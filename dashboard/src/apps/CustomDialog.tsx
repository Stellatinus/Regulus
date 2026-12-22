import { useState } from "react";
import { checkCustomApp, installCustomApp, type AppsCheck } from "../api";
import { useT } from "../i18n";
import { Button, Dialog, Field, Input, Textarea, Text } from "../components";
import { APPS_ANSWER_DEADLINE_MS, appsErrorText, CheckResult, NAME_RE, NoAnswer, withDeadline } from "../AppsShared";

export function CustomDialog({ node, onClose, onInstalled }: { node: string; onClose: () => void; onInstalled: (name: string) => void }) {
  const t = useT();
  const [name, setName] = useState("");
  const [compose, setCompose] = useState("");
  const [checked, setChecked] = useState<{ name: string; compose: string; result: AppsCheck } | null>(null);
  const [working, setWorking] = useState<"check" | "install" | null>(null);
  const [error, setError] = useState<{ text: string; output: string } | null>(null);

  const fresh = checked !== null && checked.name === name && checked.compose === compose;
  const nameOK = NAME_RE.test(name);

  const check = async () => {
    setWorking("check");
    setError(null);
    try {
      setChecked({ name, compose, result: await checkCustomApp(name, compose, undefined, node) });
    } catch (err) {
      setError(appsErrorText(t, err));
    }
    setWorking(null);
  };
  const install = async () => {
    setWorking("install");
    setError(null);
    try {
      await withDeadline(installCustomApp(name, compose, node), APPS_ANSWER_DEADLINE_MS);
      onInstalled(name);
      return;
    } catch (err) {
      setError(err instanceof NoAnswer ? { text: t("apps.noAnswer"), output: "" } : appsErrorText(t, err));
    }
    setWorking(null);
  };

  const result = fresh ? checked.result : null;
  return (
    <Dialog
      title={t("apps.custom.title")}
      description={t("apps.custom.intro")}
      onClose={working ? () => undefined : onClose}
      className="apps-custom-dialog"
      error={
        error && (
          <div role="alert" className="notice error">
            <p>{error.text}</p>
            {error.output && (
              <details>
                <summary>{t("apps.error.output")}</summary>
                <Text as="pre" mono>{error.output}</Text>
              </details>
            )}
          </div>
        )
      }
      footer={
        <>
          <Button disabled={working !== null || !nameOK || compose.trim() === ""} aria-busy={working === "check"} onClick={() => void check()}>
            {working === "check" ? t("apps.custom.checking") : t("apps.custom.check")}
          </Button>
          <Button variant="primary" disabled={working !== null || !result?.ok} aria-busy={working === "install"} onClick={() => void install()}>
            {working === "install" ? t("apps.custom.installing") : t("apps.custom.install")}
          </Button>
          <Button disabled={working === "install"} onClick={onClose}>
            {t("apps.custom.cancel")}
          </Button>
        </>
      }
    >
      <Field label={t("apps.custom.name")}>
        <Input value={name} onChange={(e) => setName(e.target.value)} spellCheck={false} autoComplete="off" aria-describedby="apps-name-hint" disabled={working !== null} />
      </Field>
      <p id="apps-name-hint" className="hint">
        {t("apps.custom.nameHint")}
      </p>
      <Field label={t("apps.custom.compose")}>
        <Textarea mono rows={14} value={compose} onChange={(e) => setCompose(e.target.value)} spellCheck={false} disabled={working !== null} />
      </Field>
      {checked && !fresh && <p role="status" className="hint">{t("apps.custom.edited")}</p>}
      {result && <CheckResult t={t} result={result} />}
    </Dialog>
  );
}
