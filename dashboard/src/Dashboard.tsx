import { Component, useState, type ErrorInfo, type ReactNode } from "react";
import { addWidget, moveWidget, orderOf, removeWidget, setWidgetConfig, type DashboardLayout, type WidgetInstance } from "./layout";
import { useT } from "./i18n";
import { useCan, useSession } from "./session";
import { useDashboardLayout, type SaveState } from "./useDashboardLayout";
import { canOpen } from "./access";
import { useRoster } from "./live";
import { registry as defaultRegistry } from "./widgets";
import { bentoSize, CORE_GROUP, widgetDescription, widgetTitle, type WidgetDefinition, type WidgetRegistry } from "./widgets/registry";
import { BentoCard, type CardMove, BentoGrid, Button, DetailsDialog, EmptyState, Notice, SegmentedTabs, StatusBadge, WelcomeHero, WidgetGroup, WidgetOption, Row } from "./components";

interface Props {
  registry?: WidgetRegistry;
  saveDelayMs?: number;
}

// Dashboard is the home page, drawn as design V5 (#1472): a clean welcome
// head with icon-only Customize button to the left of Admin/User view toggle,
// an Admin Status Strip, and a bento grid of widgets.
export function Dashboard({ registry = defaultRegistry, saveDelayMs }: Props) {
  const t = useT();
  const session = useSession();
  // Every widget shows servers: without servers.read they are not drawn (UX-3).
  const seesServers = canOpen(session?.user, "nodes");
  const canEdit = useCan("layout.edit") && seesServers;
  const { loaded, saveState, update, reset } = useDashboardLayout(registry, {
    saveDelayMs,
    onUnauthorized: session?.expired,
  });
  const agents = useRoster();
  const [picking, setPicking] = useState(false);
  const [viewMode, setViewMode] = useState<"admin" | "user">("admin");
  // The last move: which card and which button, to keep the focus there, and the words for a screen reader.
  const [moved, setMoved] = useState<{ i: string; dir: -1 | 1; said: string } | null>(null);

  if (loaded.status === "loading") return <p>{t("servers.loading")}</p>;
  if (loaded.status === "error") return <Notice kind="error">{t("servers.dashboard.loadError", { message: loaded.message })}</Notice>;
  const layout = loaded.layout;
  const user = session?.user;
  const isAdminView = canEdit && viewMode === "admin";
  const onlineCount = agents.filter((a) => a.status === "connected").length;
  const offlineAgents = agents.filter((a) => a.status !== "connected");

  const order = orderOf(layout);
  const moveCard = (w: WidgetInstance, dir: -1 | 1) => {
    const next = moveWidget(layout, w.i, dir);
    if (next === layout) return;
    const def = registry.get(w.type);
    const title = def ? widgetTitle(def, t) : w.type;
    const position = orderOf(next).findIndex((o) => o.i === w.i) + 1;
    update(next);
    setMoved({ i: w.i, dir, said: t("servers.dashboard.movedTo", { title, position, total: next.widgets.length }) });
  };

  const customize = canEdit && (
    <Button
      variant="action"
      size="icon"
      aria-label={t("servers.dashboard.customize")}
      title={t("servers.dashboard.customize")}
      onClick={() => setPicking(true)}
    >
      <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
        <line x1="4" y1="21" x2="4" y2="14" />
        <line x1="4" y1="10" x2="4" y2="3" />
        <line x1="12" y1="21" x2="12" y2="12" />
        <line x1="12" y1="8" x2="12" y2="3" />
        <line x1="20" y1="21" x2="20" y2="16" />
        <line x1="20" y1="12" x2="20" y2="3" />
        <line x1="1" y1="14" x2="7" y2="14" />
        <line x1="9" y1="8" x2="15" y2="8" />
        <line x1="17" y1="16" x2="23" y2="16" />
      </svg>
    </Button>
  );

  return (
    <section aria-label={t("servers.dashboard.label")}>
      <WelcomeHero
        badge={t("servers.dashboard.badge", { role: user?.role ?? "" })}
        title={t("servers.dashboard.welcome", { name: user?.username ?? "" })}
        subtitle={t("servers.dashboard.sub")}
        actions={
          <>
            <SaveStatus state={saveState} />
            {customize}
            {canEdit && (
              <SegmentedTabs
                kind="buttons"
                compact
                label={t("servers.dashboard.label")}
                value={viewMode}
                onChange={(v) => setViewMode(v as "admin" | "user")}
                items={[
                  { id: "admin", label: t("servers.dashboard.adminView") },
                  { id: "user", label: t("servers.dashboard.userView") },
                ]}
              />
            )}
          </>
        }
      />

      {isAdminView && agents.length > 0 && (
        <Row gap={8} wrap mb={16}>
          <a href="#/servers">
            <StatusBadge variant="pill" tone="ok">
              {t("servers.dashboard.nodesOnline", { online: onlineCount, total: agents.length })}
            </StatusBadge>
          </a>
          {offlineAgents.slice(0, 3).map((a) => (
            <a key={a.id} href={`#/servers/${encodeURIComponent(a.id)}`}>
              <StatusBadge variant="pill" tone="warn">
                {t("servers.dashboard.nodeOffline", { name: a.name || a.hostname || a.id })}
              </StatusBadge>
            </a>
          ))}
        </Row>
      )}

      {!seesServers ? null : layout.widgets.length === 0 ? (
        <EmptyState>
          {t("servers.dashboard.empty")}
        </EmptyState>
      ) : (
        <BentoGrid>
          {order.map((w, at) => (
            <Card
              key={w.i}
              widget={w}
              move={
                isAdminView
                  ? {
                      onEarlier: () => moveCard(w, -1),
                      onLater: () => moveCard(w, 1),
                      canEarlier: at > 0,
                      canLater: at < order.length - 1,
                      focus: moved?.i === w.i ? (moved.dir < 0 ? "earlier" : "later") : undefined,
                    }
                  : undefined
              }
              registry={registry}
              canEdit={isAdminView}
              onRemove={() => update(removeWidget(layout, w.i))}
              onConfig={(config) => update(setWidgetConfig(layout, w.i, config))}
            />
          ))}
        </BentoGrid>
      )}
      <p className="visually-hidden" role="status" aria-live="polite">
        {moved?.said}
      </p>

      {picking && <Picker layout={layout} registry={registry} onChange={update} onReset={reset} onClose={() => setPicking(false)} />}
    </section>
  );
}

