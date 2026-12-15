# Automated apps and `appctl import`: one reader of a Compose file, not two (#820)

- **Status:** proposed (the question is the maintainer's; this is the recommendation)
- **Issues:** #820, #810, #811
- **Date:** 2026-12-15
- **Principles:** ARCH-6, ARCH-7, ECO-1, ECO-4, ECO-3, ENG-4

Two programs read a project's Compose file and map the same elements (images, ports, volumes, variables, secrets): the hub, for an automated app (`internal/apps/automated.go`, [#810](0810-automated-apps-read-hub-installed-as-custom-app.md)), and `appctl import` of Regulus-Apps (Stellatinus/Regulus-Apps#19, now built). They can disagree. ARCH-6 says one rule has one implementation, and a copy exists only with a test that fails when the two differ.

## Recommended

1. **The hub's reader is the source of the mapping.** Runtimes, formats and validators are in Regulus (ECO-1), and the hub's reader sits next to the validator that every app passes (ECO-4). The mapping table (`Regulus-Apps/docs/app-import.md`) becomes **a description of the reader's behaviour, generated from or tested against it**, not a second source (ARCH-7).
2. **`appctl` does not import Regulus as a Go package.** `internal/apps` cannot be imported from another module, and making it public would freeze an API for one consumer. It calls a **command of Regulus**, as Regulus-Apps#21 already decided for the validator (`regulus app check`, which plugins have in `regulus plugin check`): a read-only `regulus app map <compose file>` that takes bytes, **reads nothing from the network and runs nothing**, and prints the components, fields, notes, refusals and questions as JSON with stable codes. The hub's endpoint and `appctl import` both call the same function behind it (ARCH-6).
3. **Each side keeps what only it does.**

| Done by the hub's reader and also needed by the importer | Done by the importer and also needed by the hub |
|---|---|
| the merge with `.env.example` (values for variables, taken from the env example before the default) | resolve the image tag to the **digest of its index** (ECO-3; for the hub this is the follow-up of [#815](0815-automated-apps-release-image-by-digest-never-a-build.md)) |
| the rewrite of host paths to a directory inside the app (`./<name>`) and the removal of the runtime's socket mount | the **questions** a person must answer (what the table cannot decide) |
| the `${VAR}`, `${VAR:-default}` and `${VAR:?message}` fields | the **refusal of a key not in the table**: a question or a refusal with a code, never silently dropped |
| `build:` refused, `container_name`, `deploy`, `links` and networks left out, each with a note and a code | the report of which tag each digest came from and when it was read |

   The mapping (first column) moves into the shared reader; digests, questions and refusals (second column) are added to it as add-only output of the same command, so the hub can show them too, and an image the hub cannot resolve is shown as "not resolved" (UX-2).
4. **A test, until it is one reader.** While two implementations exist, a shared table of Compose fixtures with their expected mapping is run by **both** (Regulus tests and Regulus-Apps CI) and fails when they differ (ARCH-6, ENG-4). The fixtures live in Regulus; Regulus-Apps CI runs them through the built `regulus` binary.

## Not decided here

- Whether the command is `regulus app map` or a flag of another command; whether the digest resolution moves into Regulus too (it needs a registry reader on the hub for [#815](0815-automated-apps-release-image-by-digest-never-a-build.md) anyway, so one reader of registries is the same question again).
- The order of the work: the shared test first (cheap, catches drift now), the command after Regulus-Apps#21's `regulus app check` exists.

If the maintainer prefers a shared description both test against, with no new command, points 1 and 4 stand and point 2 is dropped. Follow-up issue: [#1184](https://github.com/Stellatinus/Regulus/issues/1184) (the shared fixtures and the `regulus app map` command).

Related: #810, #811, Stellatinus/Regulus-Apps#19, Stellatinus/Regulus-Apps#21.
