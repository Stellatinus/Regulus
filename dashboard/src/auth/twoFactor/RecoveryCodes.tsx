import { useState } from "react";
import { Button, Checkbox, copyText } from "../../components";
import { useT } from "../../i18n";

// RecoveryCodes shows the codes once. They are the way back in when the phone
// is lost, so the user has to say they saved them before going on.
export function RecoveryCodes({ codes, onDone }: { codes: string[]; onDone: () => void }) {
  const t = useT();
  const [saved, setSaved] = useState(false);
  const [copied, setCopied] = useState(false);
  const text = codes.join("\n");

  const [manual, setManual] = useState(false);
  const copy = () => {
    void copyText(text).then((ok) => {
      setCopied(ok);
      setManual(!ok);
    });
  };
  const download = () => {
    const url = URL.createObjectURL(new Blob([`${t("account.recovery.fileHeader")}\n\n${text}\n`], { type: "text/plain" }));
    const a = document.createElement("a");
    a.href = url;
    a.download = "regulus-recovery-codes.txt";
    a.click();
    URL.revokeObjectURL(url);
  };

  return (
    <div role="status" aria-label={t("account.recovery.label")}>
      <p>
        <strong>{t("account.recovery.saveNow")}</strong> {t("account.recovery.explain")}
      </p>
      <ul className="recovery-codes">
        {codes.map((c) => (
          <li key={c}>
            <code>{c}</code>
          </li>
        ))}
      </ul>
      <p className="row-actions">
        <Button onClick={copy}>
          {copied ? t("account.recovery.copied") : t("account.recovery.copy")}
        </Button>
        <Button onClick={download}>
          {t("account.recovery.download")}
        </Button>
      </p>
      {manual && (
        <p role="status" className="hint">
          {t("ui.copyManual")}
        </p>
      )}
      <Checkbox variant="check" label={t("account.recovery.saved")} checked={saved} onChange={(e) => setSaved(e.target.checked)} />
      <Button disabled={!saved} onClick={onDone}>
        {t("account.recovery.done")}
      </Button>
    </div>
  );
}
