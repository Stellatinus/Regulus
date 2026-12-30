import { useEffect, useState, type FormEvent } from "react";
import { apiErrorText, fetchProfile, notifyProfileChanged, saveProfile } from "../api";
import { Button, Card, Field, Hint, Input, Notice, Row, ZoneSelect } from "../components";
import { useT } from "../i18n";
import { browserZone } from "./AccountTab";

// TimezoneTab lets the user choose their account's IANA time zone and quiet
// hours (#865). Unset falls back to the browser time zone at last login.
export function TimezoneTab() {
  const t = useT();
  const browser = browserZone();
  const [timezone, setTimezone] = useState("");
  const [detectedZone, setDetectedZone] = useState("");
  const [quietStart, setQuietStart] = useState("");
  const [quietEnd, setQuietEnd] = useState("");
  // Save stays off until the saved choice is here, so a failed load can never
  // replace it with the default.
  const [loaded, setLoaded] = useState(false);
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState<{ kind: "success" | "error"; text: string } | null>(null);

  useEffect(() => {
    const c = new AbortController();
    fetchProfile(c.signal).then(
      (p) => {
        setTimezone(p.timezone || "");
        setDetectedZone(p.browser_timezone || "");
        setQuietStart(p.quiet_start || "");
        setQuietEnd(p.quiet_end || "");
        setLoaded(true);
      },
      (err) => {
        if (!c.signal.aborted) setNotice({ kind: "error", text: apiErrorText(t, err) });
      },
    );
    return () => c.abort();
  }, [t]);

  const save = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setNotice(null);
    try {
      const p = await saveProfile({ timezone, quiet_start: quietStart, quiet_end: quietEnd });
      setTimezone(p.timezone || "");
      setDetectedZone(p.browser_timezone || "");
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

  const autoZone = detectedZone || browser;

  return (
    <Card as="form" variant="ruled" headingId="timezone-heading" title={t("settings.tz.title")} description={t("settings.tz.desc")} onSubmit={(e) => void save(e)}>
      <Field label={t("settings.tz.field")} hint={t("settings.tz.browser", { zone: browser })}>
        <ZoneSelect value={timezone} disabled={!loaded} defaultLabel={t("settings.tz.defaultOption", { zone: autoZone })} onChange={(e) => setTimezone(e.target.value)} />
      </Field>
      <div className="field-grid">
        <Field label={t("settings.tz.quietStart")}>
          <Input type="time" value={quietStart} disabled={!loaded} onChange={(e) => setQuietStart(e.target.value)} />
        </Field>
        <Field label={t("settings.tz.quietEnd")}>
          <Input type="time" value={quietEnd} disabled={!loaded} onChange={(e) => setQuietEnd(e.target.value)} />
        </Field>
      </div>
      <Hint>{t("settings.tz.quietNote")}</Hint>
      {notice && <Notice kind={notice.kind}>{notice.text}</Notice>}
      <Row className="form-actions">
        <Button variant="cta" type="submit" disabled={busy || !loaded}>
          {t("settings.tz.save")}
        </Button>
      </Row>
    </Card>
  );
}
