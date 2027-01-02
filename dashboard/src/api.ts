import { detectLanguage, translate, type MessageKey } from "./i18n";
import type { PasskeyCreationOptions, PasskeyRequestOptions } from "./passkeys";
import { toMetricsPoints } from "./shapes";

// Agent as returned by GET /api/agents (see internal/hub/api.go).
export type PowerState = "restarting" | "shutting_down" | "off" | "restart_timeout" | "waking" | "wake_timeout" | "connecting_failed" | "not_heard";

export interface Agent {
  id: string;
  // The name an admin gave the server, if any.
  name?: string;
  // The node role: "hub" for the hub's own server, "agent" for the others.
  // Absent from a hub older than 0.3.0-alpha.2 (see agentRole); node types
  // may refine it later, so an unknown value is shown as it is.
  role?: string;
  // Node type from the hub registry (#1014, NODE-3); absent when unset.
  node_type?: string;
  version: string;
  // offline and revoked only come with fetchAgents(.., true): enrolled agents
  // that are not connected.
  status: "connected" | "stale" | "offline" | "revoked" | "incompatible";
  // How the agent's release relates to the hub's (connected agents only).
  // too_old only comes with update_only.
  compatibility?: "current" | "behind" | "ahead" | "too_old" | "unknown";
  protocol_version?: number;
  // The agent is too old for this hub and is connected only to be updated
  // (from the Updates page); it sends no metrics.
  update_only?: boolean;
  // Why the hub refused the agent, with the status "incompatible".
  incompatible_reason?: string;
  hostname?: string;
  os?: string;
  os_version?: string;
  kernel?: string;
  arch?: string;
  cpu_count?: number;
  memory_total_bytes?: number;
  connected_at: string | null;
  last_seen_at?: string;
  last_heartbeat: string | null;
  metrics_at: string | null;
  uptime_seconds: number | null;
  // A restart or shut down somebody asked for (#705): restarting,
  // shutting_down, off or restart_timeout; absent otherwise.
  power_state?: PowerState;
  // Why the hub refused the last connection (connecting_failed, #706).
  power_reason?: string;
  power_by?: string;
  power_at?: string;
  // When the agent's client certificate ends (RFC 3339). Absent for the
  // built-in agent, and for an agent enrolled before the hub kept the date
  // until it next connects.
  cert_not_after?: string;
  // The container the agent runs in ("lxc", "docker", ...), if it can tell;
  // CPU and memory may then be the host's (#230).
  container?: string;
  // From the last metrics report: the agent's collector ("linux", or "basic"
  // on a system without /proc) and the parts it could not read (see
  // MetricsPoint.unavailable). Absent before the first report and for an
  // older agent.
  collector?: string;
  unavailable?: string[];
  // What a remote agent said about its own Regulus units (#643, #707, #791).
  // Absent until it reports, which is also what an agent older than the check
  // looks like: show "not reported", never "ok". Only the units that are not
  // ok are listed.
  units?: AgentUnits;
  // Whether the agent can check for a newer release of its distribution
  // (#911). Absent until it reports, which is also what an older agent looks
  // like: show "not reported", never "up to date".
  os_release?: { supported: boolean };
}

// The units check of a remote agent (internal/hub/units.go).
export interface AgentUnits {
  // False when the machine does not install its agent updates through systemd:
  // there is nothing to compare with, which is not "ok".
  managed: boolean;
  // How many units the agent checked.
  total: number;
  problems: UnitProblem[];
  // The last repair the agent's update helper reported.
  repair?: {
    state: "queued" | "done" | "failed";
    changes?: string[];
    error?: string;
    at: string;
  };
  at: string;
}

// A unit that is not ok. A status or a feature this page does not know is shown
// as it is.
export interface UnitProblem {
  id: string;
  kind: string;
  name: string;
  status: "missing" | "inactive" | "differs" | string;
  // Whether a repair can create it (a missing unit that host-sync writes).
  fixable: boolean;
  // What it serves: service, updates, packages, power or apps.
  feature?: string;
}

// User as returned by the authentication endpoints (see internal/auth).
export interface User {
  username: string;
  // The profile, only in the Accounts list (GET /api/users, #900): the names,
  // the email and whether there is a picture.
  first_name?: string;
  last_name?: string;
  email?: string;
  has_picture?: boolean;
  picture_version?: number;
  role: Role;
  // What the role allows (see PERMISSIONS in internal/auth); use can().
  permissions?: string[];
  created_at: string;
  disabled: boolean;
  // The user confirmed a second factor (TOTP).
  two_factor: boolean;
}

// A role is built in (admin, operator, viewer) or made by an administrator.
export type Role = string;

// can tells whether the user's role holds a permission. The hub checks again
// on every request; this only decides what to show.
export const can = (user: User | undefined, permission: string): boolean =>
  user?.permissions?.includes(permission) ?? false;

export interface Me {
  setup_required: boolean;
  user: User | null;
  // The hub has a public URL, so the sign-in page can offer a passkey.
  passkeys_available?: boolean;
  // The hub requires two-factor authentication from this user, who has not set
  // it up: only the two-factor endpoints work until then.
  two_factor_setup_required?: boolean;
  // Maximum step-up confirmation duration in seconds (0 = until sign-out).
  step_up_max_seconds?: number;
}

// ApiError is thrown for any non-2xx answer, for a 2xx answer that is not JSON
// (code INVALID_RESPONSE) and when the hub cannot be reached (status 0, code
// NETWORK_ERROR). message is the hub's explanation when it sent one; otherwise
// it is a catalog text (messageKey, messageParams) in the language of the page
// when the error was made, which a component can translate again with
// apiErrorText.
export class ApiError extends Error {
  readonly status: number;
  // A machine-readable reason some answers carry, such as two_factor_setup_required.
  readonly code?: string;
  // How many seconds the hub asks to wait (its Retry-After header), on a 429
  // or 503 answer that sends one.
  readonly retryAfter?: number;
  // The catalog text of message, when the dashboard wrote it (not the hub).
  readonly messageKey?: MessageKey;
  readonly messageParams?: Record<string, string | number>;
  // The `args` of the hub's answer, such as the helper's own code of a store
  // action that failed (args.helper_code).
  readonly args?: Record<string, string | number>;

  constructor(
    status: number,
    message: string,
    code?: string,
    retryAfter?: number,
    text?: { key: MessageKey; params?: Record<string, string | number> },
    args?: Record<string, string | number>,
  ) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.code = code;
    this.retryAfter = retryAfter;
    this.messageKey = text?.key;
    this.messageParams = text?.params;
    this.args = args;
  }
}

// genericError is an ApiError whose text comes from the catalog, written in
// the page's current language.
function genericError(
  status: number,
  key: MessageKey,
  params: Record<string, string | number>,
  code?: string,
  retryAfter?: number,
  args?: Record<string, string | number>,
): ApiError {
  return new ApiError(
    status,
    translate(detectLanguage(), key, params),
    code,
    retryAfter,
    { key, params },
    args,
  );
}

// apiErrorText is the text of an error in the language of t: a catalog text
// again for the errors the dashboard wrote, the hub's text or the message
// otherwise.
export function apiErrorText(
  t: (key: MessageKey, params?: Record<string, string | number>) => string,
  err: unknown,
): string {
  if (err instanceof ApiError && err.messageKey)
    return t(err.messageKey, err.messageParams);
  return err instanceof Error ? err.message : String(err);
}

// HUB_ERROR_CODES are the codes of the hub's answers (internal/auth,
// errorCodes) that have a text of their own in the catalogs, "hub.error.<code>"
// (#330). Any other answer shows the hub's English text.
const HUB_ERROR_CODES = new Set([
  "doctor_unavailable",
  "netsetup_unavailable",
  "app_settings_unavailable",
  "port_conflict",
  "invalid_setting",
  "apps_auto_update_unavailable",
  "confirm_install_required",
  "invalid_window",
  "invalid_min_channel",
  "notification_channel_required",
  "planned_switch_unavailable",
  "planned_switch_refused",
  "planned_switch_wipe_refused",
  "fenced",
  "maintenance",
  "hub_demoted",
  "migration_unavailable",
  "migration_busy",
  "migration_checks_failed",
  "migration_not_verified",
  "terminal_unavailable",
  "terminal_ssh_off",
  "terminal_ssh_key_missing",
  "terminal_ssh_unsupported",
  "terminal_node_offline",
  "power_unavailable",
  "power_offline",
  "power_update_only",
  "power_agent_too_old",
  "power_no_helper",
  "power_disabled",
  "power_busy",
  "power_update_running",
  "power_name_mismatch",
  "power_hub_confirm_required",
  "power_failed",
  "power_not_off",
  "power_no_mac",
  "power_no_neighbour",
  "units_unavailable",
  "units_offline",
  "units_update_only",
  "units_not_reported",
  "units_not_repairable",
  "units_hub_server",
  "units_agent_too_old",
  "units_failed",
  "units_no_items",
  "os_release_unavailable",
  "os_release_offline",
  "os_release_update_only",
  "os_release_not_reported",
  "os_release_no_tool",
  "os_release_busy",
  "os_release_timeout",
  "os_release_failed",
  "inventory_unavailable",
  "inventory_offline",
  "inventory_update_only",
  "inventory_not_supported",
  "inventory_failed",
  "inventory_timeout",
  "terminal_ticket_invalid",
  "terminal_insecure",
  "terminal_limit_user",
  "terminal_limit_node",
  "terminal_limit_hub",
  "plugin_not_found",
  "plugin_no_ui",
  "plugin_unsafe_module",
  "plugin_op_unknown",
  "plugin_permission_not_requested",
  "plugin_permission_not_approved",
  "plugin_forbidden",
  "invalid_plugin_id",
  "effect_not_found",
  "effect_not_invertible",
  "inverse_failed",
  "confirm_required",
  "helper_unavailable",
  "grants_invalid",
  "plugin_bad_params",
  "plugin_op_unavailable",
  "step_up_not_available_to_tokens",
  "step_up_window_invalid",
  "step_up_duration_invalid",
  "not_available_to_tokens",
  "invalid_token",
  "token_rate_limited",
  "update_lower_level",
  "update_apply_blocked",
  "update_policy_channel",
  "update_policy_major",
  "rollout_lower_level",
  "token_name_invalid",
  "token_permissions_none",
  "token_permission_forbidden",
  "token_permission_not_held",
  "token_no_expiry_forbidden",
  "token_expiry_invalid",
  "token_limit",
  "token_note_invalid",
  "token_revoked",
  "user_not_found",
  "session_not_found",
  "role_not_found",
  "user_exists",
  "last_admin",
  "role_exists",
  "builtin_role",
  "role_in_use",
  "wrong_password",
  "forbidden",
  "unauthenticated",
  "rate_limited",
  "busy",
  "invalid_reset",
  "invalid_code",
  "two_factor_on",
  "two_factor_off",
  "two_factor_not_started",
  "two_factor_mandatory",
  "two_factor_unavailable",
  "passkey_unavailable",
  "passkey_required",
  "last_passkey",
  "passkey_not_found",
  "passkey_expired",
  "passkey_verification",
  "passkey_clone",
  "passkey_failed",
  "passkey_name_invalid",
  "passkey_limit",
  "passkey_exists",
  "passkey_policy_invalid",
  "reauth_required",
  "internal_error",
  "invalid_json",
  "invalid_limit",
  "invalid_group",
  "invalid_range",
  "too_many_points",
  "history_off",
  "disk_health_unknown",
  "backup_busy",
  "database_check_busy",
  "database_check_unavailable",
  "backup_failed",
  "passphrase_short",
  "backup_unavailable",
  "backup_not_found",
  "backup_no_passphrase",
  "backup_schedule_invalid",
  "backup_wrong_passphrase",
  "backup_schema_newer",
  "backup_invalid",
  "backup_too_large",
  "restore_pending",
  "restore_not_now",
  "restore_standby",
  "alert_not_found",
  "alert_not_open",
  "alert_rule_invalid",
  "alert_condition_unknown",
  "alert_channel_not_found",
  "alert_channel_invalid",
  "alert_channel_name_taken",
  "alert_channel_test_failed",
  "alert_channels_unavailable",
  "alert_channel_test_limited",
  "alerts_unavailable",
  "alert_state_invalid",
  "invalid_before",
  "invalid_event",
  "unsupported_media_type",
  "cross_origin",
  "login_expired",
  "invalid_credentials",
  "bad_setup_token",
  "setup_done",
  "username_invalid",
  "profile_name_invalid",
  "profile_email_invalid",
  "profile_timezone_invalid",
  "profile_quiet_hours_invalid",
  "picture_not_image",
  "picture_too_large",
  "picture_dimensions",
  "password_too_short",
  "password_too_long",
  "new_password_length",
  "account_disabled",
  "role_name_invalid",
  "role_name_builtin",
  "role_unknown",
  "permission_unknown",
  "role_description_length",
  "policy_invalid",
  "terminal_over_http_missing",
  "agent_not_found",
  "token_not_found",
  "agent_not_enrolled",
  "agent_not_revoked",
  "agent_forget_name",
  "invalid_ttl",
  "layouts_unavailable",
  "layout_too_large",
  "layout_required",
  "stream_unavailable",
  "too_many_streams",
  "update_too_soon",
  "update_checks_off",
  "update_busy",
  "update_nothing_to_fetch",
  "update_not_release_build",
  "update_apply_disabled",
  "update_nothing_to_apply",
  "update_not_verified",
  "update_applying",
  "update_repair_busy",
  "update_repair_no_items",
  "update_mode_invalid",
  "update_window_required",
  "update_timezone_invalid",
  "update_channel_invalid",
  "update_interval_invalid",
  "update_interval_locked",
  "update_upstream",
  "rollout_running",
  "rollout_nothing_to_roll",
  "rollout_not_release",
  "rollout_hub_updating",
  "rollout_wave_size",
  "apt_running",
  "apt_no_servers",
  "apt_confirm_required",
  "apt_nothing_to_do",
  "apt_scope",
  "apt_refresh_required",
  "apt_server_unavailable",
  "apt_no_packages",
  "apt_unknown_package",
  "apt_selection_unsupported",
  "port_invalid",
  "agents_on",
  "agents_in_config",
  "hub_not_serving",
  "listener_blocked",
  "agents_off",
  "name_too_long",
  "name_control_chars",
  "token_ttl_range",
]);

