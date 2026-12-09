import { useT } from "../../i18n";
import { Button, Checkbox, Input } from "../../components";
import type { Row } from "./helpers";

// The small controls every settings row of the builder shares: the flag for
// private information, the remove button and the optional description.

export function PrivateFlag({ row, patch }: { row: Row; patch: (id: string, change: Partial<Row>) => void }) {
  const t = useT();
  return (
    <Checkbox labelClassName="personal-flag" title={t("apps.automated.private.hint")} checked={row.private} onChange={(e) => patch(row.id, { private: e.target.checked })} label={t("apps.automated.private")} />
  );
}

export function RemoveButton({ row, remove }: { row: Row; remove: (r: Row) => void }) {
  const t = useT();
  return (
    <Button variant="action" style={{ padding: "4px 7px", color: "var(--rose-ink)" }} aria-label={t("apps.automated.remove", { name: row.key || row.id })} onClick={() => remove(row)}>
      ✕
    </Button>
  );
}

export function DescribeInput({ row, patch }: { row: Row; patch: (id: string, change: Partial<Row>) => void }) {
  const t = useT();
  return (
    <Input
      className="describe"
      type="text"
      placeholder={t("apps.automated.describe")}
      aria-label={t("apps.automated.describeOf", { name: row.key || row.id })}
      value={row.description}
      onChange={(e) => patch(row.id, { description: e.target.value })}
    />
  );
}

export function ServiceLabel({ row, multi }: { row: Row; multi: boolean }) {
  return multi && row.service ? <span className="muted"> · {row.service}</span> : null;
}
