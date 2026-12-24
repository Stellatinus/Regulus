import { useEffect, useState, type FormEvent } from "react";
import { apiErrorText, fetchProfile, notifyProfileChanged, saveProfile } from "../api";
import { Availability, Button, Card, Field, Input, Notice, Row, ZoneSelect } from "../components";
import { useT } from "../i18n";
import { browserZone } from "./AccountTab";

// TimezoneTab lets the user choose their account's IANA time zone (#865). Unset
// falls back to this browser. Quiet hours are locked: the hub sends no message
// to one person yet, so there is nothing they could hold back.
export function TimezoneTab() {
  const t = useT();
  const browser = browserZone();
  const [timezone, setTimezone] = useState("");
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
      const p = await saveProfile({ timezone });
      setTimezone(p.timezone || "");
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
      <Field label={t("settings.tz.field")} hint={t("settings.tz.browser", { zone: browser })}>
        <ZoneSelect value={timezone} disabled={!loaded} defaultLabel={t("settings.tz.defaultOption", { zone: browser })} onChange={(e) => setTimezone(e.target.value)} />
      </Field>
      <Availability state="alpha" reason={t("settings.tz.quietNote")}>
        <div className="field-grid">
          <Field label={t("settings.tz.quietStart")}>
            <Input type="time" />
          </Field>
          <Field label={t("settings.tz.quietEnd")}>
            <Input type="time" />
          </Field>
        </div>
      </Availability>
      {notice && <Notice kind={notice.kind}>{notice.text}</Notice>}
      <Row className="form-actions">
        <Button variant="cta" type="submit" disabled={busy || !loaded}>
          {t("settings.tz.save")}
        </Button>
      </Row>
    </Card>
  );
}
