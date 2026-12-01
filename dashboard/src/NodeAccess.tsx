import { useState } from "react";
import { displayName, statusLabel } from "./AgentList";
import type { Agent } from "./api";
import { useT } from "./i18n";

// The SSH terminal and the File editor of the node window, drawn as design
// v3.2 draws them (buildNodeSshTabHtml and buildNodeFilesTabHtml in
// docs/design-system/regulus-console-v3.2.html). Neither works yet: there is
// no node access (#236, #237), so every control is off and a note says so. The
// design's example content (a fake shell session, example files) is not
// copied.

// The quick commands of the design's terminal.
const QUICK_COMMANDS = ["uname -a", "uptime", "df -h", "free -h", "systemctl", "ls", "clear"];

// TerminalPart holds the terminals of a node (#612). One takes the whole part,
// two share it side by side, three or more get a bar of tabs on top and show
// the chosen one. On a phone only one is shown at a time, with the same bar
// (two get it too there). Each terminal will be its own session on the node
// (#52); until the node access exists they only hold the layout.
export function TerminalPart({ agent }: { agent: Agent }) {
  const t = useT();
  const [ids, setIds] = useState<number[]>([1]);
  const [next, setNext] = useState(2);
  const [chosen, setChosen] = useState(1);
  const active = ids.includes(chosen) ? chosen : (ids[0] ?? 0);
  const count = ids.length;
  const layout = count <= 1 ? "one" : count === 2 ? "two" : "many";
  const add = () => {
    setIds([...ids, next]);
    setChosen(next);
    setNext(next + 1);
  };
  const close = (id: number) => {
    const rest = ids.filter((x) => x !== id);
    setIds(rest);
    if (chosen === id) setChosen(rest[0] ?? 0);
  };
  const number = (id: number) => ids.indexOf(id) + 1;
  return (
    <div className="node-body single terminals" data-layout={layout}>
      <div className="terminal-bar" role="tablist" aria-label={t("nodes.terminal.tabs")}>
        {count >= 2 && ids.map((id) => (
          <button key={id} type="button" role="tab" aria-selected={id === active} className="terminal-tab" onClick={() => setChosen(id)}>
            {t("nodes.terminal.tab", { n: number(id) })}
          </button>
        ))}
        <button type="button" className="terminal-add" onClick={add} aria-label={t("nodes.terminal.add")} title={t("nodes.terminal.add")}>
          +
        </button>
      </div>
      {count === 0 ? (
        <div className="terminal-empty">
          <p>{t("nodes.terminal.empty")}</p>
          <button type="button" onClick={add}>
            {t("nodes.terminal.add")}
          </button>
        </div>
      ) : (
        <div className="terminal-grid">
          {ids.map((id) => (
            <div key={id} className="terminal-slot" data-active={id === active ? "true" : "false"}>
              <Terminal agent={agent} label={t("nodes.terminal.tab", { n: number(id) })} onClose={() => close(id)} closeLabel={t("nodes.terminal.close", { n: number(id) })} />
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

function Terminal({ agent, label, onClose, closeLabel }: { agent: Agent; label: string; onClose: () => void; closeLabel: string }) {
  const t = useT();
  const name = displayName(agent).toLowerCase();
  const prompt = `${name}:~$`;
  return (
    <div className="ssh-shell" role="group" aria-label={label}>
      <div className="ssh-topbar">
        <div style={{ display: "flex", alignItems: "center", gap: 10 }}>
          <div className="ssh-dots" aria-hidden="true">
            <span className="ssh-dot" style={{ background: "#ef4444" }} />
            <span className="ssh-dot" style={{ background: "#f59e0b" }} />
            <span className="ssh-dot" style={{ background: "#10b981" }} />
          </div>
          <span className="mono" style={{ fontSize: 11.5, color: "#9aa3b5" }}>
            {t("nodes.terminal.target", { name, host: agent.hostname || agent.id })}
          </span>
        </div>
        <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
          <span className="status-pill offline">
            <span className="status-dot offline" aria-hidden="true" />
            {t("nodes.terminal.state")}
          </span>
          <button type="button" className="terminal-close" onClick={onClose} aria-label={closeLabel} title={closeLabel}>
            ×
          </button>
        </div>
      </div>
      <div className="ssh-quick-bar">
        <span className="mono" style={{ fontSize: 10.5, color: "var(--faint)", marginRight: 4 }}>
          {t("nodes.terminal.quick")}
        </span>
        {QUICK_COMMANDS.map((cmd) => (
          <button key={cmd} type="button" className="ssh-chip" disabled>
            {cmd}
          </button>
        ))}
      </div>
      <div className="ssh-output" role="status">
        {t("nodes.terminal.body")}
      </div>
      <form className="ssh-input-bar" onSubmit={(e) => e.preventDefault()}>
        <span className="ssh-prompt">{prompt}</span>
        <input className="ssh-input" type="text" autoComplete="off" disabled aria-label={t("nodes.terminal.input")} placeholder={t("nodes.terminal.placeholder")} />
      </form>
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
              <button type="button" className="crumb-btn current" disabled>
                /
              </button>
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
            <button type="button" className="primary-cta-btn" disabled>
              {t("nodes.files.uploadButton")}
            </button>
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
              <button type="button" className="action-btn" disabled>
                {t("nodes.files.download")}
              </button>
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
