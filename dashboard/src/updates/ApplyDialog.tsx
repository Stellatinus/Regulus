import { type AptScope, type AptServer, type AptStatus } from "../api";
import { useT } from "../i18n";
import { Button, DetailsDialog, Text, Notice, Row } from "../components";
import { ServerRow, aptCount } from "./rows";

// How many packages a confirmation lists for one server.
const DIALOG_SHOWN = 40;

// ApplyDialog is the confirmation of an apply: it names the servers, lists the
// packages the last reading says would be upgraded (the dry run), and blocks
// the button while a server's lists are older than the hub accepts.
export function ApplyDialog({
  scope,
  selection,
  rows,
  maintenance,
  aptOf,
  busy,
  onCancel,
  onApply,
}: {
  scope: AptScope;
  // The packages chosen on each server (by id), for the scope "selected": the
  // dialog lists exactly those, and nothing else is sent (#711).
  selection?: Record<string, string[]>;
  maintenance: AptStatus["window"];
  rows: ServerRow[];
  aptOf: (id: string) => AptServer | undefined;
  busy: boolean;
  onCancel: () => void;
  onApply: (ids: string[]) => void;
}) {
  const t = useT();
  const usable = rows.filter((r) => {
    const s = aptOf(r.id);
    return r.online && s?.reporting && s.supported;
  });
  const work = usable.filter((r) => aptCount(aptOf(r.id), scope, selection) > 0);
  const stale = work.filter((r) => !aptOf(r.id)?.fresh);
  const skipped = rows.length - usable.length;
  const ok = work.length > 0 && stale.length === 0;
  return (
    <DetailsDialog
      title={t(
        scope === "security"
          ? "updates.apt.confirm.titleSecurity"
          : scope === "selected"
            ? "updates.apt.confirm.titleSelected"
            : "updates.apt.confirm.titleAll",
      )}
      onClose={onCancel}
      footer={
        <Row actions as="p">
          <Button
            disabled={busy || !ok}
            onClick={() => onApply(work.map((r) => r.id))}
          >
            {work.length === 1
              ? t("updates.apt.confirm.applyOne")
              : t("updates.apt.confirm.apply", { count: work.length })}
          </Button>
          <Button onClick={onCancel}>
            {t("updates.apt.confirm.cancel")}
          </Button>
        </Row>
      }
    >
      <p>
        {work.length === 1
          ? t("updates.apt.confirm.introOne")
          : t("updates.apt.confirm.intro", { count: work.length })}
      </p>
      {maintenance && !maintenance.open && (
        <Notice kind="warn" look="note">
          {t("updates.apt.confirm.outsideWindow", {
            start: maintenance.start,
            end: maintenance.end,
          })}
        </Notice>
      )}
      {skipped > 0 && (
        <Text as="p" tone="muted">
          {t("updates.apt.confirm.skipped", { count: skipped })}
        </Text>
      )}
      {usable.map((r) => {
        const info = aptOf(r.id);
        const chosen = new Set(selection?.[r.id] ?? []);
        const list = (info?.packages ?? []).filter((p) =>
          scope === "selected"
            ? chosen.has(p.name)
            : scope === "all" || p.security,
        );
        const n = aptCount(info, scope, selection);
        return (
          <div key={r.id}>
            <h4>{r.name}</h4>
            {n === 0 ? (
              <Text as="p" tone="muted">
                {t("updates.apt.confirm.nothing", { name: r.name })}
              </Text>
            ) : (
              <>
                {!info?.fresh && (
                  <Notice kind="warn" look="note" role="alert">
                    {t("updates.apt.confirm.stale", { name: r.name })}
                  </Notice>
                )}
                <Text as="p" tone="muted">
                  {t(
                    scope === "selected"
                      ? "updates.apt.confirm.dryRunSelected"
                      : "updates.apt.confirm.dryRun",
                    { name: r.name },
                  )}
                </Text>
                <ul className="apt-dry-run" aria-label={r.name}>
                  {list.slice(0, DIALOG_SHOWN).map((p) => (
                    <Text as="li" mono key={p.name}>
                      {t("updates.apt.confirm.package", {
                        name: p.name,
                        old: p.old_version,
                        new: p.new_version,
                      })}
                      {p.security
                        ? ` (${t("updates.apt.confirm.security")})`
                        : ""}
                    </Text>
                  ))}
                  {n > Math.min(list.length, DIALOG_SHOWN) && (
                    <Text as="li" tone="muted">
                      {t("updates.apt.more", {
                        count: n - Math.min(list.length, DIALOG_SHOWN),
                      })}
                    </Text>
                  )}
                </ul>
              </>
            )}
          </div>
        );
      })}
    </DetailsDialog>
  );
}
