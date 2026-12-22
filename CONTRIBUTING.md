# Contributing to Regulus

Thanks for helping with Regulus. This guide covers how to set up, how we work and what a good pull request looks like.

## Setup

Requirements: Go 1.26+, Node.js 22+, `make`. For linting, `golangci-lint` v2.

```sh
git clone https://github.com/Stellatinus/Regulus.git
cd Regulus
make build        # builds the dashboard, then bin/regulus
make test         # go vet, go test -race, dashboard typecheck and tests
make lint         # golangci-lint and ESLint
make smoke        # starts bin/regulus and checks it end to end
make e2e          # hub and remote agent binaries end to end over mTLS
```

See [docs/development.md](docs/development.md) and [docs/configuration.md](docs/configuration.md) for development and configuration, [docs/architecture.md](docs/architecture.md) for the project layout, [docs/principles.md](docs/principles.md) for the binding principles every change must respect, and [docs/decisions.md](docs/decisions.md) for the reasons behind the main choices and the open questions. AI coding agents: see [AGENTS.md](AGENTS.md).

## How we work

- **One pull request per issue.** Pick an issue (or open one), say you are working on it, and reference it in the pull request with `Closes #N`.
- **Branches** are for development and for stable versions. A development branch is named after the work, for example `feat/hub-auth` or `fix/migration-rollback`, holds one issue and is merged into `main` by pull request. When a stable version is released (for example `1.0.0`), a branch for it is kept, named `release/1.0.0`, and development goes on in `main`; there is no stable release yet, so there is no release branch. Do not push to a release branch except as the maintainer says. The alphas and betas published so far will be deleted once a stable version exists, see [docs/releases.md](docs/releases.md).
- **Commits** follow [Conventional Commits](https://www.conventionalcommits.org/): `feat(hub): ...`, `fix(storage): ...`, `docs: ...`, `ci: ...`, `test: ...`.
- **Run `make lint test` before pushing.** CI runs the same checks and must be green to merge.
- **Dashboard components**: before writing markup or CSS, look in `dashboard/src/components/` ([README](dashboard/src/components/README.md), [design system](docs/design-system.md#components)). One component with variants, never a near copy: a variant that is missing goes into the existing component. A new component, or an existing one redrawn in another style, needs a strict need that the pull request states. `make lint` and `make test` refuse a page that writes a raw `<button>` or a hand-made card.
- **Protobuf**: after editing a `.proto` file run `make proto` and commit the generated code in `internal/gen`. CI fails if it is out of date, and `make proto-breaking` (also in CI) fails if a field was renumbered, retyped or removed compared with `main`. Read [docs/versioning.md](docs/versioning.md) first: an old agent must keep working with a new hub, and the update contract never changes meaning.
- **Language**: everything is in English: code, comments, commit messages, issues, pull requests and documents. The only bilingual part is the **GUI** (dashboard and console), which must support English and Italian in every version, alpha included. A pull request that adds or changes a user-facing string provides both the English and the Italian text, and the Italian text is not optional. **Dashboard:** texts live in catalogs, one file per area in `dashboard/src/i18n/messages/` (`<area>.en.ts` is the source: a key like `servers.addTitle` that starts with its area, never the English text, with `{name}` placeholders; `<area>.it.ts` is typed on the English keys, so a missing Italian text does not compile; a test also catches duplicate keys across areas, extra keys, empty texts and different placeholders). Areas: core, auth, servers, updates, users, account, plugins. In a component use `const t = useT()` and `t("nav.servers")`. The language is the saved choice (the switch in the header) or the browser's. Migration of the existing strings is in progress, one page group per pull request (#125): a string still written in a component is a known gap, not a pattern to copy; **new strings go in the catalogs**. A new permission, a new built-in role or a new audit event also needs its text in `users.en.ts` and `users.it.ts` (`users.perm.<id>`, `users.roleDesc.<name>`, `users.event.<event>`): the hub names them in English, and the dashboard shows the catalog text. **Console:** the texts are in `internal/console/strings.go`, one table per language (`en`, `it`); `UseLocale` picks the language from `LC_ALL`, `LC_MESSAGES` or `LANG` (the first one set; `it`, `it_IT.UTF-8`... is Italian). A test fails when a text is empty in either language or a `%s` differs. Health checks, durations, state words and setting descriptions are in the table too (English setting descriptions stay in `internal/config`, the source of `config list --json`). `--plain` and `--json` are never translated, and what `cmd/regulus` prints itself (usage, flag help, errors, notes on standard error) is CLI and stays in English (see `docs/decisions.md`).
- **Real-machine tests** use `scripts/realtest/collect.sh`: a read-only collector a tester fetches from `main` or from a tag, reads first, and runs with `sudo sh`. It prints a short summary, writes the full report to `/tmp/regulus-realtest-<host>-<time>.txt`, and the `[Test]` issue asks the tester to attach that file or read it out. It changes nothing, and it never prints passwords, tokens or keys. Its test is `sh scripts/test-realtest.sh`, part of `make test`.
- **`[Test]` issues** are checks that need a real machine (a VM with systemd, a second server, a hard power-off, a browser) and cannot run in CI or in a cloud session. Title: `[Test] …`, label `test`. The body says what is needed, the steps, what to expect and what to report back, so that the maintainer can run all of them in one sitting; a pull request that adds behaviour only a real machine can confirm opens one and does not call that part verified (see #81). A check of a whole operating system (standard, advanced and complete lists, one issue per system, architecture and level, milestone M7, on stable major releases only) follows [Verified systems](docs/verified-systems.md). Audit findings have the title `[Audit] …` and the label `audit`.
- **Every issue has one effort label**: `effort: low` (about 20 fit in one batch), `effort: medium` (about 5), `effort: high` (done alone) or `effort: testing` (every `[Test]` issue). It is required when the issue is opened, in all four repositories; the issue forms ask for it and a workflow turns the answer into the label (an issue without one gets a comment asking for it, and is not complete) (see [the decision](docs/decisions/project/governance/2026-12-16-effort-label-required.md)).
- **Existing installations**: an update from the dashboard replaces only the executable, so an installation of the previous version does not have a new unit, directory, setting or file. A pull request that adds one makes `internal/hostsync` (`regulus host-sync`) bring it, and tests that path; see [docs/updates.md](docs/updates.md#bringing-an-installation-up-to-date).
- **Principles**: [docs/principles.md](docs/principles.md) binds the four Regulus repositories. A change must not contradict it; if it cannot be done otherwise, ask the maintainer. To propose adding, rewording, removing, or excepting a principle (or promoting a settled choice from `docs/decisions/` under `GOV-3`), open an issue using the **Principles change** form (`.github/ISSUE_TEMPLATE/principles-change.yml`, label `principles-change`) naming the principle ID, the proposed wording, the rationale, and the affected decisions. A pull request that edits `docs/principles.md`, `.github/CODEOWNERS`, or the Principles guard requires manual review and the `principles-approved` label, which only the maintainer may apply (`GOV-2`, checked by the CI job "Principles guard").
- **Decisions**: a pull request that makes or changes a design decision adds or updates its file in [docs/decisions/](docs/decisions/README.md) (one file per decision, by category and subcategory) and names the principles it applies. `scripts/check-decisions.sh` checks the files and the links of the documents.
- Keep changes focused. Unrelated clean-ups belong in their own pull request.

## Pull request checklist

- [ ] The change is covered by tests, or you explain why it is not.
- [ ] `make lint test` passes locally.
- [ ] Documentation is updated (README, comments, this guide) when behavior changes. If you change what a package does, its package comment (`doc.go` or the file with `// Package ...`) still matches.
- [ ] A pull request that changes how the dashboard looks attaches the report of `make visual-compare REV=main` (`visual-compare-artifacts/report.md`, with the diffs of what differs), and explains each difference ([Visual comparison](docs/development.md#visual-comparison-before-and-after-847)).
- [ ] Every new or changed user-facing GUI string has both an English and an Italian text.
- [ ] The description says what changed and why, and how you tested it.

## Reporting security problems

Do not open a public issue. See [SECURITY.md](SECURITY.md).

## License

By contributing you agree that your contributions are licensed under the [Apache License 2.0](LICENSE).
