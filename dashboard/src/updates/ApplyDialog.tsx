import { type AptServer, type AptStatus } from "../api";
import { useT } from "../i18n";
import { Button, DetailsDialog } from "../components";
import { ServerRow, aptCount } from "./rows";

// How many packages a confirmation lists for one server.
const DIALOG_SHOWN = 40;

// ApplyDialog is the confirmation of an apply: it names the servers, lists the
// packages the last reading says would be upgraded (the dry run), and blocks
// the button while a server's lists are older than the hub accepts.
export function ApplyDialog({
  scope,
  rows,
  maintenance,
  aptOf,
  busy,
  onCancel,
  onApply,
}: {
  scope: "security" | "all";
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
  const work = usable.filter((r) => aptCount(aptOf(r.id), scope) > 0);
  const stale = work.filter((r) => !aptOf(r.id)?.fresh);
  const skipped = rows.length - usable.length;
  const ok = work.length > 0 && stale.length === 0;
  return (
    <DetailsDialog
      title={t(
        scope === "security"
          ? "updates.apt.confirm.titleSecurity"
          : "updates.apt.confirm.titleAll",
      )}
      onClose={onCancel}
      footer={
        <p className="row-actions">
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
        </p>
      }
    >
      <p>
        {work.length === 1
          ? t("updates.apt.confirm.introOne")
          : t("updates.apt.confirm.intro", { count: work.length })}
      </p>
      {maintenance && !maintenance.open && (
        <p role="status" className="note warn">
          {t("updates.apt.confirm.outsideWindow", {
            start: maintenance.start,
            end: maintenance.end,
          })}
        </p>
      )}
      {skipped > 0 && (
        <p className="muted">
          {t("updates.apt.confirm.skipped", { count: skipped })}
        </p>
      )}
      {usable.map((r) => {
        const info = aptOf(r.id);
        const list = (info?.packages ?? []).filter(
          (p) => scope === "all" || p.security,
        );
        const n = aptCount(info, scope);
        return (
          <div key={r.id}>
            <h4>{r.name}</h4>
            {n === 0 ? (
              <p className="muted">
                {t("updates.apt.confirm.nothing", { name: r.name })}
              </p>
            ) : (
              <>
                {!info?.fresh && (
                  <p role="alert" className="note warn">
                    {t("updates.apt.confirm.stale", { name: r.name })}
                  </p>
                )}
                <p className="muted">
                  {t("updates.apt.confirm.dryRun", { name: r.name })}
                </p>
                <ul className="apt-dry-run" aria-label={r.name}>
                  {list.slice(0, DIALOG_SHOWN).map((p) => (
                    <li key={p.name} className="mono">
                      {t("updates.apt.confirm.package", {
                        name: p.name,
                        old: p.old_version,
                        new: p.new_version,
                      })}
                      {p.security
                        ? ` (${t("updates.apt.confirm.security")})`
                        : ""}
                    </li>
                  ))}
                  {n > Math.min(list.length, DIALOG_SHOWN) && (
                    <li className="muted">
                      {t("updates.apt.more", {
                        count: n - Math.min(list.length, DIALOG_SHOWN),
                      })}
                    </li>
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
