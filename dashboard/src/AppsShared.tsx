import { ApiError, apiErrorText, type AppsCheck, type AppsFinding, type AppsVolumeUse } from "./api";
import { useT, type MessageKey } from "./i18n";
import { Notice, Text } from "./components";

// What the Apps panel and the builder of automated apps share: how long to wait for
// the helper, the texts of a refusal and of a finding, and the result of a check.

// How long the page waits for an answer that installs packages or pulls images.
export const APPS_ANSWER_DEADLINE_MS = 12 * 60 * 1000;

export type T = ReturnType<typeof useT>;
const ERROR_CODES = new Set([
  "instance_node_unsupported",
  "apps_off",
  "helper_missing",
  "busy",
  "helper_timeout",
  "manifest_refused",
  "runtime_missing",
  "not_found",
  "bad_name",
  "already_installed",
  "up_to_date",
  "update_confirm_required",
  "update_rolled_back",
  "confirm_required",
  "node_offline",
  "agent_too_old",
  "node_not_found",
  "workloads_opt_in_required",
  "pure_hub_refused",
  // The reading of a GitHub repository for an automated app (#811).
  "github_url_invalid",
  "github_not_found",
  "github_rate_limited",
  "github_unavailable",
  "github_no_docker_files",
  "github_too_large",
  "github_compose_invalid",
  "automated_render_invalid",
]);
const HELPER_CODES = new Set([
  "apps_not_supported",
  "apps_compose_missing",
  "apps_daemon_down",
  "apps_manifest",
  "apps_already_installed",
  "apps_not_installed",
  "apps_bad_id",
  "apps_unsafe_dir",
  "apps_timeout",
  "apps_runtime_not_ready",
  "apps_not_verified",
  "apps_checksum",
  "apps_update_rolled_back",
  "apps_custom_app",
  "apps_workloads_opt_in_required",
  "apps_pure_hub_refused",
  "apps_port_in_use",
]);

// appsErrorText is the text of a refusal of the apps in the language of the
// page; anything else falls back to the usual text of the error. The second
// value is what the command printed, for a failure that has it.
export function appsErrorText(t: T, err: unknown): { text: string; output: string } {
  if (err instanceof ApiError && err.code) {
    const output = String(err.args?.output ?? "");
    const params = {
      missing: String(err.args?.missing ?? ""),
      message: err.message,
      app: String(err.args?.app ?? ""),
      from: String(err.args?.from ?? ""),
      to: String(err.args?.to ?? ""),
      reason: String(err.args?.reason ?? ""),
      port: String(err.args?.port ?? ""),
    };
    if (err.code === "helper_failed") {
      const h = String(err.args?.helper_code ?? "");
      if (HELPER_CODES.has(h)) return { text: t(`apps.error.helper.${h}` as MessageKey, params), output };
      return { text: t("apps.error.helper_failed", { detail: err.message }), output };
    }
    if (ERROR_CODES.has(err.code)) return { text: t(`apps.error.${err.code}` as MessageKey, params), output };
  }
  return { text: apiErrorText(t, err), output: "" };
}

// findingText is the text of a finding of the validator in the page's
// language; a code this version does not know falls back to the English text.
export function findingText(t: T, f: AppsFinding): string {
  const key = `apps.finding.${f.code}` as MessageKey;
  const text = t(key, { service: f.service ?? "", ...(f.args ?? {}) });
  return text === key ? f.message : text;
}

export class NoAnswer extends Error {}

export function withDeadline<T>(p: Promise<T>, ms: number): Promise<T> {
  return new Promise<T>((resolve, reject) => {
    const timer = setTimeout(() => reject(new NoAnswer("no answer")), ms);
    p.then(
      (v) => {
        clearTimeout(timer);
        resolve(v);
      },
      (e: unknown) => {
        clearTimeout(timer);
        reject(e instanceof Error ? e : new Error(String(e)));
      },
    );
  });
}


export const portText = (p: { host?: string; container: string; protocol: string; bind_address?: string }) =>
  `${p.bind_address ? `${p.bind_address}:` : ""}${p.host ? `${p.host}→` : ""}${p.container}/${p.protocol}`;


export const NAME_RE = /^[a-z0-9][a-z0-9_-]{1,38}$/;

export function volumeText(t: T, v: AppsVolumeUse): string {
  return t(`apps.custom.volume.${v.kind}` as MessageKey, { source: v.source ?? "", target: v.target });
}


export function CheckResult({ t, result }: { t: T; result: AppsCheck }) {
  return (
    <div className="apps-check">
      <Notice kind={result.ok ? "success" : "error"} box={!result.ok} as="p" role="status">
        {result.ok ? t("apps.custom.accepted") : t("apps.custom.refused")}
      </Notice>
      {result.findings.length > 0 && (
        <ul className="apps-findings">
          {result.findings.map((f, i) => (
            <li key={`${f.code}${i}`} className={f.level}>
              <strong>{f.level === "error" ? t("apps.finding.error") : t("apps.finding.warning")}:</strong> {findingText(t, f)}
            </li>
          ))}
        </ul>
      )}
      {result.ok && (
        <>
          <p>{t("apps.custom.willRun")}</p>
          <Text as="dl" mono>
            <dt>{t("apps.custom.images")}</dt>
            <dd>{result.summary.images.join(", ")}</dd>
            <dt>{t("apps.custom.ports")}</dt>
            <dd>{result.summary.ports.length === 0 ? t("apps.custom.noPorts") : result.summary.ports.map(portText).join(", ")}</dd>
            {result.summary.volumes.length > 0 && (
              <>
                <dt>{t("apps.custom.volumes")}</dt>
                <dd>{result.summary.volumes.map((v) => volumeText(t, v)).join("; ")}</dd>
              </>
            )}
          </Text>
        </>
      )}
    </div>
  );
}

