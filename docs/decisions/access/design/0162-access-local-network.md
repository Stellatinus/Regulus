# Regulus Access: the local network at home (#162)

- **Status:** decided
- **Issues:** #162, #152
- **Date:** 2026-12-14
- **Principles:** SEC-3, SEC-10, UPD-2, UPD-4
- **Reworked:** 2026-12-15 (#1022): the word "trusted network" is gone; the feature is the **home networks** hint
- **Recorded from:** the maintainer's decision in a comment on #162 (2026-12-14), "approved with modifications". Nothing is implemented.

- **The saved local address is tried first**, with a timeout of 1 to 2 seconds. No mDNS discovery.
- **Only on the home networks the person named** is the local address tried. A *home network* is a Wi-Fi network (its name, kept on the phone) that the person marked as "where I use this at home". The mark is **a reachability hint and nothing else (SEC-3: there are no trusted networks)**: it only decides **which address is tried first**; it never decides what is checked. At home and away the phone does the same checks: the pinned CA fingerprint on every path, mutual TLS with the device certificate, the same permissions, and the same step-up (the same security rules apply at home and away, [#153](0153-access-scope-permissions.md)). The name of a Wi-Fi network is not proof of anything, so a network that borrows the name of the home one only makes the phone try the local address first; that attempt fails the pin check or the 1 to 2 second timeout, and the phone goes on to the next address of the list.
- **Words, so it cannot be read as trust.** The setting, the screen, the stored key, any API field and the documents say **home networks** (it. *reti di casa*), never "trusted", "safe" or "known good". The text in the app says what the setting does and no more: *Try my local address first when I am on one of these Wi-Fi networks. It does not lower any check.* A wrong or missing entry costs at most 1 to 2 seconds before the next address.
- **What it must never do.** It never skips or shortens a check, never lowers a step-up, never grants a permission, never changes which hub or CA is accepted, and never turns on discovery (SEC-3; no mDNS in this version). A hub or phone that does not know the setting works the same without it: it is kept only on the phone, and the hub's signed address list ([#155](0155-access-reachability.md)) is not changed by it (UPD-2, UPD-4).
- **Existing installations (UPD-1).** Nothing is added outside the executable and nothing on a node or hub changes: the setting lives on the phone, and the app is not built yet. There is nothing for `host-sync` to bring. When the app exists, its first release has the setting under this name, and a `[Test]` issue (phone on a home Wi-Fi, on another Wi-Fi with the same name, on mobile data) checks that the local address is tried first only on the named networks and that a wrong address falls back to the next one without any check being skipped.
- The CA fingerprint is checked on every path ([direction](../direction/0152-regulus-access-direction-not-final-epic.md)).
