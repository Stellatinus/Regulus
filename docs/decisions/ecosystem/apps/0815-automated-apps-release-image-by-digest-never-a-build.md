# Automated apps: the project's release image, pinned by digest; Regulus never builds (#815)

- **Status:** decided (reworked against the principles, 2026-12-15)
- **Issues:** #815, #810
- **Date:** 2026-12-15 (resolution implemented in #1183, 2026-12-16)
- **Principles:** ECO-3, ECO-4, SEC-8, ARCH-8, ARCH-3, UX-2, ENG-6
- **Replaces:** the decision of 2026-12-14 on #815, "use the release image if one exists, otherwise build locally"

The question of #815 was how an automated app ([#810](0810-automated-apps-read-hub-installed-as-custom-app.md)) is made runnable when the repository's Compose file only has `build:`: build from the GitHub source on the node, or take the project's release image. The first answer, "release image if there is one, otherwise build locally", could not be kept: **the second half contradicts ECO-3** (a workload never gets builds, and images are pinned by digest).

## Decided

- **An automated app uses the project's release image, resolved to a digest.** The image is a tag the project publishes in a registry (the one in its Compose file, or the one its release says); Regulus resolves the tag to the **digest of the image index** and installs that digest, never the tag (ECO-3, SEC-8: the exact bytes, against what was resolved and shown). The person sees the tag, the digest, the registry and when it was read, and confirms.
- **Regulus never builds.** `build:` stays refused for every app, hand-written or automated (ECO-3; `docs/apps.md`). No Dockerfile is run, no build tool is needed on a node, and the code of the project is not compiled on the person's machine from a source nobody reviewed. A "build" step with limits of its own is **not planned**: it would need a principle changed, which is the maintainer's decision (GOV-2), not a design choice here.
- **If the project publishes no image, the app is not automatable.** The builder shows the **image field the person must fill** (as it does today for a service that only has `build:`) and says **why**: *this project publishes no image, and Regulus does not build; give an image you trust, which will be pinned by its digest*. The **Hybrid mode** box V4 draws greyed stays inactive for that reason, and is only active where a release image was found. An image the person types is resolved to a digest the same way; a digest the person gives is checked as it is.
- **An automated app is never more permitted than a hand-written one (ECO-4).** It goes through the same validator as a custom app, with the same refusals (host paths, the runtime socket, host network, privileged mode, `container_name`, builds), and the digest rule applies to it as to every app.
- **Digest resolution is a hub function, done on request** (it reads a registry, so it is part of the analysis the administrator asks for), shows its answer as read, and says "not resolved" when the registry cannot be reached, never a made-up digest (UX-2).

## What this changes in the code and in the documents

Done in [#1183](https://github.com/Stellatinus/Regulus/issues/1183) (`internal/apps/registry.go`, `POST /api/apps/automated/analyze` and `POST /api/apps/automated/image`, the builder):

- **The reader asks the registry itself and computes the digest itself.** It takes the sha256 of the manifest bytes it received and, when the registry also sends `Docker-Content-Digest`, refuses an answer where the two differ (SEC-8: the digest is of the exact bytes read, never copied from a header or a guess). A digest the person gives is checked the same way: the registry must return those bytes.
- **Bounds (ENG-6):** 10 seconds a request, 45 seconds and 20 images an analysis (the rest are answered "too many images", not read), 4 MiB a manifest, 64 KiB a token, at most 3 redirects and only https.
- **Only public images, no credential.** A registry that asks for an account answers `auth_required`; credentials for private registries belong to #512, not here. The hub does not connect to loopback, private or link-local addresses, so an image typed by the person cannot make the hub read its own network (ARCH-3).
- **A failure is "not resolved" with a reason, never a digest (UX-2).** The image then stays as written in the builder so the administrator can see the reason and fix it, but **an automated app with an unresolved image (not pinned by digest) is refused** (`#1202`, `Automated` mode in `internal/apps/manifest.go`) rather than creating an empty or unpinned app; already-configured custom apps (`Custom` mode) keep the tag warning.
- **A service with only `build:`** gets the status `no_image`: the image field is required and empty, nothing is built, the builder says why, and the Hybrid box says it is not available for this project.

[`docs/apps.md`](../../../apps.md#automated-apps-810) is updated to say that builds are refused and why, and how the digest is resolved.

## Rejected

- Building from the repository's source on the node (the 2026-12-14 half): ECO-3, and it runs code nobody reviewed with the build tools and disk of the node.
- A build on the hub and a push to the node: the hub does not run third-party code either (ARCH-3), and the result would be an image nobody signed.
- Taking the tag as it is: a tag moves; a digest does not.

Related: #512 (where images come from, credentials, digests), #749, [#820](0820-automated-apps-and-appctl-import-one-reader-of-a-compose-file.md).
