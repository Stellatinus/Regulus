import { useEffect, useMemo, useState, type FormEvent } from "react";
import { apiErrorText, fetchProfile, notifyProfileChanged, saveProfile } from "../api";
import { Button, Card, Field, Input, Notice, Row, Select } from "../components";
import { useT } from "../i18n";
import { browserZone } from "./AccountTab";

const FALLBACK_ZONES = [
  "UTC",
  "Europe/Rome",
  "Europe/London",
  "Europe/Berlin",
  "Europe/Paris",
  "America/New_York",
  "America/Chicago",
  "America/Denver",
  "America/Los_Angeles",
  "Asia/Tokyo",
  "Asia/Singapore",
  "Australia/Sydney",
];

function supportedZones(current: string, browser: string): string[] {
  const intlWithSupported = Intl as typeof Intl & { supportedValuesOf?: (key: string) => string[] };
  let zones: string[];
  try {
    zones = intlWithSupported.supportedValuesOf?.("timeZone") ?? FALLBACK_ZONES;
  } catch {
    zones = FALLBACK_ZONES;
  }
  const set = new Set(zones);
  if (current) set.add(current);
  if (browser) set.add(browser);
  return Array.from(set);
}

// TimezoneTab lets the user choose their account's IANA time zone and optional
// daily quiet hours (#865). Unset falls back to this browser and then the hub.
export function TimezoneTab() {
  const t = useT();
  const browser = browserZone();
  const [timezone, setTimezone] = useState("");
  const [quietStart, setQuietStart] = useState("");
  const [quietEnd, setQuietEnd] = useState("");
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState<{ kind: "success" | "error"; text: string } | null>(null);

  useEffect(() => {
    const c = new AbortController();
    fetchProfile(c.signal).then(
      (p) => {
        setTimezone(p.timezone || "");
        setQuietStart(p.quiet_start || "");
        setQuietEnd(p.quiet_end || "");
      },
      () => undefined,
    );
    return () => c.abort();
  }, []);

  const options = useMemo(() => {
    const zones = supportedZones(timezone, browser);
    return [
      { value: "", label: t("settings.tz.defaultOption", { zone: browser }) },
      ...zones.map((z) => ({ value: z, label: z })),
    ];
  }, [timezone, browser, t]);

  const save = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setNotice(null);
    try {
      const p = await saveProfile({
        timezone,
        quiet_start: quietStart.trim(),
        quiet_end: quietEnd.trim(),
      });
      setTimezone(p.timezone || "");
      setQuietStart(p.quiet_start || "");
      setQuietEnd(p.quiet_end || "");
      notifyProfileChanged();
      setNotice({ kind: "success", text: t("settings.tz.saved") });
    } catch (err) {
      setNotice({ kind: "error", text: apiErrorText(t, err) });
    } finally {
      setBusy(false);
    }
  };

  return (
    <Card as="form" variant="ruled" headingId="timezone-heading" title={t("settings.tz.title")} description={t("settings.tz.desc")} onSubmit={(e) => void save(e)}>
      <div className="field-grid">
        <Field label={t("settings.tz.field")} hint={t("settings.tz.browser", { zone: browser })}>
          <Select value={timezone} onChange={(e) => setTimezone(e.target.value)} options={options} />
        </Field>
        <Field label={t("settings.tz.quietStart")} hint={t("settings.tz.quietHint")}>
          <Input type="time" value={quietStart} onChange={(e) => setQuietStart(e.target.value)} />
        </Field>
        <Field label={t("settings.tz.quietEnd")}>
          <Input type="time" value={quietEnd} onChange={(e) => setQuietEnd(e.target.value)} />
        </Field>
      </div>
      {notice && <Notice kind={notice.kind}>{notice.text}</Notice>}
      <Row className="form-actions">
        <Button variant="cta" type="submit" disabled={busy}>
          {t("settings.tz.save")}
        </Button>
      </Row>
    </Card>
  );
}