// hubErrorKey is the catalog key of the text of a hub error code, if it has
// one.
export function hubErrorKey(code: string | undefined): MessageKey | undefined {
  return code !== undefined && HUB_ERROR_CODES.has(code)
    ? (`hub.error.${code}` as MessageKey)
    : undefined;
}

// parseRetryAfter reads a Retry-After header: a number of seconds, or an HTTP
// date (turned into the seconds left from now). Anything else is undefined.
export function parseRetryAfter(
  value: string | null | undefined,
  now = Date.now(),
): number | undefined {
  if (!value) return undefined;
  const v = value.trim();
  if (/^\d+$/.test(v)) return Number(v);
  const at = Date.parse(v);
  if (Number.isNaN(at)) return undefined;
  return Math.max(0, Math.ceil((at - now) / 1000));
}

// TWO_FACTOR_REQUIRED_EVENT is sent on window when the hub refuses a request
// because the user must set up two-factor authentication first.
export const TWO_FACTOR_REQUIRED_EVENT = "regulus:two-factor-required";

// REAUTH_REQUIRED is the code of the hub's 403 answer to a sensitive action
// (new users, roles, enrollment tokens, updates...) when the session has not
// proved the password in the last minutes (step-up re-authentication, #279).
export const REAUTH_REQUIRED = "reauth_required";

// CODE_REQUIRED is the code of the hub's answer to a re-authentication without
// a code by a user who has two-factor on.
export const CODE_REQUIRED = "two_factor_code_required";

// A ReauthHandler asks the user to confirm the password (and code) and
// resolves true once POST /api/account/reauth succeeded, false if the user
// cancelled. The signed-in shell registers one (StepUp.tsx).
export type ReauthHandler = () => Promise<boolean>;

let reauthHandler: ReauthHandler | null = null;

// setReauthHandler registers the handler and returns a function that removes
// it again.
export function setReauthHandler(handler: ReauthHandler): () => void {
  reauthHandler = handler;
  return () => {
    if (reauthHandler === handler) reauthHandler = null;
  };
}

// request sends one API request. When the hub answers reauth_required and a
// handler is registered, it asks for the password and repeats the request
// once; if the user cancels, the ApiError of the first answer is thrown.
async function request<T>(
  method: string,
  path: string,
  body?: unknown,
  signal?: AbortSignal,
  retried = false,
  blob = false,
  // skipReauth is for a screen with a confirmation window of its own: the
  // answer reauth_required reaches the caller instead of opening the shared
  // one (the profile card, #864).
  skipReauth = false,
): Promise<T> {
  let res: Response;
  const isForm = typeof FormData !== "undefined" && body instanceof FormData;
  const sendsBody =
    body !== undefined || (method !== "GET" && method !== "HEAD");
  const headers: Record<string, string> = {};
  if (sendsBody && !isForm) {
    headers["Content-Type"] = "application/json";
  }
  if (
    path === "/api/auth/login" ||
    path === "/api/auth/login/two-factor" ||
    path === "/api/auth/passkey/login" ||
    path === "/api/auth/setup"
  ) {
    try {
      const tz = Intl.DateTimeFormat().resolvedOptions().timeZone;
      if (tz) headers["X-Regulus-Timezone"] = tz;
    } catch {
      // ignore if Intl is unavailable
    }
  }
  try {
    res = await fetch(path, {
      method,
      signal,
      credentials: "same-origin",
      // The hub refuses a state-changing request that is not JSON
      // (auth.RequireJSON, 415), even one with no data to send: a body-less
      // POST, PUT, PATCH or DELETE therefore sends an empty object (#699).
      headers: Object.keys(headers).length > 0 ? headers : undefined,
      body: sendsBody ? (isForm ? (body as FormData) : JSON.stringify(body ?? {})) : undefined,
    });
  } catch (err) {
    // An abort is the caller's doing, not a failure to report.
    if (signal?.aborted || (err instanceof Error && err.name === "AbortError"))
      throw err;
    throw genericError(0, "request.network", { method, path }, NETWORK_ERROR);
  }
  const retryAfter =
    typeof res.headers?.get === "function"
      ? parseRetryAfter(res.headers.get("Retry-After"))
      : undefined;
  if (!res.ok) {
    let hubMessage: string | undefined;
    let code: string | undefined;
    let args: Record<string, string | number> | undefined;
    try {
      const data = (await res.json()) as {
        error?: string;
        code?: string;
        args?: Record<string, string | number>;
      };
      if (data.error) hubMessage = data.error;
      code = data.code;
      args = data.args;
    } catch {
      // no explanation: the generic text below
    }
    if (res.status === 403 && code === "two_factor_setup_required") {
      window.dispatchEvent(new Event(TWO_FACTOR_REQUIRED_EVENT));
    }
    if (
      res.status === 403 &&
      code === REAUTH_REQUIRED &&
      !retried &&
      !skipReauth &&
      reauthHandler &&
      !signal?.aborted
    ) {
      if (await reauthHandler())
        return request<T>(method, path, body, signal, true, blob, skipReauth);
    }
    const key = hubErrorKey(code);
    if (key !== undefined)
      throw genericError(res.status, key, args ?? {}, code, retryAfter, args);
    if (hubMessage !== undefined)
      throw new ApiError(
        res.status,
        hubMessage,
        code,
        retryAfter,
        undefined,
        args,
      );
    throw genericError(
      res.status,
      "request.failed",
      { method, path, status: res.status },
      code,
      retryAfter,
    );
  }
  if (res.status === 204) return undefined as T;
  if (blob) {
    // A file the hub sends as it is (the backup): keep the bytes and the name
    // it suggests.
    const disposition = res.headers?.get?.("Content-Disposition") ?? "";
    const name = /filename="?([^";]+)"?/i.exec(disposition)?.[1];
    return { blob: await res.blob(), filename: name ?? "" } as T;
  }
  // The hub answers JSON. Anything else with a 2xx status comes from
  // something in between (a proxy error page, a captive portal, a login
  // page of a single sign-on gateway): say so with an ApiError instead of
  // letting the JSON parser throw a bare SyntaxError.
  const type =
    typeof res.headers?.get === "function"
      ? res.headers.get("Content-Type")
      : null;
  if (type !== null && !/json/i.test(type)) {
    throw notJSON(res.status, method, path, type);
  }
  try {
    return (await res.json()) as T;
  } catch (err) {
    if (signal?.aborted) throw err;
    throw notJSON(res.status, method, path, type);
  }
}

// INVALID_RESPONSE is the code of the ApiError thrown when a 2xx answer is not
// the JSON the hub sends.
export const INVALID_RESPONSE = "invalid_response";

// NETWORK_ERROR is the code of the ApiError (status 0) thrown when no answer
// came: the network is down, the hub is not running, or the browser refused
// the request.
export const NETWORK_ERROR = "network_error";

const notJSON = (
  status: number,
  method: string,
  path: string,
  type: string | null,
) =>
  type
    ? genericError(
        status,
        "request.notJson",
        { method, path, type },
        INVALID_RESPONSE,
      )
    : genericError(
        status,
        "request.notJsonNoType",
        { method, path },
        INVALID_RESPONSE,
      );

// fetchAgents lists the connected agents, or with all every enrolled agent.
export const fetchAgents = (signal?: AbortSignal, all = false) =>
  request<Agent[]>(
    "GET",
    all ? "/api/agents?all=true" : "/api/agents",
    undefined,
    signal,
  );

export const fetchAgent = (id: string, signal?: AbortSignal) =>
  request<Agent>(
    "GET",
    `/api/agents/${encodeURIComponent(id)}`,
    undefined,
    signal,
  );

// What an admin needs to add a server (see POST /api/enrollment-tokens).
export interface Enrollment {
  token: string;
  name: string;
  expires_at: string;
  ca_fingerprint: string;
  agent_port: number;
  // The release the hub runs; absent on a development build.
  hub_version?: string;
}

// Whether remote agents can connect, and where (see GET /api/agents/listener).
export interface AgentListener {
  enabled: boolean;
  port?: number;
  source?: "config" | "dashboard";
  ca_fingerprint: string;
  // Whether the dashboard may turn the listener on (not when the configuration sets it).
  editable: boolean;
}

export const fetchAgentListener = () =>
  request<AgentListener>("GET", "/api/agents/listener");

export const enableRemoteAgents = (port: number) =>
  request<AgentListener>("PUT", "/api/agents/listener", { port });

// disableRemoteAgents turns remote agents off (needs servers.manage and a recent
// proof of the password): the listener stops, the connected agents lose their
// connection and stay enrolled (#459).
export const disableRemoteAgents = () =>
  request<AgentListener>("DELETE", "/api/agents/listener", {});

// createEnrollment makes a token; ttl is how long it can be used, a Go
// duration such as "15m" or "24h" (1 minute to 7 days; the hub's default, one
// hour, when empty).
export const createEnrollment = (name: string, ttl = "") =>
  request<Enrollment>(
    "POST",
    "/api/enrollment-tokens",
    ttl ? { name, ttl } : { name },
  );

// A token that can still be used (see GET /api/enrollment-tokens). The secret
// was shown once, when the token was made, and is not part of it.
export interface PendingEnrollment {
  id: string;
  name: string;
  created_by: string;
  created_at: string;
  expires_at: string;
}

export const fetchEnrollmentTokens = (signal?: AbortSignal) =>
  request<PendingEnrollment[]>(
    "GET",
    "/api/enrollment-tokens",
    undefined,
    signal,
  );

export const revokeEnrollmentToken = (id: string) =>
  request<void>(
    "DELETE",
    `/api/enrollment-tokens/${encodeURIComponent(id)}`,
    {},
  );

export const renameAgent = (id: string, name: string) =>
  request<void>("PATCH", `/api/agents/${encodeURIComponent(id)}`, { name });

export const setAgentNodeType = (id: string, nodeType: string) =>
  request<{ id: string; node_type: string }>("PUT", `/api/agents/${encodeURIComponent(id)}/node-type`, { node_type: nodeType });

// The power state of a node (GET /api/agents/{id}/power, #705): whether Restart
// and Shut down work, why not (a code), and the stop somebody asked for.
export interface NodePower {
  available: boolean;
  reason?: string;
  state?: PowerState;
  // Whether Switch on works, for a server that is off (#706).
  wake?: { available: boolean; reason?: "no_mac" | "no_neighbour" };
  by?: string;
  at?: string;
  is_hub?: boolean;
  // A system update asks for a restart (#452).
  reboot_required?: boolean;
  // The maintenance window of the update settings, when one is set.
  window?: { start: string; end: string; open: boolean };
  // The apps that stop with the server; apps_reported is false when the node
  // has not reported them (an older agent, or no report yet).
  apps?: { id: string; title?: string; status?: string }[];
  apps_reported?: boolean;
  // Why Restart is disabled while Shut down is not: another_restart (one
  // server at a time) or hub_last (the hub's own server is restarted last).
  restart_blocked?: "another_restart" | "hub_last";
}

export const fetchNodePower = (id: string, signal?: AbortSignal) =>
  request<NodePower>(
    "GET",
    `/api/agents/${encodeURIComponent(id)}/power`,
    undefined,
    signal,
  );

// restartNode and shutDownNode need the password again (step-up). A shut down
// sends the node's name, typed to confirm; the hub's own server also sends
// confirmHub, the second confirmation.
export const restartNode = (id: string, confirmHub = false) =>
  request<{ action: string; state: string }>(
    "POST",
    `/api/agents/${encodeURIComponent(id)}/restart`,
    { confirm_hub: confirmHub },
  );

// wakeNode switches an off server on with Wake-on-LAN (#706); step-up too.
export const wakeNode = (id: string) =>
  request<{ action: string; state: string }>(
    "POST",
    `/api/agents/${encodeURIComponent(id)}/wake`,
    {},
  );

export const shutDownNode = (
  id: string,
  confirmName: string,
  confirmHub = false,
) =>
  request<{ action: string; state: string }>(
    "POST",
    `/api/agents/${encodeURIComponent(id)}/shutdown`,
    {
      confirm_name: confirmName,
      confirm_hub: confirmHub,
    },
  );

export const revokeAgent = (id: string) =>
  request<void>("DELETE", `/api/agents/${encodeURIComponent(id)}`, {});

// forgetAgent removes a revoked server from the hub (#652). It needs the
// password again (step-up) and the server's name, typed to confirm; the hub
// checks both. The history of the server's disks stays, detached from it.
export const forgetAgent = (id: string, confirmName: string) =>
  request<void>("POST", `/api/agents/${encodeURIComponent(id)}/forget`, {
    confirm_name: confirmName,
  });

// One of the hub's certificates and when it ends (see GET /api/certificates).
export interface CertificateEnd {
  kind: "ca" | "listener" | "agent";
  // For kind "agent": the agent, and its name (else its host name).
  agent_id?: string;
  name?: string;
  not_after: string;
  // Whole days until it ends; negative once it has ended.
  days_left: number;
}

// When the hub's certificates end (GET /api/certificates, needs
// servers.manage). warnings holds the CA and agent certificates that end
// within warn_days, soonest first: they are not renewed automatically yet
// (#128), so an agent is revoked and enrolled again, and a new CA means every
// agent enrolls again.
export interface Certificates {
  ca: CertificateEnd;
  // null while remote agents are off; it renews itself 30 days before its end.
  listener: CertificateEnd | null;
  soonest: CertificateEnd;
  // Enrolled agents whose end date the hub learns when they next connect.
  agents_unknown: number;
  warn_days: number;
  warnings: CertificateEnd[];
}

export const fetchCertificates = (signal?: AbortSignal) =>
  request<Certificates>("GET", "/api/certificates", undefined, signal);

export const fetchMe = (signal?: AbortSignal) =>
  request<Me>("GET", "/api/auth/me", undefined, signal);

// fetchDatabaseStatus asks whether the hub's database answers. It needs no
// login and carries one boolean (see /api/database in the OpenAPI file).
export const fetchDatabaseStatus = (signal?: AbortSignal) =>
  request<{ ok: boolean; maintenance?: boolean }>("GET", "/api/database", undefined, signal);

// Moving the hub's database to the other backend (#124, needs storage.migrate).
export type DatabaseType = "sqlite" | "postgres";

export interface MigrationTarget {
  type: DatabaseType;
  host?: string;
  port?: number;
  name?: string;
  user?: string;
  // Sent with check and start only; the hub never sends it back.
  password?: string;
  sslmode?: string;
  sslrootcert?: string;
  schema?: string;
}