function SaveStatus({ state }: { state: SaveState }) {
  const t = useT();
  const text = {
    idle: "",
    saving: t("servers.dashboard.saving"),
    saved: t("servers.dashboard.saved"),
    error: t("servers.dashboard.saveError"),
  }[state];
  return (
    <span className="save-status" role="status" aria-live="polite">
      {text}
    </span>
  );
}

// Picker is the window of Customize (V4 "Personalizza Widget Dashboard"): the
// widgets grouped by the app they belong to, each with a switch. Switching one
// on adds it; off removes every card of that widget.
function Picker({
  layout,
  registry,
  onChange,
  onReset,
  onClose,
}: {
  layout: DashboardLayout;
  registry: WidgetRegistry;
  onChange: (layout: DashboardLayout) => void;
  onReset: () => void;
  onClose: () => void;
}) {
  const t = useT();
  const [confirming, setConfirming] = useState(false);
  const groups = new Map<string, { name: string; color: string; defs: WidgetDefinition[] }>();
  for (const def of registry.list()) {
    const g = def.group ?? CORE_GROUP;
    if (!groups.has(g.id)) groups.set(g.id, { name: g.name, color: g.color, defs: [] });
    groups.get(g.id)?.defs.push(def);
  }
  const toggle = (def: WidgetDefinition, on: boolean) => {
    if (on) onChange(addWidget(layout, def.id, def.defaultSize));
    else onChange({ ...layout, widgets: layout.widgets.filter((w) => w.type !== def.id) });
  };

  return (
    <DetailsDialog
      title={t("servers.dashboard.pickerTitle")}
      onClose={onClose}
      footer={
        confirming ? (
          <Row actions as="p">
            <span>{t("servers.dashboard.confirmReset")}</span>
            <Button
              variant="danger"
              onClick={() => {
                onReset();
                setConfirming(false);
              }}
            >
              {t("servers.dashboard.yesReset")}
            </Button>
            <Button onClick={() => setConfirming(false)}>{t("servers.dashboard.cancel")}</Button>
          </Row>
        ) : (
          <Row actions as="p">
            <Button onClick={() => setConfirming(true)}>{t("servers.dashboard.reset")}</Button>
            <Button variant="cta" onClick={onClose}>
              {t("servers.dashboard.done")}
            </Button>
          </Row>
        )
      }
    >
      <div className="widget-picker-groups" aria-label={t("servers.dashboard.available")} role="group">
        {[...groups.entries()].map(([id, g]) => (
          <WidgetGroup key={id} name={g.name} color={g.color} status={<StatusBadge state="ok">{t("servers.dashboard.available")}</StatusBadge>}>
            {g.defs.map((def) => (
              <WidgetOption
                key={def.id}
                id={`widget-${def.id}`}
                title={widgetTitle(def, t)}
                description={widgetDescription(def, t)}
                enabled={layout.widgets.some((w) => w.type === def.id)}
                onToggle={(on) => toggle(def, on)}
              />
            ))}
          </WidgetGroup>
        ))}
      </div>
    </DetailsDialog>
  );
}

