import { ApiError, apiErrorText, type StoreProgress } from "../api";
import { useT, type MessageKey } from "../i18n";
import { NoAnswer } from "./logic";

const STORE_CODES = new Set([
  "plugin_not_found",
  "app_not_found",
  "not_installed",
  "source_unknown",
  "already_installed",
  "up_to_date",
  "source_ambiguous",
  "no_source",
  "plugins_off",
  "busy",
  "no_compatible_version",
  "version_not_offered",
  "source_unavailable",
  "download_failed",
  "helper_timeout",
  "plugin_unhealthy",
  "needs_unmet",
  "required_by",
  "dependency_cycle",
  "plugin_pinned",
  "no_previous_version",
  "rollback_unhealthy",
]);

const HELPER_CODES = new Set([
  "not_verified",
  "checksum",
  "incompatible",
  "yanked",
  "unsafe_package",
  "bad_manifest",
  "already_installed",
  "not_installed",
  "source_mismatch",
  "hand_installed",
  "plugins_dir",
  "test_only",
  "needs_unmet",
  "required_by",
  "dependency_cycle",
  "no_previous_version",
  "internal",
]);

// storeErrorText is the text of a refused install, update or removal in the
// language of the page. The store's codes have texts of their own ("busy" and
// "plugin_not_found" mean other things elsewhere), so they are not in the hub's
// general list; anything else (a lost session, no permission, the network)
// falls back to the usual text of the error.
export function storeErrorText(t: ReturnType<typeof useT>, err: unknown): string {
  if (err instanceof ApiError && err.code) {
    const text = storeCodeText(t, err.code, err.args);
    // The supervisor's reason for an unhealthy plugin (its own words, in English).
    const reason = err.code === "plugin_unhealthy" ? String(err.args?.reason ?? "") : "";
    if (text) return reason ? `${text} (${reason})` : text;
  }
  return apiErrorText(t, err);
}

// storeCodeText is the text of a store code (and of the helper's own code), or
// "" when the code is not one of the store's. A failed operation that another
// administrator started (GET /api/store/progress) carries the same codes.
function storeCodeText(t: ReturnType<typeof useT>, code: string, args?: Record<string, string | number>): string {
  const helper = String(args?.helper_code ?? "");
  if (code === "helper_failed")
    return HELPER_CODES.has(helper) ? t(`store.error.helper.${helper}` as MessageKey) : t("store.error.helper_failed", { code: helper || "?" });
  if (!STORE_CODES.has(code)) return "";
  const key = `store.error.${code}` as MessageKey;
  switch (code) {
    case "needs_unmet":
      return t(key, { plugin: String(args?.plugin ?? ""), missing: String(args?.missing ?? "") });
    case "required_by":
      return t(key, {
        plugin: String(args?.plugin ?? ""),
        dependents: String(args?.dependents ?? ""),
        capabilities: String(args?.capabilities ?? ""),
      });
    case "dependency_cycle":
      return t(key, { cycle: String(args?.cycle ?? "") });
    case "plugin_pinned":
      return t(key, { plugin: String(args?.plugin ?? ""), version: String(args?.version ?? "") });
    case "no_previous_version":
      return t(key, { plugin: String(args?.plugin ?? "") });
    case "rollback_unhealthy": {
      const restored = String(args?.restored ?? "");
      const params = { version: String(args?.version ?? ""), reason: String(args?.reason ?? "") };
      return restored
        ? t(key, { ...params, restored })
        : t("store.error.rollback_unhealthy_unrestored" as MessageKey, params);
    }
    default:
      return t(key);
  }
}

// How long the page waits for the answer of an install, update, removal or
// repair: the hub waits two minutes for its helper and a download can take
// longer, so this is only the point where the page stops saying "installing"
// for good (#524).
export const ANSWER_DEADLINE_MS = 5 * 60 * 1000;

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

// How often the page asks the hub where an install, update or removal is: fast
// while one is running (here or started elsewhere), slowly otherwise, so a
// reload, or another administrator's operation, shows up.
export const PROGRESS_POLL_MS = 1000;

export const PROGRESS_IDLE_POLL_MS = 5000;

const STEPS = ["downloading", "verifying", "installing", "removing", "repairing", "testing", "rolling_back"];

// stepText is the text of the current step, in the language of the page.
export function stepText(t: ReturnType<typeof useT>, p: StoreProgress | null): string {
  if (p?.state === "failed") {
    const args: Record<string, string | number> = { ...(p.args ?? {}) };
    if (p.helper_code) args.helper_code = p.helper_code;
    return t("store.step.failed", { reason: storeCodeText(t, p.code ?? "", args) || p.message || t("store.step.unknown") });
  }
  if (!p || !p.step || !STEPS.includes(p.step)) return t("store.step.starting");
  if (p.step === "downloading" && p.percent >= 0) return t("store.step.downloadingPercent", { percent: p.percent });
  return t(`store.step.${p.step}` as MessageKey);
}
