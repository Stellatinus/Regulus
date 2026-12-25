import { useCallback, useEffect, useState, type FormEvent } from "react";
import {
  can,
  createNtfyChannel,
  deleteAlertChannel,
  fetchAlertChannels,
  setAlertChannelEnabled,
  testAlertChannel,
  type AlertChannel,
} from "./api";
import { useT } from "./i18n";
import { useSession } from "./session";
import { Button, Dialog, DialogActions, Hint, Notice, Field, Input, Select, Checkbox, Card } from "./components";
import { errorMessage } from "./useApiList";

// NotificationsSettings is the Notifications category of Settings (#727): the
// delivery channels of the alerts. It lists every channel (no secret is ever
// in the answer), lets an administrator turn one on or off, send a test
// message and delete it, and adds an ntfy channel, the push message to a phone
// (#725). The topic of an ntfy channel is a secret that the hub shows once, in
// the answer that makes the channel: this page shows it once, in a dialog, and
// keeps it only in memory until the dialog is closed. Making an email or a
// webhook channel is not here yet (the API has them).
export function NotificationsSettings() {
  const t = useT();
  const session = useSession();
  const canManage = can(session?.user, "alerts.manage");
  const [channels, setChannels] = useState<AlertChannel[] | null>(null);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState<number | "form" | null>(null);
  // "choose" is the first step: automatic or custom; "custom" is the form.
  const [adding, setAdding] = useState<false | "choose" | "custom">(false);
  const [topicOf, setTopicOf] = useState<{ name: string; server: string; topic: string } | null>(null);

  // Reads the list again after a change.
  const load = useCallback(async () => {
    try {
      setChannels(await fetchAlertChannels());
    } catch (err) {
      setError(errorMessage(err));
    }
  }, []);

  useEffect(() => {
    const c = new AbortController();
    fetchAlertChannels(c.signal).then(setChannels, (err: unknown) => {
      if (!c.signal.aborted) setError(errorMessage(err));
    });
    return () => c.abort();
  }, []);

  const run = async (id: number, action: () => Promise<void>) => {
    setError("");
    setNotice("");
    setBusy(id);
    try {
      await action();
      await load();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(null);
    }
  };

  return (
    <Card as="section" variant="panel" headingId="notify-heading" title={t("settings.notify.title")}>
      <Hint>{t("settings.notify.desc")}</Hint>
      {!canManage && <Hint>{t("settings.notify.noPermission")}</Hint>}
      {error && <Notice kind="error">{error}</Notice>}
      {notice && <Notice kind="success">{notice}</Notice>}
      {channels?.length === 0 && <p>{t("settings.notify.empty")}</p>}
      {channels && channels.length > 0 && (
        <ul className="plain-list">
          {channels.map((c) => (
            <li key={c.id}>
              <strong>{c.name}</strong> · {t(`settings.notify.kind.${c.kind}`)} · {t(c.enabled ? "settings.notify.on" : "settings.notify.off")}
              {c.events.includes("automations") && <> · {t("settings.notify.event.automations")}</>}
              {c.events.includes("relay") && <> · {t("settings.notify.event.relay")}</>}
              {c.events.includes("failover") && <> · {t("settings.notify.event.failover")}</>}
              {c.ntfy?.minimal && <> · {t("settings.notify.minimal")}</>}
              <DialogActions>
                <Button
                  disabled={!canManage || busy !== null}
                  onClick={() =>
                    void run(c.id, async () => {
                      await testAlertChannel(c.id);
                      setNotice(t("settings.notify.tested", { name: c.name }));
                    })
                  }
                >
                  {busy === c.id ? t("settings.notify.testing") : t("settings.notify.test")}
                </Button>
                <Button
                  disabled={!canManage || busy !== null}
                  onClick={() => void run(c.id, async () => void (await setAlertChannelEnabled(c.id, !c.enabled)))}
                >
                  {t(c.enabled ? "settings.notify.disable" : "settings.notify.enable")}
                </Button>
                <Button variant="danger"
                 
                  disabled={!canManage || busy !== null}
                  onClick={() => {
                    if (window.confirm(t("settings.notify.deleteConfirm", { name: c.name }))) void run(c.id, () => deleteAlertChannel(c.id));
                  }}
                >
                  {t("settings.notify.delete")}
                </Button>
              </DialogActions>
            </li>
          ))}
        </ul>
      )}
      {channels?.some((c) => c.kind !== "ntfy") && <Hint>{t("settings.notify.emailHook")}</Hint>}
      <Button disabled={!canManage} onClick={() => setAdding("choose")}>
        {t("settings.notify.addNtfy")}
      </Button>

      {adding === "choose" && (
        <Dialog title={t("settings.notify.addNtfy")} onClose={() => setAdding(false)} cancelLabel={t("settings.notify.cancel")}>
          <Hint>{t("settings.notify.mode.intro")}</Hint>
          <DialogActions>
            <Button disabled title={t("settings.notify.mode.autoSoon")}>
              {t("settings.notify.mode.auto")}
            </Button>
            <Button onClick={() => setAdding("custom")}>{t("settings.notify.mode.custom")}</Button>
          </DialogActions>
          <Hint>{t("settings.notify.mode.autoSoon")}</Hint>
        </Dialog>
      )}
      {adding === "custom" && (
        <NtfyForm
          busy={busy === "form"}
          onCancel={() => setAdding(false)}
          onSubmit={async (values) => {
            setError("");
            setBusy("form");
            try {
              const made = await createNtfyChannel({ ...values, events: [...(values.alerts ? ["alerts"] : []), ...(values.automations ? ["automations"] : []), ...(values.relay ? ["relay"] : [])] });
              setAdding(false);
              if (made.generated_topic) setTopicOf({ name: made.name, server: values.server, topic: made.generated_topic });
              await load();
            } catch (err) {
              setError(errorMessage(err));
            } finally {
              setBusy(null);
            }
          }}
          error={error}
        />
      )}
      {topicOf && (
        <Dialog
          title={t("settings.notify.topicTitle")}
          description={t("settings.notify.topicBody", { name: topicOf.name, server: topicOf.server })}
          onClose={() => setTopicOf(null)}
          footer={
            <>
              <Button onClick={() => void navigator.clipboard?.writeText(topicOf.topic)}>
                {t("settings.notify.topicCopy")}
              </Button>
              <Button onClick={() => setTopicOf(null)}>
                {t("settings.notify.topicDone")}
              </Button>
            </>
          }
        >
          <p>
            <code data-testid="ntfy-topic-value">{topicOf.topic}</code>
          </p>
        </Dialog>
      )}
    </Card>
  );
}