export interface MigrationRequest {
  target: MigrationTarget;
  move_aside?: boolean;
}

export type MigrationCheckID = "backends" | "source_schema" | "target" | "target_empty" | "disk_space" | "busy" | "redundancy";

export interface MigrationCheck {
  id: MigrationCheckID;
  state: "ok" | "warn" | "fail" | "skipped";
  // An English sentence from the hub (the database's own words when it refused).
  detail: string;
}

export type MigrationPhase = "idle" | "running" | "verified" | "failed" | "switch_prepared";

export interface MigrationStatus {
  phase: MigrationPhase;
  maintenance: boolean;
  current: string;
  current_type: DatabaseType;
  target?: string;
  actor?: string;
  started_at?: string;
  checks?: MigrationCheck[];
  progress?: { table: string; index: number; tables: number; rows: number };
  result?: {
    schema: number;
    rows: number;
    seconds: number;
    moved_aside?: string;
    tables: { name: string; rows: number; checksum: string }[];
  };
  error?: string;
  switch_command?: string;
}

export const fetchMigration = (signal?: AbortSignal) =>
  request<MigrationStatus>("GET", "/api/database/migration", undefined, signal);

export const checkMigration = (req: MigrationRequest) =>
  request<{ checks: MigrationCheck[] }>("POST", "/api/database/migration/check", req);

// startMigration needs a recent proof of the password (the step-up dialog).
export const startMigration = (req: MigrationRequest) =>
  request<MigrationStatus>("POST", "/api/database/migration", req);

export const cancelMigration = () =>
  request<MigrationStatus>("POST", "/api/database/migration/cancel");

// prepareSwitch needs a recent proof of the password; the switch itself is
// made by the command it returns, run as root on the hub's machine.
export const prepareSwitch = () =>
  request<MigrationStatus>("POST", "/api/database/migration/switch");

// The checks of `regulus db check`, run now by the hub (POST /api/database/check,
// #884, needs settings.view). A failed check carries a code and never the
// database's own text; the page has a text for each code.
export type DatabaseCheckStatus = "ok" | "failed" | "skipped" | "not_applicable";
export interface DatabaseCheckLine {
  id: "engine" | "reachable" | "version" | "privileges" | "migrations" | "tls";
  status: DatabaseCheckStatus;
  value?: string;
  code?: string;
  args?: Record<string, string>;
}
export interface DatabaseCheck {
  engine: "sqlite" | "postgres";
  ok: boolean;
  checked_at: string;
  checks: DatabaseCheckLine[];
}

export const checkDatabase = () =>
  request<DatabaseCheck>("POST", "/api/database/check", {});

// The answer to a correct password when the account has two-factor on: no
// session yet, only a token to send with a code to loginTwoFactor.
export interface TwoFactorPending {
  two_factor_required: true;
  pending_token: string;
  expires_at: string;
}

export const isPending = (r: User | TwoFactorPending): r is TwoFactorPending =>
  "two_factor_required" in r;

export const login = (username: string, password: string) =>
  request<User | TwoFactorPending>("POST", "/api/auth/login", {
    username,
    password,
  });

// What the hub says after a login with a recovery code.
export type LoginResult = User & {
  recovery_code_used?: boolean;
  recovery_codes_left?: number;
};

// loginTwoFactor finishes a login with a code from the app or a recovery code.
export const loginTwoFactor = (pendingToken: string, code: string) =>
  request<LoginResult>("POST", "/api/auth/login/two-factor", {
    pending_token: pendingToken,
    code,
  });

// A passkey and the state of the signed-in user's passkeys (GET
// /api/account/passkeys, #50).
export interface Passkey {
  id: string;
  name: string;
  created_at: string;
  last_used_at: string | null;
  transports: string[];
  backup_eligible: boolean;
  backup_state: boolean;
}

export interface PasskeyStatus {
  // False when the hub has no public_url with HTTPS: the feature is hidden.
  available: boolean;
  policy: PasskeyPolicy;
  rp_id?: string;
  origin?: string;
  passkeys: Passkey[];
  // The policy makes a passkey the way this user must sign in.
  requires_passkey: boolean;
}

// The options of a passkey ceremony and the one-time token that binds them.
export interface PasskeyCeremony {
  ceremony: string;
  public_key: PasskeyCreationOptions;
}

export interface PasskeyRequestCeremony {
  ceremony: string;
  public_key: PasskeyRequestOptions;
}

export const fetchPasskeys = (signal?: AbortSignal) =>
  request<PasskeyStatus>(
    "GET",
    "/api/account/passkeys",
    undefined,
    signal,
  );

// Adding or removing a passkey needs a recent proof of the password: the
// dashboard asks for it when the hub answers reauth_required.
export const beginPasskeyRegistration = () =>
  request<PasskeyCeremony>("POST", "/api/account/passkeys/options", {});

export const finishPasskeyRegistration = (
  ceremony: string,
  name: string,
  credential: unknown,
) =>
  request<Passkey>("POST", "/api/account/passkeys", {
    ceremony,
    name,
    credential,
  });

export const removePasskey = (id: string) =>
  request<void>(
    "DELETE",
    `/api/account/passkeys/${encodeURIComponent(id)}`,
    {},
  );

// Signing in with a passkey needs no login and no username.
export const beginPasskeyLogin = () =>
  request<PasskeyRequestCeremony>("POST", "/api/auth/passkey/options", {});

export const finishPasskeyLogin = (ceremony: string, credential: unknown) =>
  request<LoginResult>("POST", "/api/auth/passkey/login", {
    ceremony,
    credential,
  });

export const setupAdmin = (
  setupToken: string,
  username: string,
  password: string,
) =>
  request<User>("POST", "/api/auth/setup", {
    setup_token: setupToken,
    username,
    password,
  });

export const logout = () => request<void>("POST", "/api/auth/logout", {});

export interface LayoutResponse {
  // Whatever the dashboard saved, or null if nothing yet.
  layout: unknown;
  updated_at: string | null;
}

export const fetchLayout = (signal?: AbortSignal) =>
  request<LayoutResponse>("GET", "/api/layout", undefined, signal);

export const saveLayout = (layout: unknown) =>
  request<void>("PUT", "/api/layout", { layout });

export interface AccountPreferencesResponse {
  preferences: Record<string, unknown> | null;
  updated_at?: string;
}

export const fetchAccountPreferences = (signal?: AbortSignal) =>
  request<AccountPreferencesResponse>("GET", "/api/account/preferences", undefined, signal);

export const saveAccountPreferences = (preferences: Record<string, unknown>) =>
  request<void>("PUT", "/api/account/preferences", { preferences });

// One report of an agent as returned by GET /api/agents/{id}/metrics and
// pushed in "agent.metrics" stream events (see internal/hub/api.go).
export interface MetricsPoint {
  at: string;
  // null when the agent could not read the CPU times: it is not 0%.
  cpu_percent: number | null;
  load_1: number;
  load_5: number;
  load_15: number;
  memory_total_bytes: number;
  memory_used_bytes: number;
  memory_available_bytes: number;
  swap_total_bytes: number;
  swap_used_bytes: number;
  uptime_seconds: number;
  disks: DiskUsage[];
  networks: NetworkUsage[];
  gpus?: GpuMetrics[];
  // True when gpus is a complete answer, so none means no dedicated GPU. Absent
  // from an older agent and from one that could not look: not reported (#1278).
  gpus_reported?: boolean;
  // The parts of this report the agent could not read ("cpu", "load",
  // "memory", "disks", "network", "uptime"); their numbers are zero and mean
  // nothing. Absent when everything was read.
  unavailable?: string[];
}

export interface GpuMetrics {
  name: string;
  vendor: string;
  usage_percent: number;
  vram_total_bytes: number;
  vram_used_bytes: number;
}

export interface DiskUsage {
  mount_point: string;
  filesystem: string;
  total_bytes: number;
  used_bytes: number;
}

export interface NetworkUsage {
  interface: string;
  rx_bytes: number;
  tx_bytes: number;
  // null until two reports allow computing a rate.
  rx_bytes_per_sec: number | null;
  tx_bytes_per_sec: number | null;
}

// fetchMetrics returns the recent metrics of an agent, oldest first; with
// since only the points received after that time, with limit only the newest
// that many, with step (a duration such as "8s") one averaged point per bucket
// of that length instead of every report (#330).
export async function fetchMetrics(
  id: string,
  since?: string,
  signal?: AbortSignal,
  limit?: number,
  step?: string,
): Promise<MetricsPoint[]> {
  const params = new URLSearchParams();
  if (since) params.set("since", since);
  if (step) params.set("step", step);
  if (limit !== undefined) params.set("limit", String(limit));
  const query = params.toString() === "" ? "" : `?${params.toString()}`;
  const res = await request<{ agent: string; points: unknown } | null>(
    "GET",
    `/api/agents/${encodeURIComponent(id)}/metrics${query}`,
    undefined,
    signal,
  );
  // Reports the widgets could not read are dropped (see shapes.ts).
  return toMetricsPoints(res?.points);
}

// The answer to a request for a range (GET /api/agents/{id}/metrics?from=&to=,
// #416): where the points come from and how long that source keeps its data.
export interface MetricsRange {
  points: MetricsPoint[];
  source: string;
  stepSeconds: number;
  retentionSeconds: number;
}

// fetchMetricsRange returns the points of an agent between from and to, one per
// step (seconds; the hub rounds it up to the bucket of the stored tier it reads
// and refuses more than 1000 points).
export async function fetchMetricsRange(
  id: string,
  from: Date,
  to: Date,
  stepSeconds: number,
  signal?: AbortSignal,
): Promise<MetricsRange> {
  const params = new URLSearchParams({
    from: from.toISOString(),
    to: to.toISOString(),
    step: `${stepSeconds}s`,
  });
  const res = await request<{
    points: unknown;
    source?: string;
    step_seconds?: number;
    retention_seconds?: number;
  } | null>(
    "GET",
    `/api/agents/${encodeURIComponent(id)}/metrics?${params}`,
    undefined,
    signal,
  );
  return {
    points: toMetricsPoints(res?.points),
    source: res?.source ?? "",
    stepSeconds: res?.step_seconds ?? stepSeconds,
    retentionSeconds: res?.retention_seconds ?? 0,
  };
}

// One login session of the signed-in user (GET /api/account/sessions).
export interface SessionInfo {
  id: string;
  remote_addr: string;
  user_agent: string;
  created_at: string;
  last_used_at: string;
  expires_at: string;
  current: boolean;
}

// One account event of the audit log (GET /api/audit).
export interface AuditEntry {
  id: number;
  at: string;
  actor: string;
  event: string;
  target: string;
  remote: string;
  detail: string;
  // What detail says, for a translation (#368); absent for an entry with no
  // code, whose detail is all there is.
  code?: string;
  args?: Record<string, string>;
}

export const fetchUsers = (signal?: AbortSignal) =>
  request<User[]>("GET", "/api/users", undefined, signal);

export const createUser = (username: string, password: string, role: Role) =>
  request<User>("POST", "/api/users", { username, password, role });

export const updateUser = (
  username: string,
  change: { role?: Role; disabled?: boolean },
) =>
  request<User>("PATCH", `/api/users/${encodeURIComponent(username)}`, change);

export const deleteUser = (username: string) =>
  request<void>("DELETE", `/api/users/${encodeURIComponent(username)}`, {});

// A permission and a role as listed by GET /api/roles.
export interface PermissionInfo {
  id: string;
  description: string;
}

export interface RoleInfo {
  name: Role;
  description: string;
  builtin: boolean;
  permissions: string[];
  users: number;
}

export interface RoleList {
  roles: RoleInfo[];
  permissions: PermissionInfo[];
}

export const fetchRoles = (signal?: AbortSignal) =>
  request<RoleList>("GET", "/api/roles", undefined, signal);

export const createRole = (
  name: string,
  description: string,
  permissions: string[],
) =>
  request<RoleInfo>("POST", "/api/roles", { name, description, permissions });

export const updateRole = (
  name: Role,
  change: { name?: string; description?: string; permissions?: string[] },
) =>
  request<RoleInfo>("PATCH", `/api/roles/${encodeURIComponent(name)}`, change);

export const deleteRole = (name: Role) =>
  request<void>("DELETE", `/api/roles/${encodeURIComponent(name)}`, {});

// The filters GET /api/audit takes (#565); the hub applies them to every entry
// it keeps, not only to the page.
export interface AuditQuery {
  actor?: string;
  group?: string;
  q?: string;
  // Event names whose translated text contains the typed text: an entry matches
  // `q` or one of these (#654).
  events?: string[];
  // The id of the last entry already loaded: the page after it is asked for.
  before?: number;
}

export const fetchAudit = (
  limit = 100,
  signal?: AbortSignal,
  query: AuditQuery = {},
) => {
  const params = new URLSearchParams({ limit: String(limit) });
  if (query.actor) params.set("actor", query.actor);
  if (query.group) params.set("group", query.group);
  if (query.q) params.set("q", query.q);
  for (const e of query.events ?? []) params.append("event", e);
  if (query.before) params.set("before", String(query.before));
  return request<AuditEntry[]>(
    "GET",
    `/api/audit?${params}`,
    undefined,
    signal,
  );
};

// A file made by the hub: its bytes and the name the hub suggests.
export interface DownloadedFile {
  blob: Blob;
  filename: string;
}

// createBackup asks the hub for an encrypted backup (POST /api/backup, needs
// backup.create and a recent proof of the password, which the usual step-up
// dialog asks for). The passphrase is sent in the body, never in the address,
// and the hub does not keep it.
export const createBackup = (passphrase: string, signal?: AbortSignal) =>
  request<DownloadedFile>(
    "POST",
    "/api/backup",
    { passphrase },
    signal,
    false,
    true,
  );

// The hub's own backups (#651): the schedule, the files kept in
// data_dir/backups, and the result of the last restore from the dashboard.
export interface KeptBackup {
  name: string;
  kind: "scheduled" | "pre-update";
  size: number;
  created_at: string;
}

export interface BackupStatus {
  schedule: { enabled: boolean; time: string; keep: number };
  passphrase_set: boolean;
  postgres: boolean;
  updates_enabled?: boolean;
  last?: { at: string; ok: boolean; file?: string; size?: number };
  next?: string;
  files: KeptBackup[];
  restore?: {
    outcome: "restored" | "failed";
    reason?: string;
    file: string;
    requested_by: string;
    finished_at: string;
    backup_created_at: string;
    backup_version: string;
    previous_data?: string;
    previous_schema?: string;
  };
  restore_pending: boolean;
}

