import { useEffect, useState, type ReactNode } from "react";
import { displayName, statusLabel } from "./AgentList";
import { apiErrorText, fetchSshStatus, type Agent, type SshStatus } from "./api";
import { useT } from "./i18n";
import { useCan } from "./session";
import { TerminalsPart } from "./nodes/terminals";
import { Button, StatusBadge, type StatusState } from "./components";

// The SSH terminal and the File editor of the node window, drawn as design
// v3.2 draws them (buildNodeSshTabHtml and buildNodeFilesTabHtml in
// docs/design-system/regulus-console-v3.2.html). The terminal is real: this
// file decides whether it can be used (the role, the node's own SSH switch)
// and shows the reason when not; TerminalsPart draws the terminals. The File
// editor is not built yet (#237): every control is off and a note says so.

type SshView = { kind: "loading" } | { kind: "error"; message: string } | { kind: "ok"; status: SshStatus };

export function TerminalPart({ agent }: { agent: Agent }) {
  const t = useT();
  const allowed = useCan("terminal.open");
  const canSettings = useCan("settings.view");
  const [again, setAgain] = useState(0);
  // The answer for one node and one check; an older one counts as loading.
  const key = `${agent.id}:${again}`;
  const [result, setResult] = useState<{ key: string; view: SshView } | null>(null);
  const ssh: SshView = result?.key === key ? result.view : { kind: "loading" };
  useEffect(() => {
    if (!allowed) return;
    const controller = new AbortController();
    fetchSshStatus(agent.id, controller.signal).then(
      (status) => setResult({ key, view: { kind: "ok", status } }),
      (err: unknown) => {
        if (!controller.signal.aborted) setResult({ key, view: { kind: "error", message: apiErrorText(t, err) } });
      },
    );
    return () => controller.abort();
    // the language does not refetch
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key, allowed]);

  // On plain HTTP from another machine the hub refuses every terminal request
  // (docs/node-access.md): the action is shown off, with why and how to get
  // HTTPS, instead of failing after the click (#710). The hub decides, since
  // it knows its trusted proxy and the Settings switch; the page's own
  // protocol only backs that up with an older hub that does not say.
  const insecure = ssh.kind === "ok" && (ssh.status.terminal_insecure === true || (ssh.status.terminal_insecure === undefined && !window.isSecureContext && !isLoopbackHost(window.location.hostname)));
  if (allowed && ssh.kind === "ok" && ssh.status.state === "on" && !insecure) return <TerminalsPart agent={agent} />;

  const name = displayName(agent).toLowerCase();
  const recheck = (
    <Button variant="action" onClick={() => setAgain((n) => n + 1)}>
      {t("nodes.terminal.card.recheck")}
    </Button>
  );
  const installCommand = <code className="ssh-command mono">{t("nodes.terminal.card.installCommand")}</code>;
  const startCommand = <code className="ssh-command mono">{t("nodes.terminal.card.startCommand")}</code>;
  const command = <code className="ssh-command mono">{t("nodes.terminal.card.offCommand")}</code>;
  // The key is generated again, so the hub gets a new one (enable alone keeps the old key).
  const rotateCommand = <code className="ssh-command mono">{t("nodes.terminal.card.rotateCommand")}</code>;
  let pill: { cls: StatusState; text: string };
  let card: ReactNode;
  if (!allowed) {
    pill = { cls: "offline", text: t("nodes.terminal.pill.noAccess") };
    card = <StateCard title={t("nodes.terminal.card.noAccessTitle")}>{t("nodes.terminal.card.noAccessBody")}</StateCard>;
  } else if (ssh.kind === "loading") {
    pill = { cls: "stale", text: t("nodes.terminal.pill.loading") };
    card = <StateCard>{t("nodes.terminal.card.loading")}</StateCard>;
  } else if (ssh.kind === "error") {
    pill = { cls: "offline", text: t("nodes.terminal.pill.off") };
    card = (
      <StateCard action={recheck}>
        <span role="alert">{t("nodes.terminal.card.loadError", { message: ssh.message })}</span>
      </StateCard>
    );
  } else if (insecure && ssh.status.state === "on") {
    pill = { cls: "stale", text: t("nodes.terminal.pill.needsHttps") };
    card = <HttpsCard recheck={recheck} canSettings={canSettings} />;
  } else if (ssh.status.state === "unsupported") {
    pill = { cls: "stale", text: t("nodes.terminal.pill.unsupported") };
    card = <StateCard title={t("nodes.terminal.card.unsupportedTitle")}>{t("nodes.terminal.card.unsupportedBody")}</StateCard>;
  } else if (ssh.status.state === "key_missing") {
    pill = { cls: "stale", text: t("nodes.terminal.pill.keyMissing") };
    card = (
      <StateCard title={t("nodes.terminal.card.keyMissingTitle")} action={recheck}>
        {t("nodes.terminal.card.keyMissingBody")} {rotateCommand}
      </StateCard>
    );
  } else {
    pill = { cls: "offline", text: t("nodes.terminal.pill.off") };
    const sshd = ssh.status.sshd;
    card = (
      <StateCard title={t("nodes.terminal.card.offTitle")} action={recheck}>
        {sshd === "missing" || sshd === "stopped" ? (
          <span className="ssh-missing" role="alert">
            {t(sshd === "missing" ? "nodes.terminal.card.sshdMissing" : "nodes.terminal.card.sshdStopped")}
          </span>
        ) : null}
        {t("nodes.terminal.card.offIntro")}
        <ol className="ssh-steps">
          <li>
            {t("nodes.terminal.card.step1")} {installCommand} {startCommand}
          </li>
          <li>
            {t("nodes.terminal.card.step2")} {command}
          </li>
          <li>{t("nodes.terminal.card.step3")}</li>
        </ol>
        {t("nodes.terminal.card.offWhat")}
      </StateCard>
    );
  }
  return (
    <div className="node-body fill term-part">
      <div className="ssh-shell">
        <div className="ssh-topbar">
          <div className="ssh-topbar-left">
            <div className="ssh-dots" aria-hidden="true">
              <span className="ssh-dot red" />
              <span className="ssh-dot amber" />
              <span className="ssh-dot green" />
            </div>
            <span className="mono ssh-target">{t("nodes.terminal.target", { user: "regulus-ssh", name, host: agent.hostname || agent.id })}</span>
          </div>
          <StatusBadge variant="pill" state={pill.cls}>
            {pill.text}
          </StatusBadge>
        </div>
        {card}
      </div>
    </div>
  );
}

