import { useEffect, useRef, useState } from "react";
import { createEnrollment, fetchEnrollmentTokens, type Enrollment, type PendingEnrollment } from "../api";
import { useT } from "../i18n";
import { useRoster } from "../live";
import { Button, Notice, FactList, Field, Input, Select, Text, Card } from "../components";
import { errorMessage, useApiList } from "../useApiList";
import { CommandBox, PendingTokens } from "./PendingTokens";
import { formatDateTime } from "../time";

const RELEASES_URL = "https://github.com/Stellatinus/Regulus/releases";

const enrollOptions = (grant: Enrollment, hubHost: string) =>
  [`--hub ${hubHost}:${grant.agent_port}`, `--token ${grant.token}`, `--ca-fingerprint ${grant.ca_fingerprint}`].join(" ");

// installCommand installs Regulus on a clean Ubuntu or Debian server as an
// agent and enrolls it. It downloads the script first and then runs it (piping
// it into sh breaks as soon as "-s" is lost), and installs the version the hub
// runs, from that release, so the agent matches the hub even before a stable
// release exists. A development hub has no release: it falls back to the
// latest stable one.
export function installCommand(grant: Enrollment, hubHost: string): string {
  const v = grant.hub_version;
  const script = v ? `${RELEASES_URL}/download/v${v}/install.sh` : `${RELEASES_URL}/latest/download/install.sh`;
  const version = v ? `--version ${v} ` : "";
  return `curl -fsSLO ${script} && sh install.sh ${version}--role agent ${enrollOptions(grant, hubHost)}`;
}

// agentCommand enrolls and runs the agent on a server that already has the
// regulus binary.
export function agentCommand(grant: Enrollment, hubHost: string): string {
  return `regulus agent ${enrollOptions(grant, hubHost)} --data-dir /var/lib/regulus-agent`;
}

// The lifetimes the Add a server form offers (#280); the hub accepts 1 minute
// to 7 days.
export const TOKEN_LIFETIMES = [
  { ttl: "15m", label: "servers.add.ttl15m" },
  { ttl: "1h", label: "servers.add.ttl1h" },
  { ttl: "24h", label: "servers.add.ttl24h" },
  { ttl: "168h", label: "servers.add.ttl7d" },
] as const;

export function AddServer({ onAdded, onClose }: { onAdded: () => void; onClose: () => void }) {
  const t = useT();
  const [name, setName] = useState("");
  const [ttl, setTtl] = useState<string>("1h");
  const [grant, setGrant] = useState<Enrollment | null>(null);
  // The shown command stops being valid when its token is no longer pending:
  // it was cancelled, used or has expired. "listed" is set once the pending
  // list has shown it, so the list read before the token existed does not
  // count as the token having gone.
  const [listed, setListed] = useState(false);
  const [gone, setGone] = useState(false);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [pending, reloadPending] = useApiList<PendingEnrollment>(fetchEnrollmentTokens);

  // A server that connects may be the one that used the token: read the
  // pending list again (the hub already sends agent.connected on the stream).
  const connected = useRoster()
    .map((a) => a.id)
    .join(",");
  const lastConnected = useRef(connected);
  useEffect(() => {
    if (lastConnected.current === connected) return;
    lastConnected.current = connected;
    reloadPending();
  }, [connected, reloadPending]);

  // State that follows from the list is adjusted while rendering, not in an
  // effect (React redraws at once, without a frame with the stale command).
  if (grant && pending.kind === "ready") {
    const present = pending.items.some((tok) => sameToken(tok, grant));
    if (present && !listed) setListed(true);
    if (!present && listed) {
      setGrant(null);
      setListed(false);
      setGone(true);
    }
  }

  const create = async (e: React.FormEvent) => {
    e.preventDefault();
    setError("");
    setGone(false);
    setBusy(true);
    try {
      setGrant(await createEnrollment(name.trim(), ttl));
      setListed(false);
      setName("");
      reloadPending();
      onAdded();
    } catch (err) {
      setGrant(null);
      setListed(false);
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  const host = window.location.hostname;
  return (
    <Card
      as="section"
      variant="panel"
      id="add-server-panel"
      aria-labelledby="add-server-heading"
      onKeyDown={(e) => {
        if (e.key === "Escape") onClose();
      }}
    >
      <div className="page-title">
        <Text as="h3" id="add-server-heading" flush>{t("servers.add.title")}</Text>
        <span className="title-actions">
          <Button onClick={onClose}>
            {t("servers.add.close")}
          </Button>
        </span>
      </div>
      <form onSubmit={(e) => void create(e)}>
        <Field label={t("servers.add.nameLabel")}>
          <Input value={name} onChange={(e) => setName(e.target.value)} maxLength={64} autoComplete="off" />
        </Field>
        <Field label={t("servers.add.ttlLabel")}>
          <Select value={ttl} onChange={(e) => setTtl(e.target.value)}
            options={[
              ...TOKEN_LIFETIMES.map((l) => ({ value: l.ttl, label: t(l.label) })),
            ]}
          />
        </Field>
        {error && <Notice kind="error">{error}</Notice>}
        <Button type="submit" disabled={busy}>
          {t("servers.add.createToken")}
        </Button>
      </form>
      {gone && (
        <Text as="p" tone="muted" role="status">
          {t("servers.add.tokenGone")}
        </Text>
      )}
      {grant && (
        <Notice kind="info" box aria-label={t("servers.add.tokenLabel")}>
          <p>
            <strong>{t("servers.add.shownOnce")}</strong>
          </p>
          <p>
            {grant.hub_version
              ? t("servers.add.instructionsVersion", { version: grant.hub_version, expires: formatDateTime(grant.expires_at) })
              : t("servers.add.instructions", { expires: formatDateTime(grant.expires_at) })}
          </p>
          <CommandBox label={t("servers.add.installCommand")} copyLabel={t("servers.add.copyInstall")} command={installCommand(grant, host)} wrap />
          <Text as="p" tone="muted">
            {t("servers.add.replaceBefore")} <code>{host}</code> {t("servers.add.replaceAfter")}
          </Text>
          <p>{t("servers.add.alreadyInstalled")}</p>
          <CommandBox label={t("servers.add.agentCommand")} copyLabel={t("servers.add.copyAgent")} command={agentCommand(grant, host)} wrap />
          <FactList
            items={[
              { key: "hub", name: t("servers.add.hubAddress"), value: <code>{host}:{grant.agent_port}</code> },
              { key: "expires", name: t("servers.add.expires"), value: formatDateTime(grant.expires_at) },
              { key: "fingerprint", name: t("servers.add.fingerprint"), value: <code>{grant.ca_fingerprint}</code> },
            ]}
          />
        </Notice>
      )}
      <PendingTokens
        state={pending}
        onChanged={reloadPending}
        onCancelled={(tok) => {
          // Cancelling the token whose command is on the page removes the
          // command at once: it is no longer valid.
          if (grant && sameToken(tok, grant)) {
            setGrant(null);
            setListed(false);
          }
        }}
      />
    </Card>
  );
}

// sameToken tells whether a pending token is the one just created: the grant
// has no id (the hub shows the secret once and keeps only its hash), so the
// name and the end time identify it.
function sameToken(pending: PendingEnrollment, grant: Enrollment): boolean {
  return pending.name === grant.name && Date.parse(pending.expires_at) === Date.parse(grant.expires_at);
}