export const getBackupStatus = (signal?: AbortSignal) =>
  request<BackupStatus>("GET", "/api/backup/schedule", undefined, signal);

// setBackupSchedule changes the schedule. passphrase undefined keeps the
// stored one, "" removes it, anything else replaces it (step-up).
export const setBackupSchedule = (s: BackupStatus["schedule"], passphrase?: string) =>
  request<BackupStatus>("PUT", "/api/backup/schedule", passphrase === undefined ? s : { ...s, passphrase });

export const runBackupNow = () => request<KeptBackup>("POST", "/api/backup/run", {});

export const downloadKeptBackup = (name: string) =>
  request<DownloadedFile>("GET", `/api/backups/${encodeURIComponent(name)}`, undefined, undefined, false, true);

// restoreKeptBackup asks the hub to restore a kept backup (backup.restore,
// step-up). The hub answers 202 and restarts; every session ends.
export const restoreKeptBackup = (name: string, passphrase: string) =>
  request<{ state: string; backup_created_at: string; backup_version: string }>(
    "POST",
    `/api/backups/${encodeURIComponent(name)}/restore`,
    { passphrase },
  );

// restoreUploadedBackup uploads an .rgb file and asks the hub to restore it
// (backup.restore, step-up). The hub answers 202 and restarts; every session ends.
export const restoreUploadedBackup = (file: File, passphrase: string) => {
  const form = new FormData();
  form.append("passphrase", passphrase);
  form.append("file", file);
  return request<{ state: string; backup_created_at: string; backup_version: string }>(
    "POST",
    "/api/backups/restore",
    form,
  );
};

// One API token (GET /api/tokens): never with its secret, which only the answer
// that creates it carries (#406, #417).
export interface ApiToken {
  id: number;
  owner: string;
  name: string;
  note: string;
  prefix: string;
  permissions: string[];
  created_at: string;
  expires_at: string | null;
  last_used_at: string | null;
  last_used_ip?: string;
  revoked_at: string | null;
}

// The permissions no token can hold (internal/auth/apitoken.go, tokenForbidden).
export const TOKEN_FORBIDDEN_PERMISSIONS = [
  "users.manage",
  "roles.manage",
  "tokens.manage",
  "tokens.create",
];

// fetchTokens lists the own tokens, or with all (needs tokens.manage) everybody's.
export const fetchTokens = (all = false, signal?: AbortSignal) =>
  request<ApiToken[]>(
    "GET",
    `/api/tokens${all ? "?all=true" : ""}`,
    undefined,
    signal,
  );

export interface NewToken {
  name: string;
  note?: string;
  permissions: string[];
  // Days; ignored with noExpiry.
  expiresInDays?: number;
  noExpiry?: boolean;
}

// createToken makes a token (it asks for the proof of the password). The
// secret is in the answer, and nowhere else, ever.
export const createToken = (t: NewToken) =>
  request<ApiToken & { token: string }>("POST", "/api/tokens", {
    name: t.name,
    note: t.note ?? "",
    permissions: t.permissions,
    ...(t.noExpiry
      ? { no_expiry: true }
      : { expires_in_days: t.expiresInDays }),
  });

export const revokeToken = (id: number) =>
  request<void>("DELETE", `/api/tokens/${id}`, {});

export const updateToken = (id: number, name: string, note: string) =>
  request<ApiToken>("PATCH", `/api/tokens/${id}`, { name, note });

export const rotateToken = (id: number, graceHours = 24) =>
  request<ApiToken & { token: string }>("POST", `/api/tokens/${id}/rotate`, {
    grace_hours: graceHours,
  });

export const revokeAllTokens = (username: string) =>
  request<{ revoked: number }>("POST", `/api/users/${encodeURIComponent(username)}/tokens/revoke`, {});

export const changePassword = (currentPassword: string, newPassword: string) =>
  request<void>("POST", "/api/account/password", {
    current_password: currentPassword,
    new_password: newPassword,
  });

// reauthenticate proves the password (and the code, with two-factor on) again
// for this session; sensitive actions then work for the chosen duration
// (capped by the administrator's step-up maximum).
export const reauthenticate = (
  password: string,
  code?: string,
  opts?: { duration_seconds?: number; until_logout?: boolean },
) => {
  const body: {
    password: string;
    code?: string;
    duration_seconds?: number;
    until_logout?: boolean;
  } = { password };
  if (code) body.code = code;
  if (opts?.until_logout) body.until_logout = true;
  else if (opts?.duration_seconds && opts.duration_seconds > 0)
    body.duration_seconds = opts.duration_seconds;
  return request<{ reauth_until: string }>("POST", "/api/account/reauth", body);
};

export const fetchSessions = (signal?: AbortSignal) =>
  request<SessionInfo[]>("GET", "/api/account/sessions", undefined, signal);

export const revokeSession = (id: string) =>
  request<void>(
    "DELETE",
    `/api/account/sessions/${encodeURIComponent(id)}`,
    {},
  );

export interface PasswordReset {
  username: string;
  token: string;
  expires_at: string;
}

// createReset makes a one-time password reset token for a user (admin only).
export const createReset = (username: string) =>
  request<PasswordReset>(
    "POST",
    `/api/users/${encodeURIComponent(username)}/reset`,
    {},
  );

// resetPassword chooses a new password with a reset token; it does not log in.
export const resetPassword = (token: string, newPassword: string) =>
  request<void>("POST", "/api/auth/reset", {
    token,
    new_password: newPassword,
  });

// Two-factor authentication of the signed-in user (see internal/auth).
export interface TwoFactorStatus {
  enabled: boolean;
  // The hub requires two-factor from this user, so it cannot be turned off.
  mandatory: boolean;
  policy: TwoFactorPolicy;
  recovery_codes_left: number;
}

export type TwoFactorPolicy = "off" | "admins" | "all" | "roles";

export interface TwoFactorSetup {
  secret: string;
  uri: string;
  // The QR code as a PNG data URL.
  qr: string;
}

export const fetchTwoFactor = (signal?: AbortSignal) =>
  request<TwoFactorStatus>("GET", "/api/account/two-factor", undefined, signal);

export const startTwoFactor = (password: string) =>
  request<TwoFactorSetup>("POST", "/api/account/two-factor/setup", {
    password,
  });

export const enableTwoFactor = async (code: string) =>
  (
    await request<{ recovery_codes: string[] }>(
      "POST",
      "/api/account/two-factor/enable",
      { code },
    )
  ).recovery_codes;

export const disableTwoFactor = (password: string, code: string) =>
  request<void>("POST", "/api/account/two-factor/disable", { password, code });

export const renewRecoveryCodes = async (password: string, code: string) =>
  (
    await request<{ recovery_codes: string[] }>(
      "POST",
      "/api/account/two-factor/recovery-codes",
      { password, code },
    )
  ).recovery_codes;

export const resetUserTwoFactor = (username: string) =>
  request<void>(
    "DELETE",
    `/api/users/${encodeURIComponent(username)}/two-factor`,
    {},
  );

// PasskeyPolicy is who must sign in with a passkey instead of the password.
export type PasskeyPolicy = "off" | "admins";

export interface SecuritySettings {
  two_factor_policy: TwoFactorPolicy;
  two_factor_roles?: string[];
  two_factor_available: boolean;
  passkey_policy: PasskeyPolicy;
  // False without public_url: the policy cannot require a passkey then.
  passkeys_available: boolean;
  // Maximum step-up confirmation duration in seconds (0 = until sign-out).
  step_up_max_seconds?: number;
}

export const fetchSecurity = (signal?: AbortSignal) =>
  request<SecuritySettings>("GET", "/api/settings/security", undefined, signal);

// saveSecurity changes security settings; a field that is absent stays as it is.
export const saveSecurity = (change: {
  two_factor_policy?: TwoFactorPolicy;
  two_factor_roles?: string[];
  passkey_policy?: PasskeyPolicy;
  step_up_max_seconds?: number;
}) => request<SecuritySettings>("PUT", "/api/settings/security", change);

export interface TerminalHTTPSettings {
  terminal_over_http: boolean;
}

export const fetchTerminalHTTP = (signal?: AbortSignal) =>
  request<TerminalHTTPSettings>(
    "GET",
    "/api/settings/terminal-http",
    undefined,
    signal,
  );

export const saveTerminalHTTP = (on: boolean) =>
  request<TerminalHTTPSettings>("PUT", "/api/settings/terminal-http", {
    terminal_over_http: on,
  });

// Delivery channels of the alerts (GET /api/alerts/channels, #650, #726). No
// secret is ever in an answer: the *_set fields say what is stored.
export type AlertChannelKind = "email" | "webhook" | "ntfy";

export interface AlertChannel {
  id: number;
  name: string;
  kind: AlertChannelKind;
  enabled: boolean;
  events: string[];
  language: "en" | "it";
  email?: { host: string; port: number; to: string[] };
  webhook?: { url_set: boolean };
  ntfy?: {
    server: string;
    minimal: boolean;
    topic_set: boolean;
    token_set: boolean;
  };
  // The topic the hub made for an ntfy channel: only in the answer that makes it.
  generated_topic?: string;
}

export interface NtfyChannelInput {
  name: string;
  language: "en" | "it";
  server: string;
  topic?: string;
  token?: string;
  minimal: boolean;
  allowHttp?: boolean;
  // The kinds of event the channel takes: "alerts", "automations".
  events?: string[];
}

export const fetchAlertChannels = (signal?: AbortSignal) =>
  request<AlertChannel[]>("GET", "/api/alerts/channels", undefined, signal);

export const createNtfyChannel = (in_: NtfyChannelInput) =>
  request<AlertChannel>("POST", "/api/alerts/channels", {
    name: in_.name,
    kind: "ntfy",
    language: in_.language,
    events: in_.events,
    ntfy: {
      server: in_.server,
      topic: in_.topic || undefined,
      token: in_.token || undefined,
      minimal: in_.minimal,
      allow_http: in_.allowHttp || undefined,
    },
  });

export const setAlertChannelEnabled = (id: number, enabled: boolean) =>
  request<AlertChannel>("PATCH", `/api/alerts/channels/${id}`, { enabled });

export const testAlertChannel = (id: number) =>
  request<unknown>("POST", `/api/alerts/channels/${id}/test`, {});

export const deleteAlertChannel = (id: number) =>
  request<void>("DELETE", `/api/alerts/channels/${id}`, {});

// Updates of Regulus itself (see internal/update and GET /api/updates).
export type UpdateMode = "manual" | "download" | "automatic";
export type UpdateChannel = "stable" | "beta" | "alpha";

export interface UpdateInfo {
  version: string;
  tag: string;
  prerelease: boolean;
  channel: UpdateChannel;
  url: string;
  notes?: string;
  published_at: string;
}

// A release downloaded into the hub's cache. verified "signature": the
// checksum list is signed by this project's release workflow and the archive
// matches it. "checksum": it only matches the SHA-256 of the release's
// checksums.txt, which catches a corrupt download but does not prove who
// published it.
export interface UpdateStaged {
  version: string;
  tag: string;
  archive: string;
  sha256: string;
  size: number;
  verified: "checksum" | "signature";
  staged_at: string;
  signed: boolean;
}

export interface UpdateStatus {
  current_version: string;
  // false for a development build: no update is ever offered to it.
  release_build: boolean;
  // false when updates.check is off: the hub never asks the release server.
  checks_enabled: boolean;
  // How often the hub asks the release server, in minutes; true when the
  // configuration file fixes it; and when it asks next (#686). An older hub
  // sends none of them.
  check_every_minutes?: number;
  check_every_locked?: boolean;
  next_check?: string | null;
  mode: UpdateMode;
  channel: UpdateChannel;
  platform: string;
  checked_at: string | null;
  // The last check that got an answer; checked_at also moves on a failure.
  succeeded_at?: string | null;
  // The last successful check is older than three days: the hub may not
  // know about a new release, a security fix included.
  check_stale?: boolean;
  // The signed release index verified at the last check (#263).
  index?: { tag: string; issued_at: string; expires: string };
  // What is wrong with it, or with the list of releases compared with it: the
  // hub may not know about a release that exists. index_detail is the version
  // that is hidden, the time of a replayed index, or the reason it was refused.
  index_problem?: "expired" | "replayed" | "hidden" | "missing" | "invalid";
  index_detail?: string;
  check_error?: string;
  checking: boolean;
  latest: UpdateInfo | null;
  update_available: boolean;
  // The release an installation would put on the hub is of a less stable
  // level than the one it runs (#487): installing it needs a confirmation, and
  // the automatic mode never does it by itself. Absent from an older hub.
  // Systemd units that differ from the ones this version ships, or are
  // missing: an update from the dashboard replaces only the executable, so a
  // release that changed or added a unit left them behind (#254). Absent when
  // there is nothing to tell, and from an older hub.
  host?: {
    differ?: string[];
    missing?: string[];
    // What this version needs and the machine lacks, each with whether the
    // Repair button can create it.
    items?: HostItem[];
  };
  // The last repair asked for from this page, and whether one is waiting for
  // the helper.
  host_repair?: HostRepair;
  host_repairing?: boolean;
  lower_level?: {
    from_version: string;
    from_level: UpdateChannel;
    to_version: string;
    to_level: UpdateChannel;
  };
  staged: UpdateStaged | null;
  downloading: boolean;
  download_error?: string;
  // The hub was set up to install updates (updates.apply and the root helper).
  apply_enabled: boolean;
  // The hub's database is PostgreSQL: a rollback does not put it back.
  postgres?: boolean;
  // A release verified by its signature is waiting and nothing is installing.
  apply_available: boolean;
  // An installation was requested or is running; the hub restarts in the middle.
  applying: boolean;
  // The request was not picked up for minutes: the helper unit is not enabled.
  apply_stalled?: boolean;
  // Why the hub has no local status socket; absent while it has one (#338).
  status_socket?: string;
  // Why releases are verified with the Sigstore root compiled into the binary
  // instead of a current one (#214); absent while the root is a current one.
  trust_fallback?: string;
  last_apply: UpdateApplyResult | null;
  policy_refusal?: UpdatePolicyRefusal;
  // Set when a request left for the installer would not be picked up on this
  // server: "data_dir", the installer's units do not watch the hub's data
  // directory (#378). Install is off until `sudo regulus host-sync`.
  apply_blocked?: "data_dir" | "data_dir_unsafe";
  // Maintenance window of the automatic mode, "HH:MM" in window_timezone, or
  // in the hub's local time while that is absent (#865).
  window_start?: string;
  window_end?: string;
  window_timezone?: string;
}

