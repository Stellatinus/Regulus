# Notes for AI coding agents

## Principles come first

[docs/principles.md](docs/principles.md) is the binding handbook of the whole Regulus ecosystem: this repository, Regulus-Apps, Regulus-Automations and Regulus-Plugins. Read it before anything else, then the files below.

- **Nothing may contradict it**: no decision, design, issue, pull request or line of code, in any of the four repositories. Check your work against it before you push, and cite the principles you apply by id (for example `SEC-4`) in the decision and the pull request.
- **If a task cannot be done without contradicting a principle, stop and ask the maintainer.** Do not work around it, do not pick the least bad option, do not add a local exception. The principles guide how a feature is built, not whether it exists: when an existing feature contradicts one, the fix is to rewrite how it works (#980).
- **Never edit `docs/principles.md`** (to add, remove, reword or except a principle) unless the maintainer explicitly approved that exact change in an issue. A pull request that touches it, `.github/CODEOWNERS` or the guard's files needs the label `principles-approved`, which only the maintainer puts on; the CI check "Principles guard" fails without it.
- Decisions record the choices made inside the principles. A choice that would need a new or different principle is a question for the maintainer, not a decision.

## Everything else

Everything an agent needs to work on Regulus is in this repository. Read these before starting:

- [docs/principles.md](docs/principles.md): the binding principles (above).
- [README.md](README.md): what Regulus is. The [documentation index](docs/README.md) lists every other page (installation, configuration, updates, console, authentication, remote agents, API, dashboard).
- [CONTRIBUTING.md](CONTRIBUTING.md): setup, commands, branches, commits, language.
- [docs/architecture.md](docs/architecture.md): how hub, agents, trust, data and updates fit together, with diagrams.
- [docs/glossary.md](docs/glossary.md): what each term means today; add new terms here.
- [docs/hub-redundancy.md](docs/hub-redundancy.md): the guide to the result of epic #103; a design issue of #103 is not complete until its section is here.
- [docs/versioning.md](docs/versioning.md): the contracts between versions (agent protocol, the frozen update contract, helper files); read it before touching `proto/`.
- [docs/decisions.md](docs/decisions.md): why things are the way they are and what is still open. Each decision is a file in [docs/decisions/](docs/decisions/README.md), by category and subcategory; what has not been verified on a real machine is in [docs/verified-systems.md](docs/verified-systems.md#verification-log).
- [docs/plugins/](docs/plugins/README.md): the plugin system (milestone M6): manifest, runtime, writing a plugin, and what is still design only.

If you learn something that matters for future work and it is not written in one of these files, add it to the right one in the same pull request. Do not rely on context outside the repository.

## How to work

- **One pull request per issue**, referenced with `Closes #N`. Follow CONTRIBUTING.md for branches, Conventional Commits and language (English only for code, comments, commits, issues, pull requests and documents; only the GUI is bilingual, English and Italian).
- **Branches are for development and for stable versions** (the maintainer's decision, 2026-11-25). Work happens on one branch per issue and goes into `main` by pull request (the branch a cloud session is given counts as that). When a stable version such as `1.0.0` is released, a branch for it is kept (`release/1.0.0`) and development goes on in `main`; no stable release exists yet. Do not create other long-lived branches, and do not push to, rewrite or delete a release branch. The alphas and betas published so far are removed by the maintainer once a stable version exists (`docs/releases.md`, [`docs/decisions/project/releases/2026-11-28-releases-channels.md`](docs/decisions/project/releases/2026-11-28-releases-channels.md), "Releases and channels"); never delete a release or a tag yourself.
- **Components first (dashboard).** Everything the interface repeats is a component in `dashboard/src/components/`, and so is each single piece of a screen. Before writing markup, look there and use what exists. A thing that repeats is **one component with variants** (a `Button` with `variant`, never `Button1`, `Button2`, `Button3` or thirty near copies), so the interface stays coherent and the number of components stays small. A component **adds** to the set: do not rewrite, in another look or another style, something that already exists unless there is a strict need, and say what the need is in the pull request. When a variant is missing, add it to the existing component. This applies to every pull request and to every subagent you brief: put this rule in the brief. See [docs/design-system.md](docs/design-system.md), "Components".
- **Checks:** run `make lint test` (and `make proto-check` after touching `proto/`) before pushing. CI runs on every pull request and must be green; do not add `[skip ci]` to commits.
- **Package comments:** every package under `internal/` and `cmd/` has a comment that says what it does and what it does not. `golangci-lint` fails when one is missing; keeping it true when you change the package is your job (CI cannot check that).
- **An installation of the previous version does not have what you add.** An update from the dashboard replaces only the executable; units, directories, settings, users and files are put on the machine by the package or by `install.sh`, which an updated installation never runs again. So whenever a change adds something outside the executable, assume the installation you are updating does not have it, and make the update bring it: add it to `internal/hostsync` (`regulus host-sync`, which runs as root after every update), keep it idempotent, never override what an administrator set, and test the path from an installation without it. Say in the pull request how an existing installation gets the thing (`docs/updates.md`, "Bringing an installation up to date"). A feature that works only on a fresh install is not finished.
- **An old agent must still work.** The hub and the agents of other releases talk to each other: a field or command you add to `proto/` is add-only and an agent or hub that lacks it must keep working. What an older agent does not send is shown as "not reported" (never as ok), and a command is only offered to an agent that reported the field. Example: the units check of an agent (`Heartbeat.units`, #643).
- **Features go into the verification lists.** [docs/verified-systems.md](docs/verified-systems.md) holds the lists (standard, advanced, complete) that every test of a system follows; they are verified on stable major releases only (`1.0.0`, `2.0.0`, never a minor). Whenever a pull request adds or changes a feature that a person can use or that depends on the system under it, add a line for it in the same pull request, or say in the pull request why none is needed: in **Standard** if it is a minimum requirement, in **Advanced** if it is an advanced function, and always in **Complete**. Also add it to the open M7 `[Test]` issues, which are copies. A test on a machine follows the page, not an older issue; if a line is missing, fix the page first.
- **Decisions:** when a pull request makes or changes a design decision, add or update its file in `docs/decisions/<category>/<subcategory>/` in the same pull request ([how](docs/decisions/README.md)); it names the principles it applies. Do not add decisions to `docs/decisions.md`, which is only the index. If code and a document disagree, say so and fix the one that is wrong, or open an issue if it needs a decision.
- **Every issue has an effort label.** Whoever opens an issue (a person or an agent) gives it exactly one of `effort: low`, `effort: medium`, `effort: high` or `effort: testing` when it is created; an issue without one is not complete. `low`: about 20 fit in one batch; `medium`: about 5; `high`: done alone; `testing`: every `[Test]` issue, because how long it takes depends on what the test finds. If you cannot judge it, pick the closest and say why in the issue; the maintainer can change it. When you open issues in the four repositories (including the gap issues of "Reporting back"), set the label in the same call that creates the issue. See [the decision](docs/decisions/project/governance/2026-12-16-effort-label-required.md).
- **New areas start with a design issue.** For a feature that is not yet designed (for example inventory or AI Support), write the design in an issue first (labels `design` and `decision-needed`) and wait for agreement before writing code. Put `decision-needed` on any issue that needs a maintainer decision to proceed.
- **`[Test]` issues:** when a change needs a check on a real machine, open an issue titled `[Test] …` (label `test`) that says what is needed, the steps, the expected result and what to report back (see CONTRIBUTING.md), and say in the pull request that this part is not verified.
- **Do not overstate verification.** Say what was tested and how. Parts listed in #81 have not run on a real system yet; do not describe them as verified.

## Reporting back

At the end of a piece of work, report:

1. a **completeness score from 0 to 100** for the area you worked on, with the list of what is missing to reach 100;
2. an **issue for each gap** you found (in English, with a "Done when" line), unless one already exists;
3. the **milestone** you chose for each new issue and why (see the table in [the roadmap](docs/decisions/project/releases/2026-11-28-roadmap-phases-milestones.md)).
