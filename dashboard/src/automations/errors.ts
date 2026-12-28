import { ApiError, apiErrorText } from "../api";
import type { MessageKey } from "../i18n";

// The codes of /api/automations that have a text here; any other shows the hub's own words.
const CODES: Record<string, MessageKey> = Object.fromEntries(
  [
    "automation_not_found",
    "automation_exists",
    "too_many_automations",
    "invalid_json",
    "invalid_version",
    "invalid_id",
    "invalid_name",
    "invalid_node",
    "invalid_trigger_kind",
    "invalid_trigger_param",
    "invalid_condition_kind",
    "invalid_condition_from",
    "invalid_condition_to",
    "invalid_require_node",
    "invalid_require_kind",
    "invalid_require_name",
    "invalid_when_off",
    "too_many_requires",
    "missing_actions",
    "too_many_actions",
    "invalid_action_kind",
    "missing_detail",
    "detail_too_long",
    "missing_node",
    "missing_name",
    "definition_too_large",
    "automation_changed",
    "enable_permission_denied",
    "trigger_not_available",
    "owner_unavailable",
    "requirement_check_failed",
    "transfers_not_supported",
  ].map((code) => [code, `automations.error.${code}` as MessageKey]),
);

export function automationErrorText(t: (key: MessageKey, params?: Record<string, string | number>) => string, err: unknown): string {
  const key = err instanceof ApiError && err.code !== undefined && Object.hasOwn(CODES, err.code) ? CODES[err.code] : undefined;
  // The hub's own words say which requirement failed: they are kept after ours.
  return key ? t(key, { error: (err as ApiError).message }) : apiErrorText(t, err);
}
