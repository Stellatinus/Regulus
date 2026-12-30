import { useState, type FormEvent } from "react";
import { type UpdateChannel, type UpdateMode, type UpdateStatus } from "../api";
import { useT, type MessageKey } from "../i18n";
import { Button, Card, ChoiceCard, ChoiceGrid, Field, Hint, SettingRow, Switch, Input, ZoneSelect } from "../components";
import { formatDateTime, formatWindowInDisplayZone, useDisplayZone } from "../time";

// The interval of the update check, in minutes: the default of the hub and the
// bounds it enforces (one hour to seven days).
const DEFAULT_EVERY = 360;
const MIN_EVERY = 60;
const MAX_EVERY = 7 * 24 * 60;

const clamp = (n: number, lo: number, hi: number) =>
  Number.isFinite(n) ? Math.min(hi, Math.max(lo, Math.trunc(n))) : lo;

// Settings is the first card of Mesh updates, as design V4: download
// automatically, apply automatically, the channel. The choices map onto the
// three modes of the hub (manual, download, automatic). How often the hub
// checks is written as hours and minutes and saved as minutes (#686): the new
// interval counts from the moment of Save, and the configuration file, when it
// sets one, wins and locks the fields. Check now asks at once.
export function Settings({
  status,
  busy,
  onCheck,
  onSave,
}: {
  status: UpdateStatus;
  busy: boolean;
  onCheck: () => void;
  onSave: (
    mode: UpdateMode,
    channel: UpdateChannel,
    window: { start: string; end: string; timezone: string },
    everyMinutes: number,
  ) => Promise<void>;
}) {
  const t = useT();
  useDisplayZone();
  const [mode, setMode] = useState<UpdateMode>(status.mode);
  const [channel, setChannel] = useState<UpdateChannel>(status.channel);
  const [start, setStart] = useState(status.window_start || "03:00");
  const [end, setEnd] = useState(status.window_end || "05:00");
  const [zone, setZone] = useState(status.window_timezone ?? "");
  const savedEvery = status.check_every_minutes || DEFAULT_EVERY;
  const [hours, setHours] = useState(Math.floor(savedEvery / 60));
  const [minutes, setMinutes] = useState(savedEvery % 60);
  const every = hours * 60 + minutes;
  const locked = status.check_every_locked === true;
  const download = mode !== "manual";
  const apply = mode === "automatic";
  const windowChanged =
    apply && (start !== status.window_start || end !== status.window_end || zone !== (status.window_timezone ?? ""));
  const changed =
    mode !== status.mode || channel !== status.channel || windowChanged ||
    (!locked && every !== savedEvery);
  const everyValid = locked || (every >= MIN_EVERY && every <= MAX_EVERY);
  const valid = (!apply || (start !== "" && end !== "" && start !== end)) && everyValid;
  const channels: { id: UpdateChannel; name: MessageKey; desc: MessageKey }[] = [
    { id: "stable", name: "updates.settings.channelStable", desc: "settings.updates.stableDesc" },
    { id: "beta", name: "settings.updates.betaName", desc: "settings.updates.betaDesc" },
    { id: "alpha", name: "settings.updates.alphaName", desc: "settings.updates.alphaDesc" },
  ];

  const submit = (e: FormEvent) => {
    e.preventDefault();
    void onSave(mode, channel, { start, end, timezone: zone }, every);
  };

  return (
    <Card
      as="form"
      variant="ruled"
      stack
      headingId="update-settings-heading"
      title={t("settings.updates.hubTitle")}
      description={t("settings.updates.hubDesc")}
      onSubmit={submit}
    >
      <SettingRow id="upd-download" label={t("settings.updates.download")} hint={t("settings.updates.downloadHint")}>
        <Switch
          id="upd-download"
          checked={download}
          onChange={(on) => setMode(on ? "download" : "manual")}
        />
      </SettingRow>
      <SettingRow
        id="upd-interval"
        label={t("settings.updates.interval")}
        hint={
          locked
            ? t("settings.updates.intervalLocked")
            : !everyValid
              ? t("settings.updates.intervalBounds")
              : status.next_check
                ? t("settings.updates.nextCheck", { time: formatDateTime(status.next_check) })
                : t("settings.updates.intervalHint")
        }
      >
        <span className="upd-interval-controls">
          <Input id="upd-interval" type="number" min={0} max={168} value={hours} disabled={locked}
            aria-label={t("settings.updates.hours")}
            onChange={(e) => setHours(clamp(Number(e.target.value), 0, 168))} />
          <span>{t("settings.updates.hours")}</span>
          <Input type="number" min={0} max={59} value={minutes} disabled={locked}
            aria-label={t("settings.updates.minutes")}
            onChange={(e) => setMinutes(clamp(Number(e.target.value), 0, 59))} />
          <span>{t("settings.updates.minutes")}</span>
          <Button variant="action" busy={busy || status.checking} disabled={!status.checks_enabled} onClick={onCheck}>
            {status.checking ? t("updates.action.checking") : t("updates.action.checkNow")}
          </Button>
        </span>
      </SettingRow>
      <SettingRow id="upd-apply" label={t("settings.updates.apply")} hint={!status.apply_enabled ? t("updates.settings.applyOff") : t("settings.updates.applyHint")}>
        <Switch
          id="upd-apply"
          checked={apply}
          disabled={!download || !status.apply_enabled}
          onChange={(on) => setMode(on ? "automatic" : "download")}
        />
      </SettingRow>
      {apply && (
        <>
          <div className="field-grid">
            <Field label={t("updates.settings.windowStarts")}>
              <Input type="time" value={start} onChange={(e) => setStart(e.target.value)} />
            </Field>
            <Field label={t("updates.settings.windowEnds")}>
              <Input type="time" value={end} onChange={(e) => setEnd(e.target.value)} />
            </Field>
            <Field label={t("updates.settings.windowZone")}>
              <ZoneSelect value={zone} defaultLabel={t("updates.settings.windowZoneHub")} onChange={(e) => setZone(e.target.value)} />
            </Field>
          </div>
          <Hint>{t("updates.settings.windowNote")}</Hint>
          {(() => {
            const conv = formatWindowInDisplayZone(start, end, zone);
            return conv ? <Hint>{t("updates.settings.windowInYourZone", conv)}</Hint> : null;
          })()}
        </>
      )}
      <div>
        <p className="label">{t("updates.settings.channel")}</p>
        <ChoiceGrid label={t("updates.settings.channel")}>
          {channels.map((c) => (
            <ChoiceCard key={c.id} name={t(c.name)} description={t(c.desc)} selected={channel === c.id} onSelect={() => setChannel(c.id)} />
          ))}
        </ChoiceGrid>
      </div>
      <div className="card-actions">
        <Button type="submit" variant="cta" disabled={!changed || !valid}>
          {t("updates.action.save")}
        </Button>
      </div>
    </Card>
  );
}
