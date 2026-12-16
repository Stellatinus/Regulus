import { useEffect, useRef } from "react";
import { Switch } from "./Field";

export type LogLevel = "info" | "warn" | "error";
export type LogLine = { id?: string | number; text: string; time?: string; level?: LogLevel };

// LogViewer is a list of the last log lines, with a switch that keeps the newest line in view.
// It shows what it is given: the page fetches the lines and keeps the last ones (`lines` is the
// whole list, in order, oldest first); the viewer fetches nothing and writes no text.
// `follow` and `onFollowChange` are the switch (controlled). While following, the list scrolls
// to the end whenever the lines change; scrolling up by hand turns following off, so the person
// reads in peace. The list is a focusable `role="log"` region: the arrow, Page and Home/End keys
// scroll it. `label` names the list, `followLabel` the switch, `empty` is shown with no lines.
// `level` colours a line (and `levelLabels` says it in words for a screen reader).
export function LogViewer({
  lines,
  label,
  followLabel,
  follow,
  onFollowChange,
  empty,
  levelLabels,
  id = "log-viewer",
}: {
  lines: LogLine[];
  label: string;
  followLabel: string;
  follow: boolean;
  onFollowChange: (on: boolean) => void;
  empty: string;
  levelLabels?: Partial<Record<LogLevel, string>>;
  id?: string;
}) {
  const list = useRef<HTMLDivElement>(null);
  const programmatic = useRef(false);

  useEffect(() => {
    const el = list.current;
    if (!follow || !el) return;
    programmatic.current = true;
    el.scrollTop = el.scrollHeight;
  }, [follow, lines]);

  const onScroll = () => {
    const el = list.current;
    if (!el) return;
    if (programmatic.current) {
      programmatic.current = false;
      return;
    }
    // A person moved away from the end: stop following.
    if (follow && el.scrollHeight - el.scrollTop - el.clientHeight > 4) onFollowChange(false);
  };

  return (
    <div className="log-viewer">
      <div className="log-viewer-bar">
        <label className="log-viewer-follow" htmlFor={`${id}-follow`}>
          <Switch id={`${id}-follow`} checked={follow} onChange={onFollowChange} />
          <span>{followLabel}</span>
        </label>
      </div>
      <div ref={list} className="log-viewer-list" role="log" aria-label={label} tabIndex={0} onScroll={onScroll}>
        {lines.length === 0 ? (
          <p className="log-viewer-empty">{empty}</p>
        ) : (
          lines.map((l, i) => (
            <div key={l.id ?? i} className={l.level ? `log-line ${l.level}` : "log-line"}>
              {l.time ? <time className="log-time">{l.time}</time> : null}
              {l.level && levelLabels?.[l.level] ? <span className="visually-hidden">{levelLabels[l.level]}: </span> : null}
              <span className="log-text">{l.text}</span>
            </div>
          ))
        )}
      </div>
    </div>
  );
}
