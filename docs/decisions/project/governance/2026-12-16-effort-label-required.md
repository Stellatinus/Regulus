# Every issue has an effort label (2026-12-16)

- **Status:** decided
- **Issues:** none (the maintainer's request, 2026-12-16)
- **Date:** 2026-12-16
- **Principles:** GOV-1, GOV-3, ENG-1

Nine open issues (#1200 to #1208) had no effort label, so the batches of work could not be planned from the labels alone. From now on **every issue carries exactly one** of `effort: low`, `effort: medium`, `effort: high` or `effort: testing`, set when it is created. The meaning of each is in [Issues that were already done are closed together](2026-12-15-close-issues-already-done.md): about 20 `low` issues fit in one batch, about 5 `medium`, a `high` is done alone, and a `[Test]` issue is `testing`.

- **Where the rule lives:** `AGENTS.md` (for agents, including the issues opened under "Reporting back"), `CONTRIBUTING.md` (for everyone) and the issue forms in `.github/ISSUE_TEMPLATE/`, which have a required *Effort* field. It applies to the four repositories; the workflow below is in this one, and the others follow it in their own pull requests.
- **The label comes from the form (the maintainer agreed, 2026-12-16):** a GitHub issue form cannot set a label from a field, so `.github/workflows/effort-label.yml` runs `scripts/effort-label.sh` when an issue is opened, reopened or loses a label. It adds `effort: <answer>` from the form; a `[Test]` issue or one with the label `test` gets `effort: testing`; an issue that already has an effort label is left alone; any other issue (a blank one, or one opened through the API) gets one comment asking for the label. The script takes the title and body from environment variables only, never from the command line, and the workflow has only `issues: write`. `scripts/test-effort-label.sh` (part of `make test`) tests it.
- **Not in `docs/principles.md`:** the file changes only with the maintainer's approval in an issue (GOV-2). This is a working rule inside the principles (GOV-3), so it is a decision. If the maintainer wants it promoted to a principle, that is their change.
- **Limit:** the workflow does not fail an issue without a label and does not guess an effort: it asks. An agent that opens an issue sets the label itself, as `AGENTS.md` says.
