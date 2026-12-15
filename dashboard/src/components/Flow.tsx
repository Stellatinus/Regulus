import type { FormEventHandler, ReactNode } from "react";

// The pieces of the automation designer (V4 "Automazioni": .auto-card, .flow-chip,
// .flow-preview-canvas, .flow-node-box, .flow-connector, .editor-shell, .editor-panel,
// .editor-step-card). Each is one component with variants, so a screen that draws a flow
// (the list, the editor, a dry run) never copies one.

// FlowCard is one row of a list of flows (V4 .auto-card): at the left the name (`title`), what
// follows it on the same line (`badge`, and `meta` in the monospace font), then the strip (the
// children); at the right the `actions`. `paused` dims a flow that is switched off.
export function FlowCard({ title, label, badge, meta, actions, paused, children }: { title: ReactNode; label?: string; badge?: ReactNode; meta?: ReactNode; actions?: ReactNode; paused?: boolean; children?: ReactNode }) {
  return (
    <article className={`auto-card${paused ? " paused" : ""}`} aria-label={label}>
      <div className="auto-main">
        <div className="auto-title-row">
          <strong className="auto-name">{title}</strong>
          {badge}
          {meta && <span className="mono auto-meta">{meta}</span>}
        </div>
        {children}
      </div>
      <div className="auto-actions">{actions}</div>
    </article>
  );
}

// FlowList is the column of FlowCards (V4 .auto-list).
export function FlowList({ children }: { children: ReactNode }) {
  return <div className="auto-list">{children}</div>;
}

// FlowStrip is the little flow under a name: chips joined by arrows (V4 .auto-flow-mini).
export function FlowStrip({ children }: { children: ReactNode }) {
  return <div className="auto-flow-mini">{children}</div>;
}

// FlowArrow is the arrow between the trigger chip and the action chips; it carries no meaning for a screen reader.
export function FlowArrow() {
  return (
    <span className="flow-arrow" aria-hidden="true">
      →
    </span>
  );
}

// FlowChip is one step in a strip: `variant` trigger (amber), action (the mesh colour) or plain.
export type FlowVariant = "trigger" | "requires" | "action";

export function FlowChip({ variant, children }: { variant?: FlowVariant; children: ReactNode }) {
  return <span className={`flow-chip${variant ? ` ${variant}` : ""}`}>{children}</span>;
}

// FlowCanvas is the dotted board that shows a flow as boxes joined by connectors (V4
// .flow-preview-canvas). `label` names the group for a screen reader.
export function FlowCanvas({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flow-preview-canvas" role="group" aria-label={label}>
      {children}
    </div>
  );
}

// FlowNode is one box of the canvas: a `kind` word in the colour of its `variant` (trigger
// amber, requires green, action the mesh colour), a title and a line of detail; `mono` writes
// the detail in the monospace font (a target, an expression); `joined` draws a connector above
// it, from the node before.
export function FlowNode({ variant, kind, title, detail, mono, joined }: { variant: FlowVariant; kind: string; title: ReactNode; detail?: ReactNode; mono?: boolean; joined?: boolean }) {
  return (
    <>
      {joined && <FlowConnector />}
      <div className={`flow-node-box ${variant}`}>
        <div className="flow-node-kind">{kind}</div>
        <div className="flow-node-title">{title}</div>
        {detail && <div className={`flow-node-detail${mono ? " mono" : ""}`}>{detail}</div>}
      </div>
    </>
  );
}

// FlowConnector is the line with an arrow between two nodes; it is only a drawing, the order is the order of the nodes.
export function FlowConnector() {
  return <div className="flow-connector" aria-hidden="true" />;
}

// EditorShell puts the form and its preview side by side (V4 .editor-shell); one column on a
// narrow screen. With `onSubmit` it is a <form> (`id` lets a button in the page header submit it).
export function EditorShell({ id, onSubmit, children }: { id?: string; onSubmit?: FormEventHandler<HTMLFormElement>; children: ReactNode }) {
  return onSubmit ? (
    <form id={id} className="editor-shell" onSubmit={onSubmit} noValidate>
      {children}
    </form>
  ) : (
    <div id={id} className="editor-shell">
      {children}
    </div>
  );
}

// EditorAside is the column beside the form: the canvas and what goes under it.
export function EditorAside({ children }: { children: ReactNode }) {
  return <div className="editor-aside">{children}</div>;
}

// EditorPanel is the framed column of an editor's fields (V4 .editor-panel).
export function EditorPanel({ label, children }: { label?: string; children: ReactNode }) {
  return (
    <div className="editor-panel" role={label ? "group" : undefined} aria-label={label}>
      {children}
    </div>
  );
}

// EditorBar is a heading line of an editor with one action at its right ("Actions to run", "+ Add an action").
export function EditorBar({ label, action }: { label: string; action?: ReactNode }) {
  return (
    <div className="editor-bar">
      <span className="form-label">{label}</span>
      {action}
    </div>
  );
}

// StepCard is one numbered step of an editor (V4 .editor-step-card): a small mono label, an
// optional remove button at its right, then the fields.
export function StepCard({ label, remove, groupLabel, children }: { label: string; remove?: ReactNode; groupLabel?: string; children: ReactNode }) {
  return (
    <div className="editor-step-card" role="group" aria-label={groupLabel ?? label}>
      <div className="editor-step-head">
        <span className="mono">{label}</span>
        {remove}
      </div>
      {children}
    </div>
  );
}
