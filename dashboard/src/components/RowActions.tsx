import type { ReactNode } from "react";
import { useT } from "../i18n";
import { NARROW, useMediaQuery } from "./useMediaQuery";

// RowActions shows a table row's actions side by side on wide screens and in
// a menu ("Actions") on narrow ones, where the table becomes cards.
export function RowActions({ name, children }: { name: string; children: ReactNode }) {
  const t = useT();
  const narrow = useMediaQuery(NARROW);
  if (!narrow) return <div className="row-actions">{children}</div>;
  return (
    <details className="row-menu">
      <summary aria-label={t("ui.actionsFor", { name })}>{t("ui.actions")}</summary>
      <div className="row-actions">{children}</div>
    </details>
  );
}
