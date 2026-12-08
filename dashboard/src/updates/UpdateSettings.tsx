import { useState, type FormEvent } from "react";
import { type UpdateChannel, type UpdateMode, type UpdateStatus } from "../api";
import { useT } from "../i18n";
import { Button, Card } from "../components";

export function Settings({
  status,
  onSave,
}: {
  status: UpdateStatus;
  onSave: (
    mode: UpdateMode,
    channel: UpdateChannel,
    window: { start: string; end: string },
  ) => Promise<void>;
}) {
  const t = useT();
  const [mode, setMode] = useState<UpdateMode>(status.mode);
  const [channel, setChannel] = useState<UpdateChannel>(status.channel);
  const [start, setStart] = useState(status.window_start || "03:00");
  const [end, setEnd] = useState(status.window_end || "05:00");
  const windowChanged =
    mode === "automatic" &&
    (start !== status.window_start || end !== status.window_end);
  const changed =
    mode !== status.mode || channel !== status.channel || windowChanged;
  const valid =
    mode !== "automatic" || (start !== "" && end !== "" && start !== end);

  const submit = (e: FormEvent) => {
    e.preventDefault();
    void onSave(mode, channel, { start, end });
  };

  return (
    <Card as="section" variant="ruled" stack headingId="update-settings-heading" title={t("updates.settings.title")}>
      <form onSubmit={submit}>
        <fieldset>
          <legend>{t("updates.settings.when")}</legend>
          <label className="choice">
            <input
              type="radio"
              name="mode"
              value="manual"
              checked={mode === "manual"}
              onChange={() => setMode("manual")}
            />
            {t("updates.mode.manual")}
          </label>
          <label className="choice">
            <input
              type="radio"
              name="mode"
              value="download"
              checked={mode === "download"}
              onChange={() => setMode("download")}
            />
            {t("updates.mode.download")}
          </label>
          <label className="choice">
            <input
              type="radio"
              name="mode"
              value="automatic"
              checked={mode === "automatic"}
              disabled={!status.apply_enabled}
              onChange={() => setMode("automatic")}
            />
            {t("updates.mode.automatic")}
          </label>
          {!status.apply_enabled && (
            <p className="muted">{t("updates.settings.applyOff")}</p>
          )}
          {mode === "automatic" && (
            <p className="row-actions">
              <label>
                {t("updates.settings.windowStarts")}
                <input
                  type="time"
                  value={start}
                  onChange={(e) => setStart(e.target.value)}
                />
              </label>
              <label>
                {t("updates.settings.windowEnds")}
                <input
                  type="time"
                  value={end}
                  onChange={(e) => setEnd(e.target.value)}
                />
              </label>
            </p>
          )}
          {mode === "automatic" && (
            <p className="muted">{t("updates.settings.windowNote")}</p>
          )}
        </fieldset>
        <label>
          {t("updates.settings.channel")}
          <select
            value={channel}
            onChange={(e) => setChannel(e.target.value as UpdateChannel)}
          >
            <option value="stable">
              {t("updates.settings.channelStable")}
            </option>
            <option value="beta">{t("updates.settings.channelBeta")}</option>
            <option value="alpha">{t("updates.settings.channelAlpha")}</option>
          </select>
        </label>
        <Button type="submit" disabled={!changed || !valid}>
          {t("updates.action.save")}
        </Button>
      </form>
    </Card>
  );
}
