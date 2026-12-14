# Tech stack: Go and React

- **Status:** decided
- **Issues:** none named in the heading (see the text)
- **Date:** 2026-11-28 (first in git history)
- **Principles:** ARCH-1, ARCH-5, ECO-2, ARCH-8, ENG-2
- **Moved from:** `docs/decisions.md`, "Tech stack: Go and React" (#990)

Hub and agent are written in **Go**, the dashboard in **React with TypeScript**. The alternatives considered were: hub in C# with the agent in Go, everything in C#, Rust, and Node.js.

Go was chosen because:

- the agent must stay light even on a small VPS (512 MB of RAM);
- it builds a **single executable with no runtime** to install, so one package serves both roles (ARCH-1);
- the agent opens an **outbound** connection to the hub (ARCH-5), and Go's gRPC support handles that well;
- plugins run as **separate processes speaking gRPC** (ECO-2), so they are not tied to Go: a plugin can be written in C# or any other language with gRPC.

Any memory or size figures quoted while choosing were orders of magnitude, not measurements (ENG-2).
