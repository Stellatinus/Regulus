import { useState, type FormEvent } from "react";
import { type UpdateChannel, type UpdateMode, type UpdateStatus } from "../api";
import { useT, type MessageKey } from "../i18n";
import { Button, Card, ChoiceCard, ChoiceGrid, Field, Hint, SettingRow, Switch, Input, Select } from "../components";

// Settings is the first card of Mesh updates, as design V4: download
// automatically, apply automatically, the channel. The choices map onto the
// three modes of the hub (manual, download, automatic). How often the hub
// checks is fixed at six hours for now, so that select is drawn and disabled
// (#867); Check now asks at once.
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
    window: { start: string; end: string },
    every: string,
  ) => Promise<void>;
}) {
  const t = useT();
  const [mode, setMode] = useState<UpdateMode>(status.mode);
  const [channel, setChannel] = useState<UpdateChannel>(status.channel);
  const [start, setStart] = useState(status.window_start || "03:00");
  const [end, setEnd] = useState(status.window_end || "05:00");
  const [every, setEvery] = useState(status.check_every || "6h");
  const download = mode !== "manual";
  const apply = mode === "automatic";
  const windowChanged =
    apply && (start !== status.window_start || end !== status.window_end);
  const changed =
    mode !== status.mode || channel !== status.channel || windowChanged ||
    every !== (status.check_every || "6h");
  const valid = !apply || (start !== "" && end !== "" && start !== end);
  const channels: { id: UpdateChannel; name: MessageKey; desc: MessageKey }[] = [
    { id: "stable", name: "updates.settings.channelStable", desc: "settings.updates.stableDesc" },
    { id: "beta", name: "settings.updates.betaName", desc: "settings.updates.betaDesc" },
    { id: "alpha", name: "settings.updates.alphaName", desc: "settings.updates.alphaDesc" },
  ];

  const submit = (e: FormEvent) => {
    e.preventDefault();
    void onSave(mode, channel, { start, end }, every);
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
      <SettingRow id="upd-interval" label={t("settings.updates.interval")} hint={t("settings.updates.intervalHint")}>
        <span className="row-actions">
          <Select id="upd-interval" value={every} onChange={(e) => setEvery(e.target.value)}
            options={[
              { value: "1h", label: t("settings.updates.every1h") },
              { value: "6h", label: t("settings.updates.every6h") },
              { value: "12h", label: t("settings.updates.every12h") },
              { value: "24h", label: t("settings.updates.every24h") },
            ]}
          />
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
          </div>
          <Hint>{t("updates.settings.windowNote")}</Hint>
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
