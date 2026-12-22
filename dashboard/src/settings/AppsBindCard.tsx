import { useEffect, useState, type FormEvent } from "react";
import { can, getAppsBindAddress, setAppsBindAddress } from "../api";
import { Button, Card, FactList, Input, Notice, SettingRow } from "../components";
import { useT } from "../i18n";
import { useSession } from "../session";

// AppsBindCard configures the hub-wide default bind address for published app
// ports (#988).
export function AppsBindCard() {
  const t = useT();
  const me = useSession();
  const canManage = can(me?.user, "apps.manage");

  const [value, setValue] = useState("127.0.0.1");
  const [loaded, setLoaded] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  useEffect(() => {
    const ac = new AbortController();
    getAppsBindAddress(ac.signal)
      .then((res) => {
        if (!ac.signal.aborted) {
          setValue(res.bind_address || "127.0.0.1");
          setLoaded(true);
        }
      })
      .catch(() => {
        if (!ac.signal.aborted) setLoaded(true);
      });
    return () => ac.abort();
  }, []);

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    if (!canManage || busy) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const res = await setAppsBindAddress(value.trim());
      setValue(res.bind_address);
      setNotice(t("settings.appsBind.saved", { addr: res.bind_address }));
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Card as="section" variant="ruled" title={t("settings.appsBind.title")} description={t("settings.appsBind.desc")}>
      {error && <Notice kind="error">{error}</Notice>}
      {notice && <Notice kind="success">{notice}</Notice>}
      {/* Without apps.manage the value is read, with no control (UX-3). */}
      {canManage ? (
        <form onSubmit={(e) => void submit(e)}>
          <SettingRow id="apps-bind-address" label={t("settings.appsBind.label")} hint={t("settings.appsBind.hint")}>
            <Input
              id="apps-bind-address"
              value={value}
              onChange={(e) => setValue(e.target.value)}
              disabled={!loaded || busy}
              spellCheck={false}
              autoComplete="off"
            />
            <Button type="submit" disabled={!loaded || busy}>
              {t("settings.appsBind.save")}
            </Button>
          </SettingRow>
        </form>
      ) : (
        loaded && <FactList mono items={[{ key: "bind", name: t("settings.appsBind.label"), value }]} />
      )}
    </Card>
  );
}
