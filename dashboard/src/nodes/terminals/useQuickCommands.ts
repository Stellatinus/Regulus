import { useEffect, useState } from "react";
import { apiErrorText, fetchQuickCommands, type QuickCommand } from "../../api";
import { useT } from "../../i18n";

export const PHONE = "(max-width: 640px)";

// The quick commands of the signed-in user, loaded once for all the terminals.
export function useQuickCommands() {
  const [commands, setCommands] = useState<QuickCommand[]>([]);
  const [error, setError] = useState<string | null>(null);
  const t = useT();
  useEffect(() => {
    const controller = new AbortController();
    fetchQuickCommands(controller.signal).then(
      (list) => setCommands(list),
      (err: unknown) => {
        if (!controller.signal.aborted) setError(apiErrorText(t, err));
      },
    );
    return () => controller.abort();
    // the message language does not reload the list
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  return { commands, error, setCommands };
}