export interface UpdateApplyResult {
  version: string;
  from?: string;
  outcome: "applied" | "rolled_back" | "failed";
  message?: string;
  code?: string;
  args?: Record<string, string>;
  // "policy": the server's own update policy refused it; not a failure of the
  // installation (#378).
  refused?: "policy";
  requested_by?: string;
  at: string;
}

// A release the server's local update policy forbids, as far as the hub can
// read the policy (#378). The hub downloads nothing and asks nothing.
export interface UpdatePolicyRefusal {
  version: string;
  code: "policy_channel" | "policy_major";
  args?: Record<string, string>;
  message: string;
}

export const fetchUpdates = (signal?: AbortSignal) =>
  request<UpdateStatus>("GET", "/api/updates", undefined, signal);

export const saveUpdateSettings = (
  mode: UpdateMode,
  channel: UpdateChannel,
  window?: { start: string; end: string; timezone?: string },
  checkEveryMinutes?: number,
) =>
  request<UpdateStatus>(
    "PUT",
    "/api/updates/settings",
    mode === "automatic" && window
      ? { mode, channel, window_start: window.start, window_end: window.end, window_timezone: window.timezone || undefined, check_every_minutes: checkEveryMinutes }
      : { mode, channel, check_every_minutes: checkEveryMinutes },
  );

// An alert the hub raised (GET /api/alerts, docs/alerts.md): the fields the
// dashboard reads. args hold what its text is built from.
export interface Alert {
  id: number;
  condition: string;
  subject: string;
  subject_name: string;
  state: "open" | "acknowledged" | "resolved";
  severity: "warning" | "critical";
  args?: Record<string, string>;
  opened_at: string;
  resolved_at: string | null;
  resolve_reason?: string;
  // When you dismissed it; other people's dismissals are not yours.
  dismissed_at?: string;
}

export const fetchAlerts = (signal?: AbortSignal) =>
  request<Alert[]>("GET", "/api/alerts?state=all&limit=200", undefined, signal);

export const dismissAlert = (id: number) =>
  request<Alert>("POST", `/api/alerts/${id}/dismiss`, {});

export const checkForUpdates = () =>
  request<UpdateStatus>("POST", "/api/updates/check", {});

export const downloadUpdate = () =>
  request<UpdateStatus>("POST", "/api/updates/download", {});

// An item of the host check (units, directories and settings a version needs).
export type HostItem = {
  id: string;
  kind: "unit" | "directory" | "setting";
  name: string;
  status: "missing" | "wrong" | "inactive" | "differs";
  fixable: boolean;
  // What the item serves (service, updates, packages, power, apps, plugins).
  feature?: string;
};

export type HostRepair = {
  state: "queued" | "done" | "failed";
  items: string[];
  changes?: string[];
  error?: string;
  requested_by?: string;
  at: string;
};

// Asks a remote agent to hand a repair of the chosen units (ids of
// agent.units.problems that are fixable) to its own update helper (#791).
export const repairAgentUnits = (agentId: string, items: string[]) =>
  request<{ items: string[]; state: "queued" }>(
    "POST",
    `/api/agents/${encodeURIComponent(agentId)}/units/repair`,
    { items },
  );

// The answer of the check for a newer release of the node's distribution
// (internal/hub/osrelease.go, #911). Read-only: nothing is installed.
export interface OsReleaseCheck {
  newer: boolean;
  current?: string;
  version?: string;
}

export const checkOsRelease = (agentId: string) =>
  request<OsReleaseCheck>("POST", `/api/agents/${encodeURIComponent(agentId)}/os-release/check`, {});

// Asks the root helper to create the chosen items (ids of host.items).
export const repairHost = (items: string[]) =>
  request<UpdateStatus>("POST", "/api/updates/host/repair", { items });

export const applyUpdate = (confirmLowerLevel = false) =>
  request<UpdateStatus>(
    "POST",
    "/api/updates/apply",
    confirmLowerLevel ? { confirm_lower_level: true } : {},
  );

// Updating the servers (agents) to the version the hub runs.
export type RolloutAgentStatus =
  | "pending"
  | "offered"
  | "installing"
  | "updated"
  | "failed"
  | "skipped"
  | "unknown";

export interface RolloutAgent {
  id: string;
  hostname?: string;
  from: string;
  status: RolloutAgentStatus;
  message?: string;
  code?: string;
  args?: Record<string, string>;
  // A candidate whose level the update would lower (#487).
  lowers_level?: boolean;
}

export interface RolloutStatus {
  // The version the servers are updated to: the one the hub runs.
  target: string;
  state: "idle" | "running" | "done" | "failed" | "stopped";
  // Connected servers that run an older version.
  candidates: RolloutAgent[];
  // Enrolled servers that are not connected yet and last reported an older
  // version (right after the hub was updated and restarted, #531); they can be
  // updated once they connect. Absent from a hub older than that.
  waiting?: RolloutAgent[];
  // The level of the target (stable, beta or alpha) and how many candidates
  // run a more stable level than it: updating them lowers their level and
  // needs a confirmation, once for the group (#487). Absent from an older hub.
  target_level?: UpdateChannel;
  lowers_level?: number;
  // True while the hub's own update has not finished (asked for, installing,
  // restarting or in the installer's health watch, #823): the hub refuses a
  // rollout then, and the page says to update the hub first. Absent from an
  // older hub.
  hub_updating?: boolean;
  // What the last rollout did, server by server.
  agents: RolloutAgent[];
  wave_size?: number;
  started_by?: string;
  started_at: string | null;
  finished_at: string | null;
}

export const fetchRollout = (signal?: AbortSignal) =>
  request<RolloutStatus>("GET", "/api/updates/rollout", undefined, signal);

export const startRollout = (
  waveSize: number,
  confirmLowerLevel = false,
  agents?: string[],
) =>
  request<RolloutStatus>("POST", "/api/updates/rollout", {
    wave_size: waveSize,
    ...(confirmLowerLevel ? { confirm_lower_level: true } : {}),
    ...(agents && agents.length > 0 ? { agents } : {}),
  });

export const stopRollout = () =>
  request<RolloutStatus>("POST", "/api/updates/rollout/stop", {});

// System packages (apt) of the connected servers (#451): what each agent
// reported, and the refresh or apply that visits the servers one at a time.
export interface AptPackage {
  name: string;
  old_version: string;
  new_version: string;
  security: boolean;
}

export interface AptServer {
  id: string;
  hostname?: string;
  // False for a server whose agent does not send its packages (an older one).
  reporting: boolean;
  // False on a machine without apt.
  supported: boolean;
  refreshed_at: string | null;
  upgradable: number;
  security: number;
  held: number;
  reboot_required: boolean;
  // At most 200, security updates first. Held packages and the package named
  // "regulus" are never in it.
  packages: AptPackage[];
  // The agent can upgrade only the packages it is told to (#711). Missing on
  // an older agent: the card says it is too old for a chosen upgrade.
  selectable?: boolean;
  // The lists were refreshed within the last hour: an apply needs it.
  fresh: boolean;
}

export type AptRunServerStatus =
  | "pending"
  | "running"
  | "done"
  | "failed"
  | "skipped";

// What the root helper is doing on a server during an apply (#871): the
// package being installed and the ones finished. Missing when the agent does
// not report each package (an older one).
export interface AptProgress {
  current?: string;
  done: string[];
  // How many packages the operation upgrades; 0 when it is not known.
  total: number;
  finished: boolean;
}

export interface AptRunServer {
  id: string;
  hostname?: string;
  status: AptRunServerStatus;
  message?: string;
  code?: string;
  args?: Record<string, string>;
  // How many packages were chosen on this server (scope "selected").
  selected?: number;
  progress?: AptProgress;
}

export interface AptRun {
  kind: "refresh" | "apply";
  scope?: AptScope;
  state: "running" | "done" | "failed" | "stopped";
  servers: AptRunServer[];
  started_by?: string;
  started_at: string | null;
  finished_at: string | null;
}

export interface AptStatus {
  // The maintenance window of the update settings, when one is set (the hub's
  // local time): an apply outside it is allowed, with a warning.
  window?: { start: string; end: string; open: boolean };
  // The connected servers, the hub's own first.
  servers: AptServer[];
  run: AptRun | null;
}

export const fetchApt = (signal?: AbortSignal) =>
  request<AptStatus>("GET", "/api/updates/apt", undefined, signal);

export const refreshApt = (agents: string[]) =>
  request<AptStatus>("POST", "/api/updates/apt/refresh", { agents });

export type AptScope = "security" | "all" | "selected";

// packages (by server id) goes with the scope "selected" and with no other:
// only those packages are upgraded (#711).
export const applyApt = (
  agents: string[],
  scope: AptScope,
  confirm: boolean,
  packages?: Record<string, string[]>,
) =>
  request<AptStatus>("POST", "/api/updates/apt/apply", {
    agents,
    scope,
    confirm,
    ...(packages ? { packages } : {}),
  });

export const stopApt = () =>
  request<AptStatus>("POST", "/api/updates/apt/stop", {});

// Plugins: what the hub runs (GET /api/plugins, plugins.manage, #1266).
// See docs/plugins/runtime.md for the states. An agent of a newer release may
// report a state this dashboard does not know: show it as it is. "invalid" is
// a directory that is not a usable plugin: its id is the directory name, its
// version is empty and last_error says why.
export type PluginState =
  | "starting"
  | "running"
  | "restarting"
  | "failed"
  | "incompatible"
  | "stopped"
  | "invalid";

export interface PluginStatus {
  id: string;
  version: string;
  state: PluginState | (string & {});
  // Times it was started again since the hub or the agent started.
  restarts: number;
  // Why it last stopped, failed or cannot run; absent while it runs.
  last_error?: string;
  // When it entered this state (RFC 3339).
  since?: string;
  // Resident memory of its process when the list was read (#603). Absent is
  // "not known", never 0.
  memory_bytes?: number;
}

export interface PluginsStatus {
  hub: {
    // false: the hub has no plugins directory (plugins_dir).
    enabled: boolean;
    isolation?: string;
    // Why no plugin runs although enabled (the directory cannot be read).
    problem?: string;
    plugins: PluginStatus[];
  };
}

export interface PluginAPICounter {
  plugin_id: string;
  op: string;
  calls: number;
  denied: number;
  last_call_at?: string;
  last_denied_at?: string;
}

export interface PluginEffect {
  id: string;
  plugin_id: string;
  op: string;
  target_id: string;
  inverse_op?: string;
  created_at: string;
}

export interface PluginMediation {
  counters: PluginAPICounter[];
  effects: PluginEffect[];
  effects_cap: number;
}

export interface PluginFolderGrant {
  name: string;
  path: string;
  mode: "ro" | "rw";
  reason: { en: string; it?: string };
}

export interface PluginGrantsInfo {
  plugin_id: string;
  version: string;
  requested: PluginFolderGrant[];
  missing: string[];
  pending_approval: boolean;
}

// A physical disk and its identity (GET /api/agents/{id}/disks, needs
// inventory.read, #148 and #382). The key follows the drive from server to
// server; `agent` is the server that last reported it.
export interface Disk {
  key: string;
  kind: string;
  identifiable: boolean;
  conflict: boolean;
  reason?: string;
  // Another connected server reports the same disk at the same time.
  contested: boolean;
  contested_by?: string;
  agent: string;
  device: string;
  vendor: string;
  model: string;
  serial: string;
  wwn: string;
  transport: string;
  size_bytes: number;
  virtual: boolean;
  present: boolean;
  first_seen: string;
  last_seen: string;
}

export const fetchAgentDisks = (id: string, signal?: AbortSignal) =>
  request<{ agent: string; disks: Disk[] }>(
    "GET",
    `/api/agents/${encodeURIComponent(id)}/disks`,
    undefined,
    signal,
  ).then((r) => r.disks);

export type DiskLifecycleStatus = "active" | "not_seen" | "retired" | "failed";

export interface DiskPartition {
  label: string;
  mount_point?: string;
  fs_type?: string;
  used_bytes: number;
}

export interface DiskLifecycleRecord extends Disk {
  status: DiskLifecycleStatus;
  purchase_date?: string;
  price_cents?: number;
  currency?: string;
  warranty_end?: string;
  notes?: string;
  retired_at?: string;
  updated_at?: string;
  updated_by?: string;
  power_on_hours?: number;
  age_days: number;
  smart_status?: string;
  smart_verdict?: string;
  smart_message?: string;
  smart_temp_c?: number;
  smart_values?: { id?: number; name?: string; metric?: string; raw?: number; value?: number; worst?: number; thresh?: number; unit?: string }[];
  partitions?: DiskPartition[];
}

export interface DiskEvent {
  id: number;
  at: string;
  key: string;
  event: string;
  agent_id?: string;
  from_agent?: string;
  to_agent?: string;
  actor?: string;
  note?: string;
}

export interface DiskReports {
  total_disks: number;
  active_disks: number;
  not_seen_disks: number;
  retired_disks: number;
  failed_disks: number;
  avg_lifetime_days: number;
  replacement_rate_per_year: number;
  projected_replacements_next_year: number;
  total_spent_cents: number;
  priced_disks: number;
  avg_price_cents: number;
  projected_cost_next_year_cents: number;
  currency: string;
  is_estimate: boolean;
}

export interface DisksLifecycleResponse {
  disks: DiskLifecycleRecord[];
  reports: DiskReports;
}

export const fetchAllDisks = (signal?: AbortSignal) =>
  request<DisksLifecycleResponse>("GET", "/api/disks", undefined, signal);

export const fetchDiskEvents = (key: string, signal?: AbortSignal) =>
  request<{ key: string; events: DiskEvent[] }>(
    "GET",
    `/api/disks/${encodeURIComponent(key)}/events`,
    undefined,
    signal,
  ).then((r) => r.events);

export const requestDiskSmartScan = (key: string) =>
  request<{ ok: boolean; status: string; agent: string }>(
    "POST",
    `/api/disks/${encodeURIComponent(key)}/smart-scan`,
    {},
  );

