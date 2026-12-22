import type { AutomatedRender } from "../../api";
import { useT } from "../../i18n";
import { Textarea, Text } from "../../components";

// The single-document view: the Compose file the hub renders from the values.
export function DocumentView({ incomplete, doc, rendering }: { incomplete: boolean; doc: AutomatedRender | null; rendering: boolean }) {
  const t = useT();
  return (
    <>
      <div>
        <Text as="strong" size={13.5}>{t("apps.automated.doc.title")}</Text>
        <Text as="div" className="editor-note">{t("apps.automated.doc.hint")}</Text>
      </div>
      {incomplete ? (
        <Text as="p" tone="muted">{t("apps.automated.doc.incomplete")}</Text>
      ) : (
        <Textarea className="code-editor-area" readOnly spellCheck={false} aria-label={t("apps.automated.doc.title")} value={doc?.compose ?? ""} placeholder={rendering ? t("apps.automated.rendering") : ""} />
      )}
    </>
  );
}
