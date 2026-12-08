import { Card, FactList, Hint } from "../components";
import { useT, type MessageKey } from "../i18n";

// ConfigTab says what the hub reads from its configuration file for a
// category. Editing it from the dashboard is not built (#483).
export function ConfigTab({ title, desc, keys }: { title: MessageKey; desc: MessageKey; keys: [string, MessageKey][] }) {
  const t = useT();
  return (
    <Card title={t(title)} description={t(desc)}>
      <FactList mono prose items={keys.map(([k, text]) => ({ key: k, name: k, value: t(text) }))} />
      <Hint>{t("settings.config.notEditable")}</Hint>
    </Card>
  );
}
