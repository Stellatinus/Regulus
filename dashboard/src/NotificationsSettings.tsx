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
import { Modal } from "./ui";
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
    <section className="panel" aria-labelledby="notify-heading">
      <h3 id="notify-heading">{t("settings.notify.title")}</h3>
      <p className="hint">{t("settings.notify.desc")}</p>
      {!canManage && <p className="hint">{t("settings.notify.noPermission")}</p>}
      {error && <p role="alert">{error}</p>}
      {notice && <p role="status">{notice}</p>}
      {channels?.length === 0 && <p>{t("settings.notify.empty")}</p>}
      {channels && channels.length > 0 && (
        <ul className="plain-list">
          {channels.map((c) => (
            <li key={c.id}>
              <strong>{c.name}</strong> · {t(`settings.notify.kind.${c.kind}`)} · {t(c.enabled ? "settings.notify.on" : "settings.notify.off")}
              {c.ntfy?.minimal && <> · {t("settings.notify.minimal")}</>}
              <div className="dialog-actions">
                <button
                  type="button"
                  disabled={!canManage || busy !== null}
                  onClick={() =>
                    void run(c.id, async () => {
                      await testAlertChannel(c.id);
                      setNotice(t("settings.notify.tested", { name: c.name }));
                    })
                  }
                >
                  {busy === c.id ? t("settings.notify.testing") : t("settings.notify.test")}
                </button>
                <button
                  type="button"
                  disabled={!canManage || busy !== null}
                  onClick={() => void run(c.id, async () => void (await setAlertChannelEnabled(c.id, !c.enabled)))}
                >
                  {t(c.enabled ? "settings.notify.disable" : "settings.notify.enable")}
                </button>
                <button
                  type="button"
                  className="danger"
                  disabled={!canManage || busy !== null}
                  onClick={() => {
                    if (window.confirm(t("settings.notify.deleteConfirm", { name: c.name }))) void run(c.id, () => deleteAlertChannel(c.id));
                  }}
                >
                  {t("settings.notify.delete")}
                </button>
              </div>
            </li>
          ))}
        </ul>
      )}
      {channels?.some((c) => c.kind !== "ntfy") && <p className="hint">{t("settings.notify.emailHook")}</p>}
      <button type="button" disabled={!canManage} onClick={() => setAdding("choose")}>
        {t("settings.notify.addNtfy")}
      </button>

      {adding === "choose" && (
        <Modal labelId="ntfy-mode" onClose={() => setAdding(false)}>
          <h3 id="ntfy-mode">{t("settings.notify.addNtfy")}</h3>
          <p className="hint">{t("settings.notify.mode.intro")}</p>
          <div className="dialog-actions">
            <button type="button" disabled title={t("settings.notify.mode.autoSoon")}>
              {t("settings.notify.mode.auto")}
            </button>
            <button type="button" onClick={() => setAdding("custom")}>
              {t("settings.notify.mode.custom")}
            </button>
          </div>
          <p className="hint">{t("settings.notify.mode.autoSoon")}</p>
          <div className="dialog-actions">
            <button type="button" onClick={() => setAdding(false)}>
              {t("settings.notify.cancel")}
            </button>
          </div>
        </Modal>
      )}
      {adding === "custom" && (
        <NtfyForm
          busy={busy === "form"}
          onCancel={() => setAdding(false)}
          onSubmit={async (values) => {
            setError("");
            setBusy("form");
            try {
              const made = await createNtfyChannel(values);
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
        <Modal labelId="ntfy-topic" onClose={() => setTopicOf(null)}>
          <h3 id="ntfy-topic">{t("settings.notify.topicTitle")}</h3>
          <p>{t("settings.notify.topicBody", { name: topicOf.name, server: topicOf.server })}</p>
          <p>
            <code data-testid="ntfy-topic-value">{topicOf.topic}</code>
          </p>
          <div className="dialog-actions">
            <button type="button" onClick={() => void navigator.clipboard?.writeText(topicOf.topic)}>
              {t("settings.notify.topicCopy")}
            </button>
            <button type="button" onClick={() => setTopicOf(null)}>
              {t("settings.notify.topicDone")}
            </button>
          </div>
        </Modal>
      )}
    </section>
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
}

function NtfyForm({ busy, error, onCancel, onSubmit }: { busy: boolean; error: string; onCancel: () => void; onSubmit: (v: NtfyValues) => Promise<void> }) {
  const t = useT();
  const [v, setV] = useState<NtfyValues>({ name: "", language: "en", server: "https://", topic: "", token: "", minimal: false, allowHttp: false });
  // The second step an http address needs: typing the word again.
  const [confirming, setConfirming] = useState(false);
  const [typed, setTyped] = useState("");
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
    void onSubmit({ ...v, name: v.name.trim(), server, topic: v.topic.trim(), token: v.token.trim(), allowHttp: confirming });
  };
  if (confirming) {
    return (
      <Modal labelId="ntfy-http" onClose={() => setConfirming(false)}>
        <form onSubmit={submit}>
          <h3 id="ntfy-http">{t("settings.notify.http.title")}</h3>
          <p role="alert">{t("settings.notify.http.warning")}</p>
          <label>
            {t("settings.notify.http.type")}
            <input value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" spellCheck={false} autoFocus />
          </label>
          {error && <p role="alert">{error}</p>}
          <div className="dialog-actions">
            <button type="button" onClick={() => setConfirming(false)}>
              {t("settings.notify.http.back")}
            </button>
            <button type="submit" disabled={busy || typed.trim() !== "http"}>
              {t("settings.notify.http.accept")}
            </button>
          </div>
        </form>
      </Modal>
    );
  }
  return (
    <Modal labelId="ntfy-form" onClose={onCancel}>
      <form onSubmit={submit}>
        <h3 id="ntfy-form">{t("settings.notify.addNtfy")}</h3>
        <p className="hint">{t("settings.notify.ntfy.intro")}</p>
        <label>
          {t("settings.notify.name")}
          <input value={v.name} onChange={(e) => set("name", e.target.value)} required maxLength={64} autoComplete="off" />
        </label>
        <label>
          {t("settings.notify.server")}
          <input type="url" value={v.server} onChange={(e) => set("server", e.target.value)} required autoComplete="off" />
        </label>
        <label>
          {t("settings.notify.topic")}
          <input value={v.topic} onChange={(e) => set("topic", e.target.value)} autoComplete="off" spellCheck={false} />
        </label>
        <label>
          {t("settings.notify.token")}
          <input type="password" value={v.token} onChange={(e) => set("token", e.target.value)} autoComplete="new-password" />
        </label>
        <label>
          {t("settings.notify.language")}
          <select value={v.language} onChange={(e) => set("language", e.target.value === "it" ? "it" : "en")}>
            <option value="en">English</option>
            <option value="it">Italiano</option>
          </select>
        </label>
        <label>
          <input type="checkbox" checked={v.minimal} onChange={(e) => set("minimal", e.target.checked)} /> {t("settings.notify.minimalLabel")}
        </label>
        {error && <p role="alert">{error}</p>}
        <div className="dialog-actions">
          <button type="button" onClick={onCancel}>
            {t("settings.notify.cancel")}
          </button>
          <button type="submit" disabled={busy}>
            {t("settings.notify.create")}
          </button>
        </div>
      </form>
    </Modal>
  );
}
