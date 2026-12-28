import { useEffect, useState } from "react";
import {
  fetchNetworkSetup,
  validateNetworkSetup,
  type NetworkMode,
  type NetworkSetupState,
  type NetworkValidationResult,
} from "../api";
import {
  Button,
  Card,
  Checkbox,
  ChoiceCard,
  ChoiceGrid,
  CopyButton,
  Field,
  FormGrid,
  Input,
  Notice,
  Row,
  StatusList,
  Text,
} from "../components";
import { useT } from "../i18n";

// The dashboard only checks a configuration: saving it is done on the hub's
// console, where a wrong value can be put right (ARCH-9).
const SETUP_COMMAND = "sudo regulus setup-network";

export function NetworkSetupCard() {
  const t = useT();
  const [state, setState] = useState<NetworkSetupState | null>(null);
  const [mode, setMode] = useState<NetworkMode>("loopback");
  const [listen, setListen] = useState("127.0.0.1:8080");
  const [publicURL, setPublicURL] = useState("");
  const [selfSigned, setSelfSigned] = useState(false);
  const [tlsCert, setTlsCert] = useState("");
  const [tlsKey, setTlsKey] = useState("");
  const [proxiesText, setProxiesText] = useState("127.0.0.1, ::1");

  const [validation, setValidation] = useState<NetworkValidationResult | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    const ctrl = new AbortController();
    fetchNetworkSetup(ctrl.signal)
      .then((s) => {
        setState(s);
        setMode(s.mode);
        setListen(s.listen);
        setPublicURL(s.public_url);
        setTlsCert(s.tls_cert);
        setTlsKey(s.tls_key);
        if (s.trusted_proxies && s.trusted_proxies.length > 0) {
          setProxiesText(s.trusted_proxies.join(", "));
        }
      })
      .catch(() => {});
    return () => ctrl.abort();
  }, []);

  const selectMode = (next: NetworkMode) => {
    setMode(next);
    setValidation(null);
    if (next === "loopback") {
      setListen("127.0.0.1:8080");
    } else if (next === "https") {
      if (listen === "127.0.0.1:8080") setListen("0.0.0.0:8443");
    } else if (next === "proxy") {
      setListen("127.0.0.1:8080");
    }
  };

  const buildPayload = () => ({
    mode,
    listen,
    public_url: mode === "loopback" ? "" : publicURL,
    self_signed: mode === "https" ? selfSigned : false,
    tls_cert: mode === "https" && !selfSigned ? tlsCert : "",
    tls_key: mode === "https" && !selfSigned ? tlsKey : "",
    trusted_proxies:
      mode === "proxy"
        ? proxiesText
            .split(",")
            .map((v) => v.trim())
            .filter(Boolean)
        : undefined,
  });

  const onValidate = async () => {
    setBusy(true);
    setError(null);
    try {
      setValidation(await validateNetworkSetup(buildPayload()));
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Card
      as="section"
      variant="ruled"
      mt={16}
      headingId="netsetup-heading"
      title={t("core.netsetup.title")}
      description={t("core.netsetup.desc")}
    >
      {state?.env_overrides && state.env_overrides.length > 0 && (
        <Notice kind="warn">{t("core.netsetup.envWarn", { vars: state.env_overrides.join(", ") })}</Notice>
      )}
      <ChoiceGrid columns={3} label={t("core.netsetup.title")}>
        <ChoiceCard
          name={t("core.netsetup.mode.loopback")}
          description={t("core.netsetup.mode.loopbackDesc")}
          selected={mode === "loopback"}
          onSelect={() => selectMode("loopback")}
        />
        <ChoiceCard
          name={t("core.netsetup.mode.https")}
          description={t("core.netsetup.mode.httpsDesc")}
          selected={mode === "https"}
          onSelect={() => selectMode("https")}
        />
        <ChoiceCard
          name={t("core.netsetup.mode.proxy")}
          description={t("core.netsetup.mode.proxyDesc")}
          selected={mode === "proxy"}
          onSelect={() => selectMode("proxy")}
        />
      </ChoiceGrid>

      <FormGrid>
        <Field label={t("core.netsetup.listen")} required>
          <Input mono value={listen} onChange={(e) => setListen(e.target.value)} />
        </Field>
        {mode !== "loopback" && (
          <Field label={t("core.netsetup.publicUrl")}>
            <Input
              mono
              value={publicURL}
              placeholder="https://hub.example.com"
              onChange={(e) => setPublicURL(e.target.value)}
            />
          </Field>
        )}
        {mode === "https" && (
          <>
            <Checkbox
              label={t("core.netsetup.selfSigned")}
              checked={selfSigned}
              onChange={(e) => setSelfSigned(e.target.checked)}
            />
            {!selfSigned && (
              <>
                <Field label={t("core.netsetup.tlsCert")} required>
                  <Input mono value={tlsCert} onChange={(e) => setTlsCert(e.target.value)} />
                </Field>
                <Field label={t("core.netsetup.tlsKey")} required>
                  <Input mono value={tlsKey} onChange={(e) => setTlsKey(e.target.value)} />
                </Field>
              </>
            )}
          </>
        )}
        {mode === "proxy" && (
          <Field label={t("core.netsetup.trustedProxies")} required>
            <Input mono value={proxiesText} onChange={(e) => setProxiesText(e.target.value)} />
          </Field>
        )}
      </FormGrid>

      {error && <Notice kind="error">{error}</Notice>}
      {validation && (
        <StatusList
          items={validation.checks.map((c) => ({
            key: c.id,
            tone: c.status === "pass" ? "ok" : c.status === "warn" ? "warn" : "crit",
            word: c.status.toUpperCase(),
            children: c.summary,
            details: c.detail ? [c.detail] : undefined,
          }))}
        />
      )}

      <Row actions as="p">
        <Button busy={busy} onClick={() => void onValidate()}>
          {t("core.netsetup.validate")}
        </Button>
      </Row>

      <div className="command-box">
        <Text as="p" tone="muted">{t("core.netsetup.cliHint")}</Text>
        <Text as="code" mono className="wrap">
          {SETUP_COMMAND}
        </Text>
        <CopyButton text={SETUP_COMMAND} label={t("core.netsetup.copy")} />
      </div>
    </Card>
  );
}
