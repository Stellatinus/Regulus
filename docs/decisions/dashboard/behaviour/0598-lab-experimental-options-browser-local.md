# Lab: experimental options are browser-local (#598)

- **Status:** decided
- **Issues:** #598
- **Date:** 2026-12-01 (first in git history)
- **Principles:** to be filled in by #1002
- **Moved from:** `docs/decisions.md`, "Lab: experimental options are browser-local (#598)" (#990)

*Settings → Lab* holds options that can change or go away. The first is the minimum time of the welcome animation (0 to 10 seconds; 0 is off). It is stored in this browser (`regulus.lab.welcomeMinSeconds`) like the features (#474), because a setting of the hub needs the hub to store it; the page says so. A person who asked for reduced motion gets no stretch (`welcomeMinMs()` is 0). The animation is design #597 and does not exist: until then the value is saved and nothing reads it. Lab is a **personal** category, so a viewer sees it too.
