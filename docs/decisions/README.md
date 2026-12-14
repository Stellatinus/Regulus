# Decisions

One file per decision, in a category and a subcategory: `docs/decisions/<category>/<subcategory>/<file>.md`. Two pull requests that add different decisions add different files, so they do not conflict. There is no list of files to keep up to date: the folders are the list. [`../decisions.md`](../decisions.md) is the entry point; it holds the open questions and says where each section of the old single file went.

## When to write a decision

When a pull request makes or changes a design choice that the code alone does not explain (AGENTS.md). A decision is a choice made **inside** the [principles](../principles.md) (GOV-3). A choice that would need a new or different principle is a question for the maintainer, not a decision (GOV-2).

## Where it goes

Pick the category and subcategory that fit (the table in [`../decisions.md`](../decisions.md#categories)). If none fits, add a subcategory folder and its line in the category's `README.md`; a new category needs its line in `../decisions.md` too.

The file is named after the issue it decides, zero-padded to four digits, then a short slug: `0451-system-packages-apt.md`. A decision with no issue is named after its date: `2026-12-14-short-slug.md`.

## What it says

```markdown
# Title of the decision (#NNN)

- **Status:** decided | partly done | proposed | direction | open | partly superseded | status report
- **Issues:** #NNN
- **Date:** YYYY-MM-DD
- **Principles:** SEC-4, UPD-2

What was decided, why, and what was rejected.
```

When a later decision changes an earlier one, edit the earlier file: change its status and link the new one. Do not delete a decision; a superseded one says what replaced it.

`scripts/check-decisions.sh` (run by `make test` and CI) checks that every file has this header and that every relative link in `docs/` points to a file and a heading that exist.
