import { Button } from "../components";

// PlusButton is the "+" at the right of a heading row: it opens the popup that
// adds a user or a role (#514). It has an accessible name and a tooltip, and
// says it opens a dialog.
export function PlusButton({ label, triggerRef, onOpen }: { label: string; triggerRef: React.RefObject<HTMLButtonElement | null>; onOpen: () => void }) {
  return (
    <Button ref={triggerRef} className="icon-btn plus-btn" aria-label={label} title={label} aria-haspopup="dialog" onClick={onOpen}>
      <span aria-hidden="true">+</span>
    </Button>
  );
}
