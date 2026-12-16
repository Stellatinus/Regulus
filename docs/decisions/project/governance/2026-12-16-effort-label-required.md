# Every issue has an effort label (2026-12-16)

- **Status:** decided
- **Issues:** none (the maintainer's request, 2026-12-16)
- **Date:** 2026-12-16
- **Principles:** GOV-1, GOV-3, ENG-1

Nine open issues (#1200 to #1208) had no effort label, so the batches of work could not be planned from the labels alone. From now on **every issue carries exactly one** of `effort: low`, `effort: medium`, `effort: high` or `effort: testing`, set when it is created. The meaning of each is in [Issues that were already done are closed together](2026-12-15-close-issues-already-done.md): about 20 `low` issues fit in one batch, about 5 `medium`, a `high` is done alone, and a `[Test]` issue is `testing`.

- **Where the rule lives:** `AGENTS.md` (for agents, including the issues opened under "Reporting back"), `CONTRIBUTING.md` (for everyone) and the issue forms in `.github/ISSUE_TEMPLATE/`, which have a required *Effort* field. It applies to the four repositories.
- **Not in `docs/principles.md`:** the file changes only with the maintainer's approval in an issue (GOV-2). This is a working rule inside the principles (GOV-3), so it is a decision. If the maintainer wants it promoted to a principle, that is their change.
- **Limit:** a GitHub issue form cannot set a label from a field, so the form asks for the value and the label is set from the answer. Nothing in CI enforces it yet; an automatic check (a workflow that adds the label from the form, or fails an issue without one) is a possible follow-up.
