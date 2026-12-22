import { ApiError, apiErrorText } from "../api";
import type { MessageKey } from "../i18n";

// AuthForm names the form an answer belongs to: the same status means
// different things on each.
export type AuthForm = "login" | "code" | "setup";

type Translate = (key: MessageKey, params?: Record<string, string | number>) => string;

// BUSY_RETRIES is how many times a form tries again by itself when the hub
// answers 503 (too many passwords being checked at once).
export const BUSY_RETRIES = 3;

// authErrorText turns what a sign-in, code or setup request failed with into
// a sentence in the user's language. The hub's English text is shown only
// for answers without a key of their own (a 400 on input the hub refused).
export function authErrorText(t: Translate, form: AuthForm, err: unknown): string {
  if (!(err instanceof ApiError)) return apiErrorText(t, err);
  switch (err.status) {
    case 401:
      if (form === "code") return t(err.code === "login_expired" ? "auth.error.expired" : "auth.error.code");
      return t("auth.error.credentials");
    case 403:
      if (form === "setup") return t("auth.error.setupToken");
      if (form === "login" && err.code === "passkey_required") return t("auth.error.passkeyRequired");
      break;
    case 409:
      if (form === "setup") return t("auth.error.setupDone");
      break;
    case 429: {
      if (err.retryAfter === undefined) return t("auth.error.tooManyLater");
      const minutes = Math.max(1, Math.ceil(err.retryAfter / 60));
      return t(minutes === 1 ? "auth.error.tooManyOne" : "auth.error.tooMany", { minutes });
    }
    case 503:
      return t("auth.error.busyGaveUp");
  }
  return apiErrorText(t, err);
}