interface CardProps {
  widget: WidgetInstance;
  registry: WidgetRegistry;
  canEdit: boolean;
  move?: Omit<CardMove, "earlierLabel" | "laterLabel">;
  onRemove: () => void;
  onConfig: (config: Record<string, unknown>) => void;
}

// Card draws one widget in the grid and isolates failures: a widget that throws
// shows an error in its own card and leaves the rest of the dashboard alone.
function Card({ widget, registry, canEdit, move: moveProps, onRemove, onConfig }: CardProps) {
  const t = useT();
  const name = (def: WidgetDefinition | undefined) => (def ? widgetTitle(def, t) : widget.type);
  const move: CardMove | undefined = moveProps && {
    ...moveProps,
    earlierLabel: t("servers.dashboard.moveEarlier", { title: name(registry.get(widget.type)) }),
    laterLabel: t("servers.dashboard.moveLater", { title: name(registry.get(widget.type)) }),
  };
  const def = registry.get(widget.type);
  if (!def) {
    return (
      <BentoCard title={t("servers.dashboard.unavailable")} span={4} height={1} move={move} label={t("servers.dashboard.unavailable")}>
        <p>
          {t("servers.dashboard.notInstalledBefore")} <code>{widget.type}</code> {t("servers.dashboard.notInstalledAfter")}
        </p>
        {canEdit && (
          <Button onClick={onRemove} aria-label={t("servers.dashboard.removeNamed", { title: widget.type })}>
            {t("servers.dashboard.remove")}
          </Button>
        )}
      </BentoCard>
    );
  }
  const title = widgetTitle(def, t);
  const group = def.group ?? CORE_GROUP;
  const { span, height } = bentoSize(def);
  return (
    <BentoCard
      title={title}
      source={group.name}
      span={span}
      height={height}
      color={group.color}
      openHref={def.openHref ?? "#/servers"}
      openLabel={t("servers.dashboard.open")}
      move={move}
      label={title}
    >
      <WidgetBoundary key={widget.i} title={title}>
        <def.component instanceId={widget.i} config={widget.config ?? {}} setConfig={onConfig} />
      </WidgetBoundary>
    </BentoCard>
  );
}

function WidgetFailed({ message }: { message: string }) {
  const t = useT();
  return <Notice kind="error">{t("servers.dashboard.widgetFailed", { message })}</Notice>;
}

class WidgetBoundary extends Component<{ title: string; children: ReactNode }, { error: Error | null }> {
  state = { error: null as Error | null };

  static getDerivedStateFromError(error: Error) {
    return { error };
  }

  componentDidCatch(error: Error, info: ErrorInfo) {
    console.error(`widget "${this.props.title}" failed`, error, info.componentStack);
  }

  render() {
    if (this.state.error) {
      return <WidgetFailed message={this.state.error.message} />;
    }
    return this.props.children;
  }
}
