import { useState } from "react";
import type { UpdateStatus } from "../api";

// useVersionActions is the state of the confirm step of the hub's own update:
// whether the person is being asked, and their yes to an update that moves to a
// less stable level (#487). Applying clears both, as cancelling does.
export function useVersionActions(low: UpdateStatus["lower_level"], onApply: (confirmLowerLevel: boolean) => Promise<void>) {
  const [confirming, setConfirming] = useState(false);
  const [lowerOk, setLowerOk] = useState(false);
  return {
    confirming,
    lowerOk,
    setLowerOk,
    ask: () => setConfirming(true),
    apply: () => {
      setConfirming(false);
      const confirmed = low !== undefined && lowerOk;
      setLowerOk(false);
      void onApply(confirmed);
    },
    cancel: () => {
      setConfirming(false);
      setLowerOk(false);
    },
  };
}
