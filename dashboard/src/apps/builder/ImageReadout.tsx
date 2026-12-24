import type { ImageResolution } from "../../api";
import { useT, type MessageKey } from "../../i18n";
import { Notice } from "../../components";
import { formatDateTime } from "../../time";

// ImageReadout says what the hub read about the image of a service: the tag, the
// digest that gets installed, the registry and when it was read, or why it
// could not be resolved (#1183). It never shows a digest the hub did not give.
export function ImageReadout({ info, busy }: { info?: ImageResolution; busy: boolean }) {
  const t = useT();
  if (busy) return <Notice kind="info">{t("apps.automated.image.resolving")}</Notice>;
  if (!info || info.status === "no_image") return null;
  const at = info.read_at ? formatDateTime(info.read_at) : "";
  if (info.status === "not_resolved") {
    const key = `apps.automated.image.reason.${info.reason ?? "unreachable"}` as MessageKey;
    const reason = t(key);
    return <Notice kind="warn">{t("apps.automated.image.notResolved", { reason: reason === key ? "" : reason })}</Notice>;
  }
  return (
    <Notice kind="success">
      {t(info.status === "checked" ? "apps.automated.image.checked" : "apps.automated.image.resolved", { tag: info.tag ?? "", registry: info.registry ?? "", digest: info.digest ?? "", at })}
    </Notice>
  );
}
