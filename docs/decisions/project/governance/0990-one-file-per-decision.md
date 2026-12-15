# One file per decision, by category and subcategory (#990)

- **Status:** decided
- **Issues:** #990, #980
- **Date:** 2026-12-14
- **Principles:** GOV-3, ARCH-7, ENG-7

`docs/decisions.md` had grown to 1,569 lines, and every pull request that recorded a decision appended to the same file, so parallel pull requests conflicted. The maintainer approved splitting it (#980, 2026-12-14), and asked for a hierarchy of categories and subcategories.

**What was done.**
- Every decision is a file in `docs/decisions/<category>/<subcategory>/`: 13 categories with 48 subcategories, and 214 files.
- The text was moved mechanically. The script that did it proved that every non-empty line of the old file is in exactly one new place, unchanged apart from link targets.
- Each file starts with Status, Issues, Date and Principles lines.
  - The Principles line is filled in by the streamlining issue of its category (#991 to #1003), together with what the principles now say once for many decisions (GOV-3).
  - A Date marked "first in git history" is when the text first appeared in the old file, not necessarily when the decision was made.
- "Verification status" was a log of runs, not a decision. It moved to the end of `docs/verified-systems.md` as "Verification log".
- "Open questions" stays in `docs/decisions.md`.

**Links keep working.**
- `docs/decisions.md` is now a fixed index: the categories, the open questions, and every old heading with the same text and a "Moved to" link. A link to an old anchor still lands on a heading that says where the section went.
- Links and citations by name in the documents, the code comments, AGENTS.md and the sibling repositories now point to the decision files themselves.
- The bodies of the open issues that cited a section are updated after this merges.

**No list to keep** (ARCH-7: the folders are the list). Neither the index nor a category README lists files, so adding a decision touches no shared file.
- A category's README lists its subcategories.
- A new subcategory adds one line there.

**Checked by CI.** `scripts/check-decisions.sh` runs in `make test`, in the docs job and in the scripts job, with its own tests in `scripts/test-check-decisions.sh`. It checks:
- the layout, the file names and the header lines;
- that every relative link in the repository's Markdown, including an `#anchor`, points to a file and heading that exist.

It is a POSIX shell and awk script, with no new dependency (ENG-7).

**Rejected.**
- *One flat folder:* the maintainer asked for categories.
- *Keeping the file and adding a table of contents:* conflicts stay.
- *Numbering decisions in a sequence of their own:* parallel pull requests would take the same number. The issue number is already unique, and the date names a decision with no issue.
