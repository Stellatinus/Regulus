# The live indicator while the hub restarts (#435)

- **Status:** decided
- **Issues:** #435
- **Date:** 2026-11-28 (first in git history)
- **Principles:** UX-2, ENG-2, UX-1
- **Moved from:** `docs/decisions.md`, "The live indicator while the hub restarts (#435)" (#990)

The dashboard's live indicator says **Online** (English and Italian). While the stream is connecting or reconnecting it uses the warning colour, because a hub restart is a normal event; it turns to the error colour ("Hub unreachable, retrying…") only after the stream has been down for **60 seconds** (`LONG_OUTAGE_MS` in `dashboard/src/chrome/MeshPill.tsx`). The 60 seconds are a first choice, not a measured one (ENG-2): the front-end redesign (#432) may change it. Not checked in a real browser after a real hub restart (#309).
