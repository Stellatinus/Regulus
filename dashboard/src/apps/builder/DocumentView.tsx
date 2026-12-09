import type { AutomatedRender } from "../../api";
import { useT } from "../../i18n";
import { Textarea } from "../../components";

// The single-document view: the Compose file the hub renders from the values.
export function DocumentView({ incomplete, doc, rendering }: { incomplete: boolean; doc: AutomatedRender | null; rendering: boolean }) {
  const t = useT();
  return (
    <>
      <div>
        <strong style={{ fontSize: 13.5 }}>{t("apps.automated.doc.title")}</strong>
        <div style={{ fontSize: 11.5, color: "var(--muted)" }}>{t("apps.automated.doc.hint")}</div>
      </div>
      {incomplete ? (
        <p className="muted">{t("apps.automated.doc.incomplete")}</p>
      ) : (
        <Textarea className="code-editor-area" readOnly spellCheck={false} aria-label={t("apps.automated.doc.title")} value={doc?.compose ?? ""} placeholder={rendering ? t("apps.automated.rendering") : ""} />
      )}
    </>
  );
}
