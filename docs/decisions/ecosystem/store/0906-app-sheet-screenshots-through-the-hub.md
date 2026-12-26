# The app sheet, and screenshots only through the hub (#906)

- **Status:** decided
- **Issues:** #906
- **Date:** 2026-12-26
- **Principles:** SEC-8, SEC-11, SEC-13, UX-2, ENG-6, ARCH-6, ECO-1, UPD-4

`GET /api/store/apps/{id}` gives one app with what the signed index carries from `catalog.yaml` ([app-sheet.md of Regulus-Apps](https://github.com/Stellatinus/Regulus-Apps/blob/main/docs/app-sheet.md)): `sheet`, `internet`, `access`, `requirements` and, per version, `instructions` and `companions`, with the names of the index.

- **The browser loads nothing from a third party** (SEC-13). A screenshot is fetched by the hub, at most 2 MiB, only from a public https address (`internal/publicnet`, shared with the reading of image registries, ARCH-6), checked against the SHA-256 of the signed index (SEC-8), accepted only as PNG, JPEG or WebP, and served from the hub's origin. This differs from app-sheet.md, which says the viewer's browser shows the addresses: the principle wins.
- **No checksum, no image** (UX-2). `appctl index` writes no `sha256` for a screenshot today, so every screenshot of the official index is listed with `available: false`, with its captions and the page that holds it. Showing them needs Regulus-Apps to write the checksum (the key `sha256` of a screenshot), which is not decided there.
- **Not passed on:** the logo (a third-party address, or a file of the package that the hub does not serve) and any link that is not https. The settings of a version are the subject of #907.
- **Bounds** (ENG-6): the first 6 screenshots, with `screenshots_total` and `screenshots_truncated` saying what is left out; 32 MiB of cached images, and over that a new image is served but not kept.

Not verified: a real signed index with a sheet, a download from a real upstream site. The store page itself is not built.