// isLoopbackHost: the page is served by this very machine (localhost, 127.x, ::1).
const isLoopbackHost = (host: string) => host === "localhost" || host === "[::1]" || host === "::1" || /^127\./.test(host);

// Where "Reaching the dashboard" explains HTTPS, until Regulus has a site of its own (#666).
export const HTTPS_DOC_URL = "https://github.com/Stellatinus/Regulus/blob/main/docs/installation.md#reaching-the-dashboard";

// HttpsCard is the card of a terminal the browser cannot use because the
// dashboard is on plain HTTP (#710): a disabled New terminal, the reason, and
// how to get HTTPS. Terminal bytes never cross plain HTTP unless an
// administrator accepted that in Settings, Security.
function HttpsCard({ recheck, canSettings }: { recheck: ReactNode; canSettings: boolean }) {
  const t = useT();
  return (
    <StateCard title={t("nodes.terminal.card.httpsTitle")} action={recheck}>
      <p>{t("nodes.terminal.card.httpsBody")}</p>
      <ol className="ssh-steps">
        <li>{t("nodes.terminal.card.httpsStep1")}</li>
        <li>{t("nodes.terminal.card.httpsStep2")}</li>
        <li>{t("nodes.terminal.card.httpsStep3")}</li>
      </ol>
      <p>
        <a href={HTTPS_DOC_URL} target="_blank" rel="noreferrer">
          {t("nodes.terminal.card.httpsDocs")}
        </a>
        {canSettings && (
          <>
            {" · "}
            <a href="#/settings/security">{t("nodes.terminal.card.httpsSettings")}</a>
          </>
        )}
      </p>
      <Button disabled aria-describedby="terminal-https-reason" title={t("nodes.terminal.card.httpsReason")}>
        {t("nodes.terminal.tabs.new")}
      </Button>
      <span id="terminal-https-reason" className="muted">
        {" "}
        {t("nodes.terminal.card.httpsReason")}
      </span>
    </StateCard>
  );
}

function StateCard({ title, action, children }: { title?: string; action?: ReactNode; children: ReactNode }) {
  return (
    <div className="ssh-state-card" role="status">
      {title && <strong>{title}</strong>}
      <div className="ssh-state-body">{children}</div>
      {action}
    </div>
  );
}

export function FilesPart({ agent }: { agent: Agent }) {
  const t = useT();
  return (
    <div className="node-body single">
      <div className="files-shell">
        <div className="file-browser-panel">
          <div className="file-panel-head">
            <div className="file-breadcrumb">
              <Button className="crumb-btn current" disabled>
                /
              </Button>
            </div>
            <span className="mono" style={{ fontSize: 10.5, color: "var(--faint)" }}>
              {t("nodes.files.entries", { count: 0 })}
            </span>
          </div>
          <div className="upload-dropzone">
            <div>
              <div style={{ fontWeight: 600, color: "var(--ink)" }}>{t("nodes.files.upload")}</div>
              <div style={{ fontSize: 11, color: "var(--faint)" }}>{t("nodes.files.uploadNote")}</div>
            </div>
            <Button variant="cta" disabled>
              {t("nodes.files.uploadButton")}
            </Button>
          </div>
          <div className="file-list">
            <div className="file-empty" role="status">
              {t("nodes.files.body", { name: displayName(agent), state: statusLabel(agent, t) })}
            </div>
          </div>
        </div>
        <div className="file-editor-panel">
          <div className="file-panel-head">
            <div style={{ minWidth: 0 }}>
              <span className="mono" style={{ fontSize: 12.5, fontWeight: 600, color: "var(--ink)" }}>
                {t("nodes.files.select")}
              </span>
              <div style={{ fontSize: 11, color: "var(--faint)", marginTop: 2 }}>{t("nodes.files.hint")}</div>
            </div>
            <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
              <Button variant="action" disabled>
                {t("nodes.files.download")}
              </Button>
            </div>
          </div>
          <div className="code-editor-empty">
            <svg width="32" height="32" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.4" style={{ opacity: 0.55 }} aria-hidden="true" focusable="false">
              <path d="M3 6.5A2 2 0 0 1 5 4.5h4.2l1.8 2h8A2 2 0 0 1 21 8.5v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-11Z" />
            </svg>
            <strong>{t("nodes.files.none")}</strong>
            <div>{t("nodes.files.noneHint")}</div>
          </div>
        </div>
      </div>
    </div>
  );
}