interface NtfyValues {
  name: string;
  language: "en" | "it";
  server: string;
  topic: string;
  token: string;
  minimal: boolean;
  allowHttp: boolean;
  alerts: boolean;
  automations: boolean;
  relay: boolean;
}

function NtfyForm({ busy, error, onCancel, onSubmit }: { busy: boolean; error: string; onCancel: () => void; onSubmit: (v: NtfyValues) => Promise<void> }) {
  const t = useT();
  const [v, setV] = useState<NtfyValues>({ name: "", language: "en", server: "https://", topic: "", token: "", minimal: false, allowHttp: false, alerts: true, automations: false, relay: false });
  // The second step an http address needs: typing the word again.
  const [confirming, setConfirming] = useState(false);
  const [typed, setTyped] = useState("");
  const [noEvent, setNoEvent] = useState(false);
  const set = <K extends keyof NtfyValues>(k: K, value: NtfyValues[K]) => setV((x) => ({ ...x, [k]: value }));
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (busy) return;
    const server = v.server.trim();
    if (/^http:\/\//i.test(server) && !confirming) {
      setTyped("");
      setConfirming(true);
      return;
    }
    if (!v.alerts && !v.automations && !v.relay) {
      setNoEvent(true);
      return;
    }
    setNoEvent(false);
    void onSubmit({ ...v, name: v.name.trim(), server, topic: v.topic.trim(), token: v.token.trim(), allowHttp: confirming });
  };
  if (confirming) {
    return (
      <Dialog
        title={t("settings.notify.http.title")}
        onClose={() => setConfirming(false)}
        onSubmit={submit}
        error={error}
        cancelLabel={t("settings.notify.http.back")}
        submitLabel={t("settings.notify.http.accept")}
        submitDisabled={busy || typed.trim() !== "http"}
      >
        <Notice kind="error">{t("settings.notify.http.warning")}</Notice>
        <Field label={t("settings.notify.http.type")}>
          <Input value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" spellCheck={false} autoFocus />
        </Field>
      </Dialog>
    );
  }
  return (
    <Dialog title={t("settings.notify.addNtfy")} onClose={onCancel} onSubmit={submit} busy={busy} error={error} cancelLabel={t("settings.notify.cancel")} submitLabel={t("settings.notify.create")}>
        <Hint>{t("settings.notify.ntfy.intro")}</Hint>
        <Field label={t("settings.notify.name")} required>
          <Input value={v.name} onChange={(e) => set("name", e.target.value)} maxLength={64} autoComplete="off" />
        </Field>
        <Field label={t("settings.notify.server")} required>
          <Input type="url" value={v.server} onChange={(e) => set("server", e.target.value)} autoComplete="off" />
        </Field>
        <Field label={t("settings.notify.topic")}>
          <Input value={v.topic} onChange={(e) => set("topic", e.target.value)} autoComplete="off" spellCheck={false} />
        </Field>
        <Field label={t("settings.notify.token")}>
          <Input type="password" value={v.token} onChange={(e) => set("token", e.target.value)} autoComplete="new-password" />
        </Field>
        <Field label={t("settings.notify.language")}>
          <Select value={v.language} onChange={(e) => set("language", e.target.value === "it" ? "it" : "en")}
            options={[
              { value: "en", label: "English" },
              { value: "it", label: "Italiano" },
            ]}
          />
        </Field>
        <Field label={t("settings.notify.events")}>
          <Checkbox checked={v.alerts} onChange={(e) => set("alerts", e.target.checked)} label={t("settings.notify.event.alerts")} />
          <Checkbox checked={v.automations} onChange={(e) => set("automations", e.target.checked)} label={t("settings.notify.event.automations")} />
          <Checkbox checked={v.relay} onChange={(e) => set("relay", e.target.checked)} label={t("settings.notify.event.relay")} />
        </Field>
        {noEvent && <Notice kind="error">{t("settings.notify.eventNone")}</Notice>}
        <Checkbox checked={v.minimal} onChange={(e) => set("minimal", e.target.checked)} label={t("settings.notify.minimalLabel")} />
    </Dialog>
  );
}
