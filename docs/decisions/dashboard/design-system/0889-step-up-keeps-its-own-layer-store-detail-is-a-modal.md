# The step-up keeps its own layer; the Store detail is a `Modal` (#889)

- **Status:** proposed
- **Issues:** #889, #425, #852
- **Date:** 2026-12-15
- **Principles:** UX-4, UX-6, SEC-4

The component migration of #848 to #858 left one point "to confirm" (#889). What the code does today, written down so the maintainer can confirm or change it:

- **The step-up dialog (`StepUp.tsx`) is not moved onto `Dialog`.** It is the password prompt that opens *over everything*, also over another open `Modal` (a confirmation, the Store detail), because any request can be refused with `reauth_required` while a window is open (#425). It therefore draws itself in a `Layer` of its own, which stacks above the others and makes them inert. `Dialog` is built on `Modal` with a fixed layer; the step-up keeps its own so that it is always the top one. It still uses the shared `Field`, `Input`, `Select`, `Button`, `Hint` and `Notice`, so what is left outside the dialog set is only the shell of the window (SEC-4: the proof of the password must never be hidden behind another window).
- **The Store detail is a `Modal`**, moved there in #852 because its tests passed unchanged ([0848](0848-web-ui-one-set-form-badge-table-tab.md)): the focus trap, Escape, a click outside and the inert page behind it are the ones of every other window (UX-6).

If the maintainer wants the step-up on `Dialog`, `Dialog` needs a `zIndex`/layer that is always above (it already has `zIndex`); `StepUp` today is a native `<dialog>` opened with `showModal` inside a `Layer`; the rest of the move is mechanical. Nothing else of #889 depends on this.