export const updateDiskLifecycle = (
  key: string,
  body: {
    status?: DiskLifecycleStatus;
    purchase_date?: string;
    price_cents?: number;
    currency?: string;
    warranty_end?: string;
    notes?: string;
    note?: string;
  },
) => request<{ ok: boolean }>("PATCH", `/api/disks/${encodeURIComponent(key)}`, body);

export interface DiskIOTotal {
  key: string;
  agent: string;
  device: string;
  read_bytes: number;
  write_bytes: number;
  read_ios: number;
  write_ios: number;
  updated_at: string;
}

export interface ServiceIO {
  agent: string;
  unit: string;
  disk_key: string;
  device: string;
  read_bytes: number;
  write_bytes: number;
}

export interface ServiceSpace {
  agent: string;
  unit: string;
  path: string;
  kind: string;
  mount_point: string;
  fs_type: string;
  device: string;
  disk_key?: string;
  bytes: number;
  status: string;
  collected_at: string;
}

export interface AgentDiskUsageResponse {
  agent: string;
  cgroup_io_state: string;
  usage_version?: number;
  reported_at?: string;
  space_collected_at?: string;
  services_io_truncated?: boolean;
  services_space_truncated?: boolean;
  disks: DiskIOTotal[];
  services_io: ServiceIO[];
  services_space: ServiceSpace[];
}

export interface DiskIOPoint {
  at: string;
  read_bytes: number;
  write_bytes: number;
  read_ios?: number;
  write_ios?: number;
}

export interface DiskIOHistoryResponse {
  key: string;
  agent: string;
  device: string;
  source: "smart" | "kernel" | string;
  points: DiskIOPoint[];
}

export interface AgentCgroupState {
  agent: string;
  cgroup_io_state: string;
  reported_at?: string;
  space_collected_at?: string;
}

export interface DiskUsageRankingResponse {
  period: string;
  from: string;
  to: string;
  agents: AgentCgroupState[];
  ranking: ServiceIO[];
  services_space: ServiceSpace[];
}

export const fetchAgentDiskUsage = (id: string, signal?: AbortSignal) =>
  request<AgentDiskUsageResponse>("GET", `/api/agents/${encodeURIComponent(id)}/disk-usage`, undefined, signal);

export const fetchDiskIOHistory = (
  key: string,
  params?: { from?: string; to?: string; points?: number },
  signal?: AbortSignal,
) => {
  const q = new URLSearchParams({ key });
  if (params?.from) q.set("from", params.from);
  if (params?.to) q.set("to", params.to);
  if (params?.points) q.set("points", String(params.points));
  return request<DiskIOHistoryResponse>("GET", `/api/disks/io/history?${q.toString()}`, undefined, signal);
};

export const fetchDiskUsageRanking = (
  params?: { period?: "1h" | "24h" | "7d" | "30d"; agent?: string; disk?: string },
  signal?: AbortSignal,
) => {
  const q = new URLSearchParams();
  if (params?.period) q.set("period", params.period);
  if (params?.agent) q.set("agent", params.agent);
  if (params?.disk) q.set("disk", params.disk);
  const qs = q.toString();
  return request<DiskUsageRankingResponse>("GET", `/api/disks/usage/ranking${qs ? `?${qs}` : ""}`, undefined, signal);
};

// The inventory of a server (GET /api/agents/{id}/inventory, needs
// inventory.system, #62). `snapshot` is the agent's InventorySnapshot in the
// protobuf JSON form: field names as in proto/regulus/agent/v1/agent.proto,
// 64-bit numbers as strings, and empty fields left out (so every field is
// optional here).
export type Num = number | string;
export interface InventoryNote {
  code?: string;
  subject?: string;
  detail?: string;
}
export interface InventorySection {
  name?: string;
  state?: "ok" | "partial" | "unavailable" | (string & {});
  notes?: InventoryNote[];
}
export interface InventoryDevice {
  slot?: string;
  vendor_id?: string;
  device_id?: string;
  class?: string;
  class_name?: string;
  vendor?: string;
  product?: string;
  driver?: string;
  serial?: string;
}
export interface InventorySnapshot {
  inventory_version?: number;
  collected_at?: string;
  duration_ms?: number;
  trigger?: string;
  truncated?: boolean;
  sections?: InventorySection[];
  network?: {
    hostname?: string;
    fqdn?: string;
    interfaces?: { name?: string; state?: string; mac?: string; mtu?: number; speed_mbps?: number; driver?: string; addresses?: string[]; kind?: string }[];
    routes?: { destination?: string; gateway?: string; interface?: string; metric?: number; family?: string }[];
    dns_servers?: string[];
    dns_search?: string[];
    listeners?: { protocol?: string; address?: string; port?: number; process?: string; pid?: number; user?: string }[];
  };
  hardware?: {
    cpu_model?: string;
    cpu_vendor?: string;
    cpu_cores?: number;
    cpu_threads?: number;
    cpu_sockets?: number;
    cpu_flags?: string[];
    memory_bytes?: Num;
    swap_bytes?: Num;
    block_devices?: { name?: string; type?: string; parent?: string; size_bytes?: Num; model?: string; rotational?: boolean; removable?: boolean; filesystem?: string; mountpoint?: string; firmware?: string }[];
    pci?: InventoryDevice[];
    usb?: InventoryDevice[];
    dmi?: Record<string, string>;
    virtualization?: string;
    container?: string;
    cloud?: string;
    boot_time?: string;
    kernel?: string;
    os_name?: string;
    os_version?: string;
    arch?: string;
    timezone?: string;
    locale?: string;
  };
  drivers?: {
    modules?: { name?: string; size_bytes?: Num; used_by?: number; version?: string; state?: string }[];
    devices?: { bus?: string; slot?: string; description?: string; driver?: string; driver_version?: string; firmware?: string }[];
  };
  users?: {
    users?: { name?: string; uid?: number; gid?: number; home?: string; shell?: string; system?: boolean; no_login_shell?: boolean; locked?: string; last_login?: string; last_login_from?: string; groups?: string[] }[];
    groups?: { name?: string; gid?: number; members?: string[]; privilege?: string }[];
    sudo_rules_state?: string;
  };
  config?: {
    package_manager?: string;
    packages_total?: number;
    packages?: { name?: string; version?: string; arch?: string }[];
    pending_reported?: boolean;
    pending_updates?: number;
    pending_security?: number;
    reboot_required?: boolean;
    services?: { name?: string; load?: string; active?: string; sub?: string; enabled?: string; description?: string }[];
    timers?: { name?: string; unit?: string; active?: string; next?: string; last?: string }[];
    cron?: { source?: string; schedule?: string; user?: string; program?: string }[];
    firewall?: { tool?: string; state?: string; rules_state?: string };
    sshd?: Record<string, string>;
    mounts?: { device?: string; mountpoint?: string; fstype?: string; options?: string }[];
    sysctl?: Record<string, string>;
  };
}
export interface Inventory {
  agent: string;
  connected: boolean;
  state: "reported" | "not_reported" | "offline";
  can_refresh: boolean;
  inventory_version?: number;
  trigger?: string;
  collected_at: string | null;
  received_at: string | null;
  snapshot: InventorySnapshot | null;
  // What the connected agent says of the server's security (#721); an absent
  // object or fact was not reported.
  security_facts?: { unattended_upgrades?: boolean };
}

export const fetchInventory = (id: string, signal?: AbortSignal) =>
  request<Inventory>("GET", `/api/agents/${encodeURIComponent(id)}/inventory`, undefined, signal);

export const refreshInventory = (id: string) =>
  request<Inventory>("POST", `/api/agents/${encodeURIComponent(id)}/inventory/refresh`);
// The S.M.A.R.T. health of a server's disks (GET /api/agents/{id}/smart and
// GET /api/disks/smart/history, #149, docs/disk-health.md). Both need
// inventory.read and are audited by the hub. Values are as the drive reported
// them; `source` names the attribute.
export interface SmartValue {
  metric: string;
  source: string;
  raw: number;
  normalized?: number;
}

export interface SmartDisk {
  key: string;
  device: string;
  vendor: string;
  model: string;
  transport: string;
  size_bytes: number;
  // ok, no_smart, standby or error; a newer value is shown as it is.
  status: string;
  protocol: string;
  verdict: string;
  message?: string;
  block_size?: number;
  values: SmartValue[];
  read_at: string;
  current: boolean;
}

export interface SmartAgent {
  agent: string;
  // ok, no_helper, not_granted, smartctl_missing, helper_failed, disabled or
  // not_reported (an agent older than #149).
  state: string;
  smart_version?: number;
  message?: string;
  reported_at?: string;
  disks: SmartDisk[];
}

export interface SmartPoint {
  at: string;
  verdict?: string;
  block_size?: number;
  values: Record<string, number>;
  normalized?: Record<string, number>;
}

export interface SmartHistory {
  key: string;
  agent: string;
  device: string;
  from: string;
  to: string;
  points: SmartPoint[];
  sources: Record<string, string>;
  total: number;
  thinned: boolean;
  interval_seconds: number;
  retention_days: number;
}

export const fetchAgentSmart = (id: string, signal?: AbortSignal) =>
  request<SmartAgent>("GET", `/api/agents/${encodeURIComponent(id)}/smart`, undefined, signal);

export const fetchDiskSmartHistory = (key: string, points: number, signal?: AbortSignal) =>
  request<SmartHistory>("GET", `/api/disks/smart/history?key=${encodeURIComponent(key)}&points=${points}`, undefined, signal);

export const fetchPlugins = (signal?: AbortSignal) =>
  request<PluginsStatus>("GET", "/api/plugins", undefined, signal);

export const fetchPluginMediation = (id: string, signal?: AbortSignal) =>
  request<PluginMediation>("GET", `/api/plugins/${encodeURIComponent(id)}/mediation`, undefined, signal);

export const undoPluginEffect = (id: string, effectId: string) =>
  request<{ undone: string }>("POST", `/api/plugins/${encodeURIComponent(id)}/effects/${encodeURIComponent(effectId)}/undo`, {});

export const fetchPluginGrants = (id: string, signal?: AbortSignal) =>
  request<PluginGrantsInfo>("GET", `/api/plugins/${encodeURIComponent(id)}/grants`, undefined, signal);

export const approvePluginGrants = (id: string, grants?: string[]) =>
  request<{ approved: boolean }>("POST", `/api/plugins/${encodeURIComponent(id)}/grants/approve`, grants ? { grants } : {});

// The plugin store (GET /api/store, docs/plugins/store.md in Regulus). The hub
// reads the signed indexes of its sources; the dashboard only shows them.
export interface StoreSource {
  name: string;
  // What the source offers; absent on a hub older than the store of apps (#774).
  type?: "plugins" | "apps";
  trust: string;
  state: "ok" | "error" | "expired";
  error?: string;
  issued_at?: string;
  expires?: string;
}

export interface StorePermission {
  id: string;
  description: string;
  description_i18n?: { en: string; it?: string };
}

export interface StoreVersion {
  version: string;
  channel: "stable" | "beta" | "alpha";
  released_at?: string;
  compatible: boolean;
  incompatible_reason?: string;
  permissions?: StorePermission[];
  provides?: string[];
  needs?: Array<string | { capability: string; optional?: boolean }>;
  // Non-optional needs no installed plugin provides (#518); absent on an older hub.
  unmet_needs?: string[];
  yanked: boolean;
}

export interface StorePlugin {
  id: string;
  name: string;
  description?: string;
  description_i18n?: { en: string; it?: string };
  source: string;
  homepage?: string;
  kind?: string;
  audience?: string;
  installed: { version: string; previous?: string; pinned?: boolean } | null;
  latest: string | null;
  versions: StoreVersion[];
}

// An app of the store (regulus-apps, #774): the title and the description are
// in both languages of the project, and a version names the images it pulls.
export interface StoreText {
  en: string;
  it: string;
}

export interface StoreAppVersion {
  version: string;
  channel: "stable" | "beta" | "alpha";
  released_at?: string;
  compatible: boolean;
  incompatible_reason?: string;
  images: string[];
  permissions: string[];
  yanked: boolean;
  update?: { confirm?: boolean };
}

export interface StoreAppInstallation {
  node: string;
  name: string;
  hub?: boolean;
  version: string;
  confirm_update?: boolean;
}

export interface StoreApp {
  id: string;
  title: StoreText;
  description: StoreText;
  category: string;
  suggested: boolean;
  upstream?: string;
  homepage?: string;
  source: string;
  installed: { version: string } | null;
  installations?: StoreAppInstallation[];
  latest: string | null;
  versions: StoreAppVersion[];
}

export interface StoreCatalog {
  sources: StoreSource[];
  plugins: StorePlugin[];
  // Absent on a hub older than the store of apps.
  apps?: StoreApp[];
  // Fleet readiness summary for app installations (#892).
  app_nodes?: { ready: number; unknown: string[] };
  // Whether an install can work on this hub (#524); absent on a hub older than that.
  installer?: { state: "ready" | "plugins_off" | "helper_missing" };
}

export const fetchStore = (signal?: AbortSignal) =>
  request<StoreCatalog>("GET", "/api/store", undefined, signal);

// Where the install, update, removal or rollback in progress is, or how the
// last one ended (GET /api/store/progress, kept by the hub for a minute): the
// same for every administrator and after a reload of the page (#530). `step`
// is one of downloading, verifying, installing, removing, testing or
// rolling_back; `percent` is 0 to 100 only while the size is known and -1
// otherwise. A failed one has the codes of the install answers, with `args`
// for the parameters of the code (#518).
export interface StoreProgress {
  plugin: string;
  action: "install" | "update" | "remove" | "rollback";
  version?: string;
  state: "running" | "done" | "failed";
  step?: string;
  percent: number;
  code?: string;
  helper_code?: string;
  args?: Record<string, string>;
  message?: string;
  started_at: string;
  at: string;
}

export const fetchStoreProgress = (signal?: AbortSignal) =>
  request<{ progress: StoreProgress | null }>(
    "GET",
    "/api/store/progress",
    undefined,
    signal,
  );

// What the hub answers when a store action worked (install, update, remove,
// rollback, pin, unpin, repair).
export interface StoreActionResult {
  plugin: string;
  action: "install" | "update" | "remove" | "rollback" | "pin" | "unpin" | "repair";
  version?: string;
  from?: string;
  source?: string;
  // Only a repair: what it found before it changed anything, and what it did.
  findings?: StoreFinding[];
  actions?: string[];
}

