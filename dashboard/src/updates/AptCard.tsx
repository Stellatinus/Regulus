import { useState } from "react";
import { type AptRun, type AptScope, type AptServer } from "../api";
import { formatAgo } from "../format";
import { useT } from "../i18n";
import { Button, PickList, StatusBadge, Text, Dot } from "../components";
import { ServerRow, runMessage } from "./rows";

// How many package names a card shows before "+N more".
const TAGS_SHOWN = 12;

export function AptCard({
  row,
  info,
  run,
  busy,
  onRefresh,
  onUpgrade,
  onUpgradeSelected,
}: {
  row: ServerRow;
  info: AptServer | undefined;
  run: AptRun | null;
  busy: boolean;
  onRefresh: () => void;
  onUpgrade: (scope: Exclude<AptScope, "selected">) => void;
  // The packages ticked in the card, to upgrade only those (#711). A card that
  // gives no handler (the bulk bar) offers no choice.
  onUpgradeSelected?: (names: string[]) => void;
}) {
  const t = useT();
  // ready is the server's packages when it reports them and has apt.
  const ready = info && info.reporting && info.supported ? info : null;
  const mine = run?.servers.find((s) => s.id === row.id);
  const working = run?.state === "running" && mine?.status === "running";
  const queued = run?.state === "running" && mine?.status === "pending";
  const failed = mine?.status === "failed";

  let pill: React.ReactNode;
  let desc: string;
  if (!info || !info.reporting) {
    pill = <StatusBadge variant="pill" tone="ok">{t("updates.apt.pill.unknown")}</StatusBadge>;
    desc = row.online ? t("updates.apt.desc.notReporting") : "";
  } else if (!ready) {
    pill = <StatusBadge variant="pill" tone="ok">{t("updates.apt.pill.noApt")}</StatusBadge>;
    desc = t("updates.apt.desc.noApt");
  } else {
    pill =
      ready.upgradable > 0 ? (
        <StatusBadge variant="pill" tone="apt">
          {ready.upgradable === 1
            ? t("updates.apt.pill.one")
            : t("updates.apt.pill.many", { count: ready.upgradable })}
        </StatusBadge>
      ) : (
        <StatusBadge variant="pill" tone="ok">{t("updates.apt.pill.upToDate")}</StatusBadge>
      );
    // One line only: when the lists were last read. Whether there is anything
    // to upgrade is already the pill beside the title.
    const parts: string[] = [
      ready.refreshed_at
        ? t("updates.lastCheck", {
            ago: formatAgo(ready.refreshed_at, undefined, t),
          })
        : t("updates.apt.desc.never"),
    ];
    if (ready.upgradable > 0 && !ready.fresh) parts.push(t("updates.apt.desc.stale"));
    if (ready.reboot_required) parts.push(t("updates.apt.desc.reboot"));
    desc = parts.join(" ");
  }
  const canAct = row.online && ready !== null;
  const tags = ready?.packages ?? [];
  const [all, setAll] = useState(false);
  const shown = all ? tags : tags.slice(0, TAGS_SHOWN);
  // Choosing packages: only names the server still lists count, so a package
  // that was upgraded meanwhile drops out of the selection by itself.
  const [choosing, setChoosing] = useState(false);
  const [picked, setPicked] = useState<ReadonlySet<string>>(new Set());
  const listed = new Set(tags.map((p) => p.name));
  const chosen = [...picked].filter((n) => listed.has(n));
  const selectable = ready?.selectable === true;

  return (
    <div className="update-card">
      <div className="update-card-head">
        <div>
          <div className="update-title-row">
            <Dot color="#06b6d4" />
            <span className="update-title">{t("updates.apt.title")}</span>
            {pill}
            {ready && ready.security > 0 && (
              <StatusBadge variant="pill" tone="warn">
                {t("updates.apt.pill.security", { count: ready.security })}
              </StatusBadge>
            )}
            {ready && ready.held > 0 && (
              <StatusBadge variant="pill" tone="ok" title={t("updates.apt.heldTitle")}>
                {t("updates.apt.pill.held", { count: ready.held })}
              </StatusBadge>
            )}
            {ready && ready.reboot_required && (
              <StatusBadge variant="pill" tone="warn">
                {t("updates.apt.pill.reboot")}
              </StatusBadge>
            )}
          </div>
          {desc && <p className="update-desc">{desc}</p>}
        </div>
        {canAct && ready && (
          <div className="update-card-actions">
            <Button
              className="update-run-btn apt-refresh"
              disabled={busy || working}
              onClick={onRefresh}
            >
              {working && run?.kind === "refresh"
                ? t("updates.apt.refreshing")
                : t("updates.apt.refresh")}
            </Button>
            {ready.upgradable > 0 && ready.fresh && (
              <Button
                className="update-run-btn apt"
                disabled={busy || working}
                onClick={() => onUpgrade("all")}
              >
                {t("updates.apt.upgrade", { count: ready.upgradable })}
              </Button>
            )}
            {ready.security > 0 &&
              ready.security < ready.upgradable &&
              ready.fresh && (
                <Button
                  className="update-run-btn apt-security"
                  disabled={busy || working}
                  onClick={() => onUpgrade("security")}
                >
                  {t("updates.apt.upgradeSecurity", { count: ready.security })}
                </Button>
              )}
            {ready.upgradable > 0 && onUpgradeSelected && (
              <Button
                className="update-run-btn apt-choose"
                aria-expanded={choosing}
                disabled={busy || working || !selectable}
                title={selectable ? undefined : t("updates.apt.select.tooOld")}
                onClick={() => setChoosing(!choosing)}
              >
                {choosing ? t("updates.apt.select.hide") : t("updates.apt.select.show")}
              </Button>
            )}
            {choosing && selectable && onUpgradeSelected && ready.upgradable > 0 && ready.fresh && (
              <Button
                className="update-run-btn apt-selected"
                disabled={busy || working || chosen.length === 0}
                onClick={() => onUpgradeSelected?.(chosen)}
              >
                {t("updates.apt.upgradeSelected", { count: chosen.length })}
              </Button>
            )}
          </div>
        )}
      </div>
      {choosing && selectable && tags.length > 0 && (
        <PickList
          items={tags.map((p) => ({
            id: p.name,
            label: p.name,
            detail: `${p.old_version} → ${p.new_version}`,
            tone: p.security ? ("security" as const) : undefined,
            title: t(p.security ? "updates.apt.tagSecurity" : "updates.apt.tag", {
              name: p.name,
              old: p.old_version,
              new: p.new_version,
            }),
          }))}
          selected={picked}
          onChange={setPicked}
          disabled={busy || working}
          ariaLabel={t("updates.apt.select.list", { name: row.name })}
          searchLabel={t("updates.apt.select.search")}
          clearLabel={t("updates.apt.select.clear")}
          empty={t("updates.apt.select.empty")}
          shortcuts={[
            {
              label: t("updates.apt.select.security", { count: ready?.security ?? 0 }),
              ids: tags.filter((p) => p.security).map((p) => p.name),
            },
            {
              label: t("updates.apt.select.all", { count: tags.length }),
              ids: tags.map((p) => p.name),
            },
          ]}
        />
      )}
      {choosing && selectable && ready && ready.upgradable > tags.length && (
        <Text as="p" tone="muted">
          {t("updates.apt.select.limit", { count: tags.length })}
        </Text>
      )}
      {!(choosing && selectable) && shown.length > 0 && (
        <div
          className="tag-row"
          role="list"
          aria-label={t("updates.apt.packagesLabel", { name: row.name })}
        >
          {shown.map((p) => (
            <StatusBadge
              key={p.name}
              variant="tag"
              role="listitem"
              tone={p.security ? "warn" : "neutral"}
              title={t(p.security ? "updates.apt.tagSecurity" : "updates.apt.tag", {
                name: p.name,
                old: p.old_version,
                new: p.new_version,
              })}
            >
              {p.name}
            </StatusBadge>
          ))}
          {ready && ready.upgradable > shown.length && (
            <StatusBadge
              variant="tag"
              onClick={() => setAll(true)}
              disabled={all || tags.length <= shown.length}
            >
              {t("updates.apt.more", { count: ready.upgradable - shown.length })}
            </StatusBadge>
          )}
        </div>
      )}
      {(working || queued) && (
        <div className="update-progress-box">
          <div className="update-progress-meta">
            <span>
              {t(
                run?.kind === "refresh"
                  ? "updates.apt.refreshing"
                  : "updates.apt.working",
              )}
            </span>
          </div>
          <div className="progress-track indeterminate">
            {/* The bar of an unknown percent, in the colour of apt. */}
            <div className="progress-fill" style={{ background: "#06b6d4" }} />
          </div>
        </div>
      )}
      {failed && mine && (
        <p role="alert" className="update-desc">
          {runMessage(t, mine)}
        </p>
      )}
    </div>
  );
}
