# Release notes stay in English, and the Updates page says so (#626)

- **Status:** decided
- **Issues:** #626
- **Date:** 2026-12-15
- **Principles:** UX-1, UX-2

## What was decided

Release notes are written and pushed in English only. The Updates page shows the
text of the newest release as it is, and under it a plain line says that the
release notes are written in English. The page does that in English and in
Italian, as every other text of the interface.

Rejected: a second notes file per language in the release (for example
`notes.it.md`), signed in `latest.json` and chosen by the language of the
person. It costs a translation at every release, nobody checks the meaning of
what a release publishes, and it adds a signed file to the frozen release
layout for a text that is not part of the product (`docs/versioning.md`,
UPD-3). Also rejected: leaving the English text with no word about it, which
makes a person think the interface is broken instead of telling them the truth
(UX-2).

## Why this is inside the principles

UX-1 makes the interface bilingual, English and Italian: this decision keeps
that, and the line that explains the language is in both catalogs. The release
notes are content published per release, like a document, and documents are in
English. Saying so on the page is what UX-2 asks: the interface shows what it
really has and never pretends.

If a translated changelog is wanted later, it is a new decision that replaces
this one; this file then changes its status.
