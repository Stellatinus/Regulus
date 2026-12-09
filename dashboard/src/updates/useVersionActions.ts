import { useState } from "react";

// useVersionActions is the state of the confirmation of the hub's own update:
// whether its dialog is open (#693). Confirming closes it and starts the
// update; the yes to a move to a less stable level (#487) is asked inside the
// dialog and given to onApply.
export function useVersionActions(onApply: (confirmLowerLevel: boolean) => Promise<void>) {
  const [confirming, setConfirming] = useState(false);
  return {
    confirming,
    ask: () => setConfirming(true),
    apply: (lowerOk: boolean) => {
      setConfirming(false);
      void onApply(lowerOk);
    },
    cancel: () => setConfirming(false),
  };
}