// One thing the diagnosis of a plugin's directory found (#573). code is stable
// and translated by the dashboard; message is English, for the log.
export interface StoreFinding {
  code: string;
  message: string;
  fixable: boolean;
  reinstall?: boolean;
}

export interface StoreDiagnosis {
  plugin: string;
  present: boolean;
  usable: boolean;
  source?: string;
  findings: StoreFinding[];
}

// The lifecycle of a plugin (internal/store, run by the root helper). Each call
// waits for the helper, up to two minutes. They need plugins.manage and a recent
// proof of the password (the API client asks for it, see StepUp.tsx). The hub
// requires a JSON body on POST, so an empty one is sent as {}.
export const installStorePlugin = (
  id: string,
  opts: { version?: string; source?: string } = {},
) =>
  request<StoreActionResult>(
    "POST",
    `/api/store/plugins/${encodeURIComponent(id)}/install`,
    opts,
  );

export const updateStorePlugin = (id: string, version?: string) =>
  request<StoreActionResult>(
    "POST",
    `/api/store/plugins/${encodeURIComponent(id)}/update`,
    version ? { version } : {},
  );

export const removeStorePlugin = (id: string) =>
  // The hub requires a JSON body on every DELETE, POST and PUT (auth.RequireJSON),
  // so the removal sends {} like the install and the update (#573).
  request<StoreActionResult>(
    "DELETE",
    `/api/store/plugins/${encodeURIComponent(id)}`,
    {},
  );

// Switches a plugin back to the version kept on disk (#517). Needs
// plugins.manage and a recent proof of the password.
export const rollbackStorePlugin = (id: string) =>
  request<StoreActionResult>(
    "POST",
    `/api/store/plugins/${encodeURIComponent(id)}/rollback`,
    {},
  );

// Pins the installed version so updates and rollbacks leave it alone, or
// unpins it (#517). Needs plugins.manage; no proof of the password.
export const pinStorePlugin = (id: string) =>
  request<StoreActionResult>(
    "POST",
    `/api/store/plugins/${encodeURIComponent(id)}/pin`,
    {},
  );

export const unpinStorePlugin = (id: string) =>
  request<StoreActionResult>(
    "DELETE",
    `/api/store/plugins/${encodeURIComponent(id)}/pin`,
    {},
  );

export const diagnoseStorePlugin = (id: string) =>
  request<StoreDiagnosis>(
    "GET",
    `/api/store/plugins/${encodeURIComponent(id)}/diagnosis`,
  );

export const repairStorePlugin = (id: string) =>
  request<StoreActionResult>(
    "POST",
    `/api/store/plugins/${encodeURIComponent(id)}/repair`,
    {},
  );

// Installs an app of the store on a server (the hub's own machine without
// node): the hub downloads the package, checks it against the signed index and
// asks the helper of that server. It waits for the helper, up to ten minutes
// (an image can be pulled). Needs apps.manage and a recent proof of the password.
export const installStoreApp = (id: string, version?: string, node?: string, instance?: string) => {
  const body: { version?: string; instance?: string } = {};
  if (version) body.version = version;
  if (instance) body.instance = instance;
  return request<{ op: string; app?: string }>("POST", `/api/store/apps/${encodeURIComponent(id)}/install${appsNode(node)}`, body);
};

export const updateStoreApp = (id: string, opts?: { version?: string; node?: string; automatic?: boolean; reinstall?: boolean }) => {
  const body: { version?: string; automatic?: boolean; reinstall?: boolean } = {};
  if (opts?.version) body.version = opts.version;
  if (opts?.automatic) body.automatic = true;
  if (opts?.reinstall) body.reinstall = true;
  return request<{ op: string; app?: string }>("POST", `/api/store/apps/${encodeURIComponent(id)}/update${appsNode(opts?.node)}`, body);
};

// PLUGINS_CHANGED_EVENT is sent on the window when an install, update or removal
// worked, so what draws plugins (the tabs of the node window) reads them again
// without a page reload.
export const PLUGINS_CHANGED_EVENT = "regulus:plugins-changed";
export const notifyPluginsChanged = () =>
  window.dispatchEvent(new Event(PLUGINS_CHANGED_EVENT));

// A plugin that has a page in the dashboard (GET /api/plugins/ui, #21). node_tab
// is set when the plugin adds a tab to the node window.
export interface PluginUI {
  id: string;
  version: string;
  module: string;
  // permission: what a person must hold to see the tab (#629); absent when anyone may.
  node_tab?: {
    id: string;
    title: { en: string; it: string };
    permission?: string;
  };
  permissions: string[];
}

export const fetchPluginUIs = (signal?: AbortSignal) =>
  request<{ plugins: PluginUI[] }>(
    "GET",
    "/api/plugins/ui",
    undefined,
    signal,
  ).then((r) => r.plugins);

// callPluginOp is the read door of a plugin's page (POST /api/plugins/{id}/call,
// #261): the dashboard makes the call on behalf of the plugin's frame. The hub
// answers with the same JSON as the route behind the operation, or an error
// with a code (ApiError.code).
export const callPluginOp = (id: string, op: string, params?: unknown) =>
  request<unknown>("POST", `/api/plugins/${encodeURIComponent(id)}/call`, {
    op,
    params,
  });

// The SSH terminal of a node (docs/node-access.md). GET /api/agents/{id}/ssh
// tells whether the node has switched SSH access on: "off" (the node's own
// key is not turned on), "on", "key_missing" (the node is on but has no key
// for the hub) or "unsupported" (an agent too old to know about it).
export type SshState = "off" | "on" | "key_missing" | "unsupported";

// The OpenSSH server of the node as the agent reported it (#697); absent when
// the node is not connected, SSH access is on, or the agent is too old to say.
export type SshdState = "missing" | "stopped" | "running";

export interface SshStatus {
  state: SshState;
  // The hub says that a terminal would be refused for this browser because it is
  // on plain HTTP from another machine (and the administrator has not allowed
  // that, Settings, Security): the dashboard shows the terminal off up front
  // (#710). Absent from an older hub.
  terminal_insecure?: boolean;
  sshd?: SshdState;
  username?: string;
  since?: string;
}

export const fetchSshStatus = (id: string, signal?: AbortSignal) =>
  request<SshStatus>(
    "GET",
    `/api/agents/${encodeURIComponent(id)}/ssh`,
    undefined,
    signal,
  );

// requestTerminalTicket asks for the one-time ticket (valid 60 seconds) that
// opens the terminal socket. It needs the step-up (permission terminal.open):
// request() opens the password dialog and repeats the request by itself.
export const requestTerminalTicket = (id: string) =>
  request<{ ticket: string }>(
    "POST",
    `/api/agents/${encodeURIComponent(id)}/terminal/ticket`,
    {},
  ).then((r) => r.ticket);

// terminalSocketURL is the WebSocket address of a terminal session; binary
// frames both ways are the terminal's bytes.
export function terminalSocketURL(
  id: string,
  ticket: string,
  cols: number,
  rows: number,
): string {
  const scheme = window.location.protocol === "https:" ? "wss" : "ws";
  return `${scheme}://${window.location.host}/api/agents/${encodeURIComponent(id)}/terminal?ticket=${encodeURIComponent(ticket)}&cols=${cols}&rows=${rows}`;
}

// A quick command of a user (GET and PUT /api/me/quick-commands, permission
// terminal.open): a name and one or more steps run one after the other.
export interface QuickCommand {
  id: string;
  name: string;
  steps: { command: string }[];
  stop_on_error: boolean;
  // report_result adds the hidden status report after each step, so the chain
  // can show a result; off types the steps as written, one after another, with
  // no result (#722).
  report_result: boolean;
}

// The limits the hub checks, so the editor can say what is wrong before it asks.
export const QUICK_MAX_COMMANDS = 50;
export const QUICK_MAX_STEPS = 20;
export const QUICK_MAX_COMMAND_LENGTH = 1000;

export const fetchQuickCommands = (signal?: AbortSignal) =>
  request<{ commands: QuickCommand[] }>(
    "GET",
    "/api/me/quick-commands",
    undefined,
    signal,
  ).then((r) => r.commands ?? []);

// saveQuickCommands replaces the whole list.
export const saveQuickCommands = (commands: QuickCommand[]) =>
  request<{ commands: QuickCommand[] } | undefined>(
    "PUT",
    "/api/me/quick-commands",
    { commands },
  ).then((r) => r?.commands ?? commands);

// ---- Apps (internal/apps, docs/apps.md): Docker, custom apps, the lifecycle ----

export interface AppsRuntime {
  backend: string;
  installed: boolean;
  compose: boolean;
  // Only the root helper can ask the daemon: `running` means something only
  // when `checked` is true.
  running: boolean;
  checked: boolean;
  checked_at?: string;
  version?: string;
  compose_version?: string;
  podman?: boolean;
  ready: boolean;
  missing: ("docker" | "compose" | "daemon")[];
  install: {
    supported: boolean;
    manager?: string;
    distro?: string;
    packages?: string[];
    compose_packages?: string[];
    reason?: string;
  };
}

export interface AppsPort {
  service: string;
  host?: string;
  container: string;
  protocol: string;
  bind_address?: string;
}

export type AppsState =
  | "running"
  | "stopped"
  | "unhealthy"
  | "partial"
  | "missing";

export interface AppsApp {
  id: string;
  title?: string;
  version?: string;
  custom?: boolean;
  source?: string;
  installed_at: string;
  updated_at?: string;
  previous_version?: string;
  images?: string[];
  ports?: AppsPort[];
  volumes?: AppsVolumeUse[];
  publish?: { host: string; port: number; path?: string };
  status: AppsState;
  update_confirm?: boolean;
  update_confirm_source?: "override" | "catalog";
  update_available?: string;
  update_images?: string[];
  update_permissions?: string[];
  update_digest_notice?: boolean;
  reinstall_needed?: boolean;
  reinstall_available?: boolean;
}

// An install of the container runtime on a machine, as the hub keeps it (#796):
// a reloaded page or another browser still sees it running, and how it ended.
export interface AppsRuntimeOp {
  op: "runtime.install";
  state: "running" | "done" | "failed";
  // How far a running one is: waiting_for_helper or working.
  step?: string;
  code?: string;
  helper_code?: string;
  args?: Record<string, string | number>;
  message?: string;
  started_at: string;
  finished_at?: string;
}

export interface AppsOverview {
  // node_offline and agent_too_old only come for a remote server.
  helper: "ready" | "helper_missing" | "node_offline" | "agent_too_old";
  runtime: AppsRuntime;
  apps: AppsApp[];
  address?: string;
  checked_at?: string;
  runtime_op?: AppsRuntimeOp;
}

// What one machine has for apps, from what it reported last (#795). `id` is empty
// for the hub's own machine; a node that has not reported is `known: false`.
export interface AppsNodeRuntime {
  id: string;
  known: boolean;
  helper?: string;
  runtime: AppsRuntime;
  reported_at?: string;
  runtime_op?: AppsRuntimeOp;
}

export interface AppsFinding {
  level: "error" | "warning";
  code: string;
  service?: string;
  message: string;
  args?: Record<string, string>;
}

export interface AppsVolumeUse {
  service: string;
  kind: "volume" | "named" | "path" | "tmpfs";
  source?: string;
  target: string;
  read_only?: boolean;
}

export interface AppsCheck {
  ok: boolean;
  id: string;
  findings: AppsFinding[];
  summary: {
    services: string[];
    images: string[];
    ports: AppsPort[];
    volumes: AppsVolumeUse[];
    requires: string[];
  };
}

// Every call is about one server: node is its id, and none is the hub's own machine.
const appsNode = (node: string | undefined, first = true) =>
  node ? `${first ? "?" : "&"}node=${encodeURIComponent(node)}` : "";

export const fetchApps = (signal?: AbortSignal, node?: string) =>
  request<AppsOverview>("GET", `/api/apps${appsNode(node)}`, undefined, signal);

// The runtime of every connected machine in one answer; it wakes no helper.
export const fetchAppsRuntimes = (signal?: AbortSignal) =>
  request<{ nodes?: AppsNodeRuntime[] }>("GET", "/api/apps/runtimes", undefined, signal);

// The helper looks at the daemon and the apps again; the answer is the new overview.
export const refreshApps = (node?: string) =>
  request<AppsOverview>("POST", `/api/apps/refresh${appsNode(node)}`, {});

export const installAppsRuntime = (node?: string) =>
  request<{ op: string }>(
    "POST",
    `/api/apps/runtime/install${appsNode(node)}`,
    {},
  );

export const checkCustomApp = (
  name: string,
  compose: string,
  signal?: AbortSignal,
  node?: string,
) =>
  request<AppsCheck>(
    "POST",
    `/api/apps/custom/check${appsNode(node)}`,
    { name, compose },
    signal,
  );

export const installCustomApp = (
  name: string,
  compose: string,
  node?: string,
) =>
  request<{ op: string; app?: string }>(
    "POST",
    `/api/apps/custom${appsNode(node)}`,
    { name, compose },
  );

// ---- Automated apps (#810): a public GitHub repository, read by the hub ----

export type AutomatedFieldKind = "image" | "port" | "volume" | "env" | "var";

export interface AutomatedField {
  id: string;
  kind: AutomatedFieldKind;
  service?: string;
  key: string;
  value: string;
  required?: boolean;
  private_hint?: boolean;
}

export interface AutomatedComponent {
  service: string;
  image?: string;
  build?: string;
  dockerfile?: string;
  ports: string[];
  volumes: string[];
  networks: string[];
  depends_on: string[];
  // What the registry said about the image (#1183); absent from an older hub.
  image_resolution?: ImageResolution;
}

// The image of a service, read from its registry by the hub. A digest is only
// ever one the registry gave: "not_resolved" has none and says why (reason).
export type ImageStatus = "resolved" | "checked" | "not_resolved" | "no_image";

export interface ImageResolution {
  status: ImageStatus;
  image?: string;
  registry?: string;
  repository?: string;
  tag?: string;
  digest?: string;
  // registry/repository@digest, what gets installed.
  pinned?: string;
  read_at?: string;
  reason?: string;
}

export interface AutomatedNote {
  level: "info" | "warning" | "error";
  code: string;
  service?: string;
  message: string;
  args?: Record<string, string>;
}

