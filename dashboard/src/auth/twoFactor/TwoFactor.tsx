import { useCallback, useEffect, useState } from "react";
import { ApiError, fetchTwoFactor, type TwoFactorStatus } from "../../api";
import { Card, Notice } from "../../components";
import { useT } from "../../i18n";
import { useSession } from "../../session";
import { errorMessage } from "../../useApiList";
import { Disabled } from "./Disabled";
import { Enabled } from "./Enabled";
import { RecoveryCodes } from "./RecoveryCodes";

type Load = { kind: "loading" } | { kind: "error"; message: string } | { kind: "ready"; status: TwoFactorStatus };

// TwoFactor lets users turn two-factor authentication (an authenticator app)
// on and off and make new recovery codes. onChange is called after the state
// changed, so a caller that waits for it can go on.
export function TwoFactor({ onChange }: { onChange?: () => void }) {
  const t = useT();
  const session = useSession();
  const expired = session?.expired;
  const [load, setLoad] = useState<Load>({ kind: "loading" });
  // Recovery codes just made: shown once, until the user says they are saved.
  const [codes, setCodes] = useState<string[] | null>(null);

  const refresh = useCallback(() => {
    fetchTwoFactor().then(
      (status) => setLoad({ kind: "ready", status }),
      (err: unknown) => {
        if (err instanceof ApiError && err.status === 401) return expired?.();
        setLoad({ kind: "error", message: errorMessage(err) });
      },
    );
  }, [expired]);

  useEffect(refresh, [refresh]);

  const changed = () => {
    refresh();
    onChange?.();
  };

  return (
    <Card as="section" variant="ruled" headingId="two-factor-heading" title={t("account.twoFactor.title")}>
      {load.kind === "loading" && <p>{t("account.loading")}</p>}
      {load.kind === "error" && <Notice kind="error">{t("account.twoFactor.loadError", { message: load.message })}</Notice>}
      {codes && (
        <RecoveryCodes
          codes={codes}
          onDone={() => {
            setCodes(null);
            onChange?.();
          }}
        />
      )}
      {load.kind === "ready" && !codes && load.status.enabled && (
        <Enabled
          status={load.status}
          onCodes={(c) => {
            setCodes(c);
            refresh();
          }}
          onDisabled={changed}
        />
      )}
      {load.kind === "ready" && !codes && !load.status.enabled && (
        <Disabled
          mandatory={load.status.mandatory}
          onEnabled={(c) => {
            setCodes(c);
            refresh();
          }}
        />
      )}
    </Card>
  );
}
