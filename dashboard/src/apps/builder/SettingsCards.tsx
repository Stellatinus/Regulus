import { useT } from "../../i18n";
import { Button, Field, Input, Text, Row } from "../../components";
import { ImageReadout } from "./ImageReadout";
import { DescribeInput, PrivateFlag, RemoveButton, ServiceLabel } from "./EnvRows";
import type { Builder } from "./useBuilder";

// The settings of the right column, as three cards: package and network
// (images and ports), environment variables (with the *Private information*
// flag) and volumes. Shown once the hub has read the repository.
export function SettingsCards({ b }: { b: Builder }) {
  const t = useT();
  const { live, patch, remove } = b;
  const images = live.filter((r) => r.kind === "image");
  const ports = live.filter((r) => r.kind === "port");
  const envs = live.filter((r) => r.kind === "env");
  const vars = live.filter((r) => r.kind === "var");
  const vols = live.filter((r) => r.kind === "volume");
  const multi = b.services.length > 1;

  return (
    <>
      <div className="editor-step-card">
        <Text className="form-label" tone="cpu">
          {t("apps.automated.package")}
        </Text>
        {images.map((r) => (
          <div key={r.id}>
            <Field id={`f-${r.id}`} label={<>{t("apps.automated.image")}<ServiceLabel row={r} multi={multi} /></>} hint={r.required && r.value.trim() === "" ? t("apps.automated.image.needed") : undefined}>
              <Input mono type="text" value={r.value} placeholder="ghcr.io/org/app:1.0" spellCheck={false} aria-invalid={r.required && r.value.trim() === ""} onChange={(e) => patch(r.id, { value: e.target.value })} onBlur={() => void b.resolveImage(r.id)} />
            </Field>
            <ImageReadout info={b.images[r.id]} busy={b.resolving === r.id} />
          </div>
        ))}
        {ports.length === 0 && <Text as="p" tone="muted" size={12} flush>{t("apps.automated.noPorts")}</Text>}
        {ports.map((r) => (
          <div key={r.id} className="config-field">
            <div className="config-kv-row ports">
              <Text mono size={11.5}>
                {t("apps.automated.port", { port: r.key })}
                <ServiceLabel row={r} multi={multi} />
              </Text>
              <Input mono type="text" inputMode="numeric" value={r.value} placeholder={t("apps.automated.port.none")} aria-label={t("apps.automated.port.of", { port: r.key })} onChange={(e) => patch(r.id, { value: e.target.value })} />
              <RemoveButton row={r} remove={remove} />
            </div>
          </div>
        ))}
      </div>

      <div className="editor-step-card">
        <Row align="center" justify="between">
          <Text className="form-label" tone="violet">
            {t("apps.automated.env")}
          </Text>
          <Button variant="action" size="mini" onClick={b.addVariable}>
            {t("apps.automated.env.add")}
          </Button>
        </Row>
        {envs.length === 0 && <Text as="p" tone="muted" size={12} flush>{t("apps.automated.env.none")}</Text>}
        {envs.map((r) => (
          <div key={r.id} className="config-field">
            <div className="config-kv-row">
              <Input mono type="text" placeholder={t("apps.automated.key")} aria-label={t("apps.automated.key")} readOnly={!r.extra} value={r.key} onChange={(e) => patch(r.id, { key: e.target.value })} title={multi ? r.service : undefined} />
              <Input mono type="text" placeholder={t("apps.automated.value")} aria-label={t("apps.automated.valueOf", { name: r.key || r.id })} value={r.value} aria-invalid={r.required && r.value.trim() === ""} onChange={(e) => patch(r.id, { value: e.target.value })} />
              <PrivateFlag row={r} patch={patch} />
              <RemoveButton row={r} remove={remove} />
            </div>
            <DescribeInput row={r} patch={patch} />
          </div>
        ))}
        {vars.length > 0 && <span className="form-label">{t("apps.automated.vars")}</span>}
        {vars.map((r) => (
          <div key={r.id} className="config-field">
            <div className="config-kv-row">
              <Input mono type="text" readOnly aria-label={t("apps.automated.key")} value={r.key} />
              <Input mono type="text" placeholder={t("apps.automated.value")} aria-label={t("apps.automated.valueOf", { name: r.key })} value={r.value} aria-invalid={r.required && r.value.trim() === ""} onChange={(e) => patch(r.id, { value: e.target.value })} />
              <PrivateFlag row={r} patch={patch} />
              <RemoveButton row={r} remove={remove} />
            </div>
            <DescribeInput row={r} patch={patch} />
          </div>
        ))}
      </div>

      <div className="editor-step-card">
        <Text className="form-label" tone="amber">
          {t("apps.automated.volumes")}
        </Text>
        {vols.length === 0 && <Text as="p" tone="muted" size={12} flush>{t("apps.automated.volumes.none")}</Text>}
        {vols.map((r) => (
          <div key={r.id} className="config-field">
            <div className="config-kv-row">
              <Input mono type="text" placeholder="./data" aria-label={t("apps.automated.volume.of", { path: r.key })} value={r.value} onChange={(e) => patch(r.id, { value: e.target.value })} />
              <Text mono size={11.5}>
                → {r.key}
                <ServiceLabel row={r} multi={multi} />
              </Text>
              <PrivateFlag row={r} patch={patch} />
              <RemoveButton row={r} remove={remove} />
            </div>
            <DescribeInput row={r} patch={patch} />
          </div>
        ))}
      </div>

      <div className="editor-step-card">
        <Text className="form-label" tone="cpu">
          {t("apps.automated.webTitle")}
        </Text>
        <Field label={t("apps.automated.webPort")} hint={t("apps.automated.webPortHint")}>
          <Input mono type="text" inputMode="numeric" placeholder="8080" value={b.webPort} onChange={(e) => b.setWebPort(e.target.value)} />
        </Field>
        <Field label={t("apps.automated.webPath")}>
          <Input mono type="text" placeholder="/" value={b.webPath} onChange={(e) => b.setWebPath(e.target.value)} />
        </Field>
      </div>
    </>
  );
}
