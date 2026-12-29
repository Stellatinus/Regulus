import { useEffect, useState } from "react";
import {
  fetchAppsAutoUpdate,
  saveAppsAutoUpdate,
  type AppsAutoUpdateConfig,
} from "../api";
import {
  Button,
  Card,
  Checkbox,
  Dialog,
  Field,
  Input,
  Notice,
  Select,
  Stack,
  Text,
} from "../components";
import { useT } from "../i18n";

export interface AppAutoUpdateCardProps {
  installedApps: { id: string; name: string }[];
}

export function AppAutoUpdateCard({ installedApps }: AppAutoUpdateCardProps) {
  const t = useT();
  const [cfg, setCfg] = useState<AppsAutoUpdateConfig | null>(null);
  const [selected, setSelected] = useState<string[]>([]);
  const [windowTime, setWindowTime] = useState("03:00");
  const [minChannel, setMinChannel] = useState<"alpha" | "beta" | "stable">("stable");
  const [warnOpen, setWarnOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<string | null>(null);

  useEffect(() => {
    const ac = new AbortController();
    fetchAppsAutoUpdate(ac.signal)
      .then((res) => {
        setCfg(res);
        setSelected(res.apps);
        setWindowTime(res.window || "03:00");
        if (res.min_channel === "alpha" || res.min_channel === "beta" || res.min_channel === "stable") {
          setMinChannel(res.min_channel);
        }
      })
      .catch((e) => {
        if (!ac.signal.aborted) {
          setErr(e instanceof Error ? e.message : String(e));
        }
      });
    return () => ac.abort();
  }, []);

  function toggleApp(id: string) {
    setSelected((prev) =>
      prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id],
    );
  }

  async function commit(confirmInstall: boolean) {
    setBusy(true);
    setErr(null);
    try {
      const next = await saveAppsAutoUpdate({
        apps: selected,
        window: windowTime,
        min_channel: minChannel,
        confirm_install: confirmInstall,
      });
      setCfg(next);
      setSelected(next.apps);
      if (next.min_channel === "alpha" || next.min_channel === "beta" || next.min_channel === "stable") {
        setMinChannel(next.min_channel);
      }
      setWarnOpen(false);
    } catch (e) {
      setErr(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  }

  function handleSaveClick() {
    if (cfg && !cfg.automation_installed && selected.length > 0) {
      setWarnOpen(true);
      return;
    }
    void commit(false);
  }

  return (
    <Card title={t("apps.autoUpdate.title")}>
      <Stack gap={3}>
        {installedApps.map((app) => (
          <Checkbox
            key={app.id}
            checked={selected.includes(app.id)}
            onChange={() => toggleApp(app.id)}
            label={app.name}
          />
        ))}
        <Field label={t("apps.autoUpdate.window")}>
          <Input
            value={windowTime}
            onChange={(e) => setWindowTime(e.target.value)}
            placeholder="03:00"
          />
        </Field>
        <Field label={t("apps.autoUpdate.minChannel")}>
          <Select
            value={minChannel}
            onChange={(e) => setMinChannel(e.target.value as "alpha" | "beta" | "stable")}
          >
            <option value="stable">{t("apps.autoUpdate.minChannel.stable")}</option>
            <option value="beta">{t("apps.autoUpdate.minChannel.beta")}</option>
            <option value="alpha">{t("apps.autoUpdate.minChannel.alpha")}</option>
          </Select>
        </Field>
        {cfg && !cfg.available && (
          <Notice box kind="warn">
            {t("hub.error.apps_auto_update_unavailable")}
          </Notice>
        )}
        {cfg && cfg.notification_ready === false && (
          <Notice box kind="warn">
            {t("apps.autoUpdate.needNotification")}{" "}
            <a href="#/settings/notifications">{t("apps.autoUpdate.goToNotifications")}</a>
          </Notice>
        )}
        {err && <Notice box kind="error">{err}</Notice>}
        <Button
          variant="primary"
          onClick={handleSaveClick}
          disabled={busy || !cfg?.available || (cfg?.notification_ready === false && selected.length > 0)}
        >
          {t("apps.autoUpdate.save")}
        </Button>
      </Stack>

      {warnOpen && cfg && (
        <Dialog
          title={t("apps.autoUpdate.warnTitle", { id: cfg.automation_id })}
          onClose={() => setWarnOpen(false)}
          onConfirm={() => void commit(true)}
          submitLabel={t("apps.autoUpdate.warnConfirm")}
          cancelLabel={t("apps.autoUpdate.cancel")}
          busy={busy}
          error={err}
        >
          <Text>
            {t("apps.autoUpdate.warnBody", {
              id: cfg.automation_id,
              version: cfg.automation_version,
              permission: cfg.required_permission,
            })}
          </Text>
        </Dialog>
      )}
    </Card>
  );
}