export interface AutomatedSource {
  url: string;
  owner: string;
  repo: string;
  ref: string;
  path?: string;
  compose_path?: string;
  env_path?: string;
  files: string[];
}

export interface AutomatedAnalysis {
  source: AutomatedSource;
  components: AutomatedComponent[];
  fields: AutomatedField[];
  notes: AutomatedNote[];
  dockerfiles: { path: string; expose: string[]; env: string[]; volumes: string[] }[];
  template: string;
}

export interface AutomatedExtraEnv {
  service: string;
  key: string;
  value: string;
}

export interface AutomatedRender extends AppsCheck {
  compose: string;
}

// The hub reads the repository; nothing is written on any machine.
export const analyzeAutomatedApp = (url: string, signal?: AbortSignal) =>
  request<AutomatedAnalysis>("POST", "/api/apps/automated/analyze", { url }, signal);

// An image typed by the person is resolved the same way as the repository's
// (#1183); nothing is written on any machine.
export const resolveAutomatedImage = (image: string, signal?: AbortSignal) =>
  request<ImageResolution>("POST", "/api/apps/automated/image", { image }, signal);

// The values go into the template; the file is checked as a custom app on the chosen server.
export const renderAutomatedApp = (
  body: {
    name: string;
    template: string;
    values: Record<string, string>;
    removed: string[];
    extra: AutomatedExtraEnv[];
    source: string;
    web_port?: number;
    web_path?: string;
  },
  node?: string,
  signal?: AbortSignal,
) =>
  request<AutomatedRender>(
    "POST",
    `/api/apps/automated/render${appsNode(node)}`,
    body,
    signal,
  );

export const controlApp = (
  id: string,
  action: "start" | "stop" | "restart",
  node?: string,
) =>
  request<{ op: string }>(
    "POST",
    `/api/apps/${encodeURIComponent(id)}/${action}${appsNode(node)}`,
    {},
  );

export const setAppUpdatePolicy = (id: string, confirm: boolean | null, node?: string) =>
  request<{ id: string; node: string; update_confirm: boolean; update_confirm_source: "override" | "catalog" }>(
    "PUT",
    `/api/apps/${encodeURIComponent(id)}/update-policy${appsNode(node)}`,
    { confirm },
  );

// Removing keeps the data unless deleteData; deleting it sends the typed name
// as `confirm`, which the hub checks (a script cannot delete by accident).
export const removeApp = (id: string, deleteData: boolean, node?: string) =>
  request<{ op: string }>(
    "DELETE",
    `/api/apps/${encodeURIComponent(id)}${deleteData ? `?delete_data=true&confirm=${encodeURIComponent(id)}${appsNode(node, false)}` : appsNode(node)}`,
    {},
  );

// ---- The profile of the account (#864) ----

// First name, last name, email address, time zone, quiet hours and whether
// there is a picture. All of it is optional and none of it is used to sign in.
export interface Profile {
  first_name: string;
  last_name: string;
  email: string;
  timezone: string;
  browser_timezone?: string;
  quiet_start: string;
  quiet_end: string;
  has_picture: boolean;
  // Changes with the picture, so the page asks for the new one.
  picture_version?: number;
}

export const fetchProfile = (signal?: AbortSignal) =>
  request<Profile>("GET", "/api/account/profile", undefined, signal);

// A changed email needs a recent proof of the password. The Account card shows
// that confirmation in a window of its own that stays open (AccountTab), so the
// shared one does not open by itself here.
export const saveProfile = (change: Partial<Pick<Profile, "first_name" | "last_name" | "email" | "timezone" | "quiet_start" | "quiet_end">>) =>
  request<Profile>("PATCH", "/api/account/profile", change, undefined, false, false, true);

// The picture is sent as the base64 of the file inside JSON, like every other
// change; the hub decodes it and keeps a PNG or a JPEG of the right size only.
export const uploadPicture = (base64: string) =>
  request<Profile>("PUT", "/api/account/picture", { data: base64 });

export const removePicture = () => request<void>("DELETE", "/api/account/picture", {});

export const pictureUrl = (version?: number) => `/api/account/picture?v=${version ?? 0}`;

// The profile of another account and its picture, for users.manage (#864).
export const fetchUserProfile = (username: string, signal?: AbortSignal) =>
  request<Profile>("GET", `/api/users/${encodeURIComponent(username)}/profile`, undefined, signal);

// Another account's names and email, and its picture removed (users.manage,
// with the step-up; the shared confirmation opens by itself, #900).
export const saveUserProfile = (username: string, change: Partial<Pick<Profile, "first_name" | "last_name" | "email">>) =>
  request<Profile>("PATCH", `/api/users/${encodeURIComponent(username)}/profile`, change);

export const removeUserPicture = (username: string) =>
  request<void>("DELETE", `/api/users/${encodeURIComponent(username)}/picture`, {});

// The own profile changed (names or picture): the account menu reads it again.
export const PROFILE_CHANGED_EVENT = "regulus:profile-changed";
export const notifyProfileChanged = () => window.dispatchEvent(new Event(PROFILE_CHANGED_EVENT));

// The name to show for an account: first and last name when it has them, else
// the username, which stays the handle (#900). The audit log never uses this.
export const displayName = (p: { first_name?: string; last_name?: string } | null | undefined, username: string): string =>
  [p?.first_name, p?.last_name].filter(Boolean).join(" ") || username;

export const userPictureUrl = (username: string, version?: number) =>
  `/api/users/${encodeURIComponent(username)}/picture?v=${version ?? 0}`;

// The most the hub keeps of a picture (internal/auth, MaxPictureBytes): the
// page says so before it sends a file that is certainly too large.
export const MAX_PICTURE_BYTES = 256 * 1024;

export interface AppsBindSettings {
  bind_address: string;
}

export const getAppsBindAddress = (signal?: AbortSignal) =>
  request<AppsBindSettings>("GET", "/api/settings/apps-bind", undefined, signal);

export const setAppsBindAddress = (bind_address: string) =>
  request<AppsBindSettings>("PUT", "/api/settings/apps-bind", { bind_address });

export interface AutomationRecord<T = unknown> {
  definition: T;
  owner: string;
  created_at: string;
  updated_at: string;
}

export interface AutomationRunStep {
  kind: string;
  target?: string;
  result: string;
  code?: string;
}

export interface AutomationRun {
  id: string;
  automation_id: string;
  version: number;
  owner: string;
  trigger_kind: string;
  trigger_ref?: string;
  outcome: "ok" | "failed" | "skipped" | "refused";
  steps: AutomationRunStep[];
  started_at: string;
  ended_at: string;
}

export interface AutomationDryLine {
  status: "ok" | "warn" | "fail" | "unknown";
  key: string;
  args?: Record<string, string | number>;
}

export interface AutomationDryRunReport {
  checks: AutomationDryLine[];
  plan: AutomationDryLine[];
  runnable: boolean;
}

export const fetchAutomations = <T = unknown>(signal?: AbortSignal) =>
  request<{ automations: AutomationRecord<T>[] }>("GET", "/api/automations", undefined, signal);

export const createAutomation = <T = unknown>(def: T) =>
  request<AutomationRecord<T>>("POST", "/api/automations", def);

export const updateAutomation = <T = unknown>(id: string, def: T) =>
  request<AutomationRecord<T>>("PUT", `/api/automations/${encodeURIComponent(id)}`, def);

export const deleteAutomation = (id: string) =>
  request<{ deleted: string }>("DELETE", `/api/automations/${encodeURIComponent(id)}`, {});

// `updatedAt` is the record the person looked at: the hub refuses (409 automation_changed)
// when it was saved again since.
export const enableAutomation = <T = unknown>(id: string, updatedAt: string) =>
  request<AutomationRecord<T>>("POST", `/api/automations/${encodeURIComponent(id)}/enable`, { updated_at: updatedAt });

export const disableAutomation = <T = unknown>(id: string) =>
  request<AutomationRecord<T>>("POST", `/api/automations/${encodeURIComponent(id)}/disable`, {});

export const dryRunAutomation = <T = unknown>(id: string, def?: T) =>
  request<AutomationDryRunReport>("POST", `/api/automations/${encodeURIComponent(id)}/dry-run`, def ?? {});

export const fetchAutomationRuns = (id: string, signal?: AbortSignal) =>
  request<{ runs: AutomationRun[] }>("GET", `/api/automations/${encodeURIComponent(id)}/runs`, undefined, signal);

export interface PendingPromotionView {
  agent_id: string;
  agent_name: string;
  requested_at: string;
  expires_at: string;
  autonomous: boolean;
  requires_token: boolean;
}

export interface PromotionStatus {
  pending?: PendingPromotionView;
  autonomous_nodes: Record<string, boolean>;
}

export interface PromoteApprovePayload {
  agent_id: string;
  token?: string;
  target: "hub-redundant" | "hub";
  transfer_data?: boolean;
  old_hub_role?: "hub-redundant" | "agent";
  confirm_name: string;
}

export const fetchPromotionStatus = (signal?: AbortSignal) =>
  request<PromotionStatus>("GET", "/api/redundancy/promote", undefined, signal);

export const approvePromotion = (payload: PromoteApprovePayload) =>
  request<{ agent_id: string; target: string; transition: string }>(
    "POST",
    "/api/redundancy/promote/approve",
    payload,
  );

export const cancelPromotion = (agentID: string) =>
  request<{ status: string }>("POST", "/api/redundancy/promote/cancel", { agent_id: agentID });

export const demoteNode = (agentID: string, confirmName: string) =>
  request<{ agent_id: string; role: string; transition: string }>(
    "POST",
    "/api/redundancy/demote",
    { agent_id: agentID, confirm_name: confirmName },
  );
export interface AppText {
  en: string;
  it: string;
}

export interface AppScreenshotView {
  index: number;
  /** false, with no src, when the index gives nothing to verify the image against. */
  available: boolean;
  src?: string;
  source?: string;
  caption: AppText;
  alt: AppText;
}

export interface AppSheetView {
  tagline: AppText;
  description: AppText;
  license?: string;
  links: { home?: string; source?: string; docs?: string; support?: string; changelog?: string };
  screenshots?: AppScreenshotView[];
  screenshots_total?: number;
  screenshots_truncated?: boolean;
}

export interface AppInterface {
  kind: string;
  name: AppText;
  docs?: string;
  auth?: string;
  provided_by?: string;
  note: AppText;
}

export interface AppVersionDetail {
  version: string;
  instructions?: AppText[];
  companions?: { name: AppText; kind: string; app?: string; link?: string; rule: string; range?: string; note: AppText }[];
}

export interface StoreAppDetail {
  id: string;
  integrated?: boolean;
  sheet?: AppSheetView;
  internet?: { runtime: string; why: AppText };
  access?: { interfaces: AppInterface[] };
  requirements?: { architectures?: string[]; memory_mib?: number; disk_mib?: number };
  versions: AppVersionDetail[];
}

export const fetchStoreAppDetail = (id: string, signal?: AbortSignal) =>
  request<StoreAppDetail>("GET", `/api/store/apps/${encodeURIComponent(id)}`, undefined, signal);

export interface AppSettingsField {
  id: string;
  label_en: string;
  label_it: string;
  type: "text" | "port" | "secret" | "boolean";
  value?: string;
  secret_set?: boolean;
  requires_recreate?: boolean;
}

export interface AppSettingsView {
  id: string;
  kind: "store" | "custom" | "automated";
  fields: AppSettingsField[];
}

export const fetchAppSettings = (id: string, node?: string, signal?: AbortSignal) => {
  const qs = node ? `?node=${encodeURIComponent(node)}` : "";
  return request<AppSettingsView>("GET", `/api/apps/${encodeURIComponent(id)}/settings${qs}`, undefined, signal);
};

export const applyAppSettings = (id: string, values: Record<string, string>, node?: string) => {
  const qs = node ? `?node=${encodeURIComponent(node)}` : "";
  return request<{ id: string; recreate_needed: boolean; changed_fields: string[] }>(
    "PUT",
    `/api/apps/${encodeURIComponent(id)}/settings${qs}`,
    { values },
  );
};

export interface AppsAutoUpdateConfig {
  // False while the hub cannot turn the feature on.
  available: boolean;
  notification_ready?: boolean;
  apps: string[];
  window: string;
  min_channel?: "alpha" | "beta" | "stable";
  automation_installed: boolean;
  automation_id: string;
  automation_version: string;
  required_permission: string;
}

export const fetchAppsAutoUpdate = (signal?: AbortSignal) =>
  request<AppsAutoUpdateConfig>("GET", "/api/apps/auto-update", undefined, signal);

export const saveAppsAutoUpdate = (payload: {
  apps: string[];
  window: string;
  min_channel?: "alpha" | "beta" | "stable";
  confirm_install?: boolean;
}) => request<AppsAutoUpdateConfig>("PUT", "/api/apps/auto-update", payload);

export interface DoctorCheckResult {
  id: string;
  category: string;
  status: "pass" | "warn" | "fail";
  summary: string;
  detail?: string;
  remediation?: string;
}

export interface DoctorReport {
  role: string;
  status: "pass" | "warn" | "fail";
  checks: DoctorCheckResult[];
}

export const fetchDoctor = (signal?: AbortSignal) =>
  request<DoctorReport>("GET", "/api/doctor", undefined, signal);

export type NetworkMode = "loopback" | "https" | "proxy";

export interface NetworkSetupState {
  mode: NetworkMode;
  listen: string;
  public_url: string;
  tls_cert: string;
  tls_key: string;
  trusted_proxies?: string[];
  passkeys_ready: boolean;
  terminal_ready: boolean;
  config_path?: string;
  config_writable: boolean;
  env_overrides?: string[];
}

export interface NetworkSetupRequest {
  mode: NetworkMode;
  listen: string;
  public_url?: string;
  tls_cert?: string;
  tls_key?: string;
  self_signed?: boolean;
  trusted_proxies?: string[];
}

export interface NetworkCheckItem {
  id: string;
  status: "pass" | "warn" | "fail";
  summary: string;
  detail?: string;
}

export interface NetworkValidationResult {
  valid: boolean;
  checks: NetworkCheckItem[];
  normalized: NetworkSetupRequest;
}

export const fetchNetworkSetup = (signal?: AbortSignal) =>
  request<NetworkSetupState>("GET", "/api/setup/network", undefined, signal);

export const validateNetworkSetup = (payload: NetworkSetupRequest) =>
  request<NetworkValidationResult>("POST", "/api/setup/network/validate", payload);


