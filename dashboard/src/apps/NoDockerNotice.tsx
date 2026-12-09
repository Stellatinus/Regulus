import { type Agent, type AppsNodeRuntime } from "../api";
import { useT } from "../i18n";
import { Button, Notice } from "../components";

// The blue box of the Apps section (#795): which machines have no Docker, so no
// app can be installed there. It is about every machine at once, from what each
// reported (GET /api/apps/runtimes); a machine that has not reported is listed
// apart as unknown, never as missing. Each name opens the install step of that
// machine (the chooser of the section moves to it).

// The label of a machine: its name, or its host name, or its id; "" is the hub.
export function nodeLabel(servers: Agent[], id: string): string {
  const s = servers.find((a) => (a.role === "hub" ? "" : a.id) === id);
  return s ? s.name || s.hostname || s.id : id;
}

// lacks is true when the machine answered and Docker or Compose is not there.
const lacks = (n: AppsNodeRuntime) => n.known && !(n.runtime.installed && n.runtime.compose);

export function NoDockerNotice({ nodes, servers, onOpen }: { nodes: AppsNodeRuntime[]; servers: Agent[]; onOpen: (id: string) => void }) {
  const t = useT();
  const missing = nodes.filter(lacks);
  const unknown = nodes.filter((n) => !n.known);
  if (missing.length === 0 && unknown.length === 0) return null;
  const first = missing.find((n) => n.runtime.install.supported);
  const names = (list: AppsNodeRuntime[]) =>
    list.map((n, i) => (
      <span key={n.id || "hub"}>
        {i > 0 && ", "}
        <Button variant="link" aria-label={t("apps.nodocker.open", { name: nodeLabel(servers, n.id) })} onClick={() => onOpen(n.id)}>
          <strong>{nodeLabel(servers, n.id)}</strong>
        </Button>
      </span>
    ));
  return (
    <Notice kind="info" box>
      {missing.length > 0 && (
        <p>
          {t("apps.nodocker.missing")} {names(missing)}.{" "}
          {t("apps.nodocker.after", {
            packages: (first?.runtime.install.packages ?? ["docker.io"]).join(", "),
            compose: (first?.runtime.install.compose_packages ?? ["docker-compose-v2", "docker-compose-plugin"]).join(", "),
          })}
        </p>
      )}
      {unknown.length > 0 && (
        <p>
          {t("apps.nodocker.unknown")} {names(unknown)}.
        </p>
      )}
    </Notice>
  );
}
