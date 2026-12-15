# The last data is kept across a page reload while the hub is down (#903)

- **Status:** decided
- **Issues:** #903, #692
- **Date:** 2026-12-15
- **Principles:** UX-2, SEC-6, SEC-12, ENG-6, ARCH-6, ARCH-9

A lost connection keeps what is on screen, marked as old (#692). A **reload while the hub is down** had nothing to show, because the data lived only in memory. The dashboard now keeps the **last good answer** of four reads in `sessionStorage` (`lastData.ts`): who is signed in (`GET /api/auth/me`), the nodes (`GET /api/agents`, both forms), the update status (`GET /api/updates`) and the plain first page of the recent activity (`GET /api/audit` without a filter).

- **Remembered where the read is made.** `fetchMe`, `fetchAgents`, `fetchUpdates` and `fetchAudit` in `api.ts` remember their own answer, so no page repeats the rule (ARCH-6).
- **Read only when a reading fails and there is nothing on screen to keep.** While the hub answers, its answer is what is shown. The readers that did this already (`AgentList`, the shell's `useAgentsPolling`, `LiveProvider`, `useUpdateStatus`, `useApiList` with a cache key) fall back to the copy instead of an error. A refusal of the hub (a 4xx answer) is never replaced by the copy; only an unreachable hub or a 5xx is.
- **Marked as old (UX-2).** While a copy is on screen the notice of the shell says the hub is not reachable and when the copy was read (`live.restored`, English and Italian). It goes when the stream to the hub is up again; the readers read again by themselves (`AuthGate` asks `me` every 5 seconds while it shows the copy, a list with a cache key reads again when the stream returns).
- **Never a secret (SEC-6, SEC-12).** The keys are a closed list; an API token's secret stays in component state only (#417). Nothing is stored in `localStorage`, so it does not outlive the tab.
- **Gone at sign-out, when the login ends, when the hub says nobody is signed in, and before another account signs in** (`forgetLast`).
- **Bounded (ENG-6).** An answer over 1 MiB, or a storage that refuses it, is not kept (the newcomer is refused; nothing is evicted); the page works the same without the copy.
- **ARCH-9.** These are copies of what the hub says, not settings; the hub stays the one place of every fact. Which *settings* may live in the browser is #1054.

What a copy can show is old: the status of a node is the one it had when read, and the permissions of the user are those of the last answer. The hub still refuses on its own whatever the screen draws (SEC-10). **Not verified in a browser against a stopped hub**; tests: `lastData.test.tsx`.
