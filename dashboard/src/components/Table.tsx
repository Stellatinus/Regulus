import type { ReactNode } from "react";
import { EmptyState } from "./EmptyState";
import { RowActions } from "./RowActions";

// A column of a Table. The header text is also the `data-label` of each of its
// cells, which the narrow-screen cards show in front of the value.
export type TableColumn<R> = {
  key: string;
  header: string;
  // className of every cell: "mono", "wrap", "chips-cell", ...
  className?: string;
  // The header is kept for screen readers only and the cells carry no label
  // (a column of buttons).
  hideHeader?: boolean;
  // The tooltip of a cell.
  title?: (row: R) => string | undefined;
  render: (row: R) => ReactNode;
};

// Table is the one data table: a header row, one row per item and, below 48rem
// (NARROW, styles.css), one card per row. `actions` adds a last column whose
// header is visually hidden and whose cell holds the row's RowActions (a menu on
// narrow screens; a row whose render gives nothing has an empty cell); `empty`
// is shown instead of the table when there are no rows. `cards={false}` is for
// a small table inside a widget, which stays a table.
export function Table<R>({
  columns,
  rows,
  rowKey,
  actions,
  empty,
  cards = true,
}: {
  columns: TableColumn<R>[];
  rows: R[];
  rowKey: (row: R) => string;
  actions?: { header: string; name: (row: R) => string; render: (row: R) => ReactNode };
  empty?: ReactNode;
  cards?: boolean;
}) {
  if (rows.length === 0 && empty !== undefined) return <EmptyState>{empty}</EmptyState>;
  return (
    <table className={cards ? "cards" : undefined}>
      <thead>
        <tr>
          {columns.map((c) => (
            <th key={c.key}>{c.hideHeader ? <span className="visually-hidden">{c.header}</span> : c.header}</th>
          ))}
          {actions && (
            <th>
              <span className="visually-hidden">{actions.header}</span>
            </th>
          )}
        </tr>
      </thead>
      <tbody>
        {rows.map((r) => {
          const menu = actions?.render(r);
          return (
            <tr key={rowKey(r)}>
              {columns.map((c) => (
                <td key={c.key} data-label={c.hideHeader ? undefined : c.header} className={c.className} title={c.title?.(r)}>
                  {c.render(r)}
                </td>
              ))}
              {actions && <td>{menu ? <RowActions name={actions.name(r)}>{menu}</RowActions> : null}</td>}
            </tr>
          );
        })}
      </tbody>
    </table>
  );
}
