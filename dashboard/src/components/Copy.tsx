import { useState } from "react";
import { useT } from "../i18n";

// copyText puts text in the clipboard. The clipboard API exists only on
// secure origins (HTTPS or localhost), and a hub reached over plain HTTP by
// address has none: then it resolves false, so the caller can say how to
// copy by hand, and never throws.
export async function copyText(text: string): Promise<boolean> {
  try {
    if (!window.isSecureContext || !navigator.clipboard) return false;
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    return false;
  }
}

// CopyIconButton copies a value from a button that is only an icon: it has an
// accessible name and a tooltip (label), takes a square of its own and never
// grows with its text. It shows a check for a moment and says "Copied" to
// screen readers. It tells the caller the result, so that a failure can be
// written where the caller has room (under the command, #427) instead of
// beside the button.
export function CopyIconButton({
  text,
  label,
  copiedLabel,
  onResult,
}: {
  text: string;
  label: string;
  copiedLabel?: string;
  onResult?: (ok: boolean) => void;
}) {
  const t = useT();
  const [copied, setCopied] = useState(false);
  return (
    <>
      <button
        type="button"
        className="icon-button"
        aria-label={label}
        title={label}
        onClick={() =>
          void copyText(text).then((ok) => {
            setCopied(ok);
            onResult?.(ok);
          })
        }
      >
        <svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true" focusable="false" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round">
          {copied ? (
            <path d="M3 8.5l3.2 3.2L13 4.8" />
          ) : (
            <>
              <rect x="5.5" y="5.5" width="8" height="8" rx="1.5" />
              <path d="M10.5 5.5V3.5a1.5 1.5 0 0 0-1.5-1.5H3.5A1.5 1.5 0 0 0 2 3.5V9a1.5 1.5 0 0 0 1.5 1.5h2" />
            </>
          )}
        </svg>
      </button>
      <span role="status" className="visually-hidden">
        {copied ? (copiedLabel ?? t("ui.copied")) : ""}
      </span>
    </>
  );
}

// CopyButton copies a value and says "Copied", or, where the browser cannot
// copy, tells the user to select the text and copy it by hand.
export function CopyButton({ text, label, copiedLabel }: { text: string; label: string; copiedLabel?: string }) {
  const t = useT();
  const [state, setState] = useState<"idle" | "copied" | "manual">("idle");
  return (
    <>
      <button type="button" onClick={() => void copyText(text).then((ok) => setState(ok ? "copied" : "manual"))}>
        {state === "copied" ? (copiedLabel ?? t("ui.copied")) : label}
      </button>
      {state === "manual" && (
        <span role="status" className="hint">
          {t("ui.copyManual")}
        </span>
      )}
    </>
  );
}
