# The standard way for the hub and apps to talk, and the automatic ntfy setup (#731)

- **Status:** decided; only the hub side of the app API and the token store are built (#1103, [below](#built-in-the-app-api-1103))
- **Issues:** #731, #289, #717, #729, #746, #727, #1047
- **Date:** 2026-12-15 (the maintainer approved the proposal on 2026-12-14)
- **Principles:** ARCH-3, ARCH-4, ARCH-5, ARCH-7, ARCH-9, SEC-1, SEC-3, SEC-5, SEC-6, SEC-7, SEC-10, ECO-1, ECO-3, ECO-4, ECO-5, NODE-6, NODE-8, UPD-2, UX-2, ENG-6

The maintainer asked for **one standard, permanent way** for the hub to talk to apps, in both directions, and dropped the first-phase rule "an app stays isolated from the hub" ([the direction of 2026-12-04](../directions/2026-12-04-direction-apps-across-nodes-proposed-not-designed.md)). On 2026-12-14 he approved the proposal of #731 and answered its three open questions. This file records the design; the implementation issues are listed at the end.

## What was decided by the maintainer

1. **The credential of an app is a random per-app token, stored hashed** (not a client certificate). It is made by the hub at install, shown to the app once, revocable.
2. **An app that does not know Regulus** (a plain ntfy container) is integrated by **a manifest description plus a read-only inspection through the root helper**. No sidecar, no labels as the only source.
3. **The access token of the automatic ntfy setup is created by the hub**, through the ntfy API in a controlled step; the administrator does not paste it.
4. The rest of the proposal (points 1 to 5 of the issue) is approved as written.

## The design

**Two directions, one standard.**

- **App to hub: the app API.** A small, versioned HTTPS API of the hub: *health* (the app says it is up, or what is wrong), *log lines*, *notifications* (the publishing door of #729 and the notification call of #717 are **this operation**: one door, not three) and *events*. It is the same shape the host side of plugins needs (#261). The app holds one token that names exactly one app on one node. It can call only these operations, and only for itself; it can read nothing of the hub and can never create or manage a credential (SEC-5). A notification goes only to the channels an administrator allowed for that app (ECO-4). Every operation has a size and a rate limit and an over-limit call is refused (ENG-6). The token is made by the hub, **sent to the app as a read-only file in its own directory** (never an environment variable in the definition, never on a command line, never in a log: SEC-6), stored in the hub as a **hash**, compared in constant time, and replaced when the app is reinstalled or restored. The app also receives the hub's CA certificate as a file and trusts the hub only by that pin (SEC-3).
- **Hub to app: the declared address.** The manifest declares, on the container network, a **health address** and a **settings address** (and nothing else). The hub calls them with a **second secret that only the hub holds** (kept sealed with `secret.key`, because it must be sent), so an app cannot pretend to be the hub; the app checks it. The hub pushes the configuration edited on its own screen, asks for health, and applies updates; **the lifecycle** (start, stop, restart, recreate, remove, move, restore) is never an HTTP call to the app: it is the closed list of the root helper (ARCH-3, ARCH-4). There is no free command and no shell, ever.
- **Nodes dial out (ARCH-5).** The hub never opens a connection to a managed node. For an app on another node the hub's calls travel as a command over the agent's own outbound connection and the **agent** makes the local call; the app's calls to the hub are outbound HTTPS from the node. The decision opens **no inbound port** on a managed node. The exact relay (an agent-side local endpoint on the container network, or the app dialing the hub directly) is the first question of the implementation issue of the app API and must not break this rule. For an app on the hub's own node both calls are local.
- **Survives a move and a redundant hub.** The token's hash, the hub-to-app secret and the app's settings are rows of the shared database and replicate (NODE-6); the file the app holds moves with the app's volume definition. An app calls the **group's name** of the hub (the address of the dashboard), not one hub, so the redundant hub answers after a failover. The redundant hub is read-only before it is active and answers nothing to the app API; an app retries with a back-off and **never stops working because the hub is away** (NODE-8).
- **An older agent keeps working (UPD-2).** The relay is a new command and new fields in the agent protocol, add-only; an agent that lacks them reports nothing, the app is shown with its health "not reported", and the hub never sends the command to it (UX-2).

**The Docker socket stays closed (ECO-3, ARCH-3).** The hub, the agent and every app never get the runtime socket. What the hub needs to *know* about containers (name, image, published ports, labels, state) is the **read-only `list` and `inspect` operations of the closed list of the root helper** that [#289](../managers/0289-managers-containers.md) already names; nothing is added to what an app may ask for. An app that needs more (host network, devices) asks in its manifest and the administrator approves, as before. If the maintainer ever wants the hub to read the socket itself, that is a decision to write here, not a shortcut.

**An app that does not know Regulus.** A container Regulus did not create is **shown and not managed** (ECO-5). It becomes *integrated* only when a **manifest description** matches it: a description of the app (what it is, where its health and settings are, the label or the published port that carries its address) held in the index of Regulus-Apps and validated by the one validator in Regulus (ECO-1, ARCH-6). The match is by image reference; the inspection says which container it is. Without a description the container is listed with its facts and offers at most a basic start and stop.

**Settings from the manifest.** A schema in the app manifest (types, defaults, which values are secrets, validation, and which changes need a recreate) draws the app's settings page; the shape of the schema is the work of #746 and Regulus-Apps#17 and the screen is #897. The **hub stores the values** (ARCH-9) and **pushes** them to the app through the settings address; for an app with no settings address the values go into the recreated definition through the helper. The administrator **suggests default values at install**. A secret is stored sealed, shown as "set", replaced and never shown back (SEC-6). A change is audited by field name, never by value (SEC-12) and asks the step-up like install does (SEC-4).

**The automatic ntfy setup (#727).** The administrator chooses *Automatic* in the add-channel form and: (1) the hub lists the containers that **match the ntfy description** (the helper's read-only `list`, no socket); (2) the administrator picks one, gives the channel a name and a language; (3) the hub derives the address from the published port or the label the description names, and **requires https** (an http address only after the typed `http` acceptance already built, never a default and never one click: SEC-7); (4) the hub makes the private topic as for a custom channel; (5) in a **controlled step, after the step-up**, the administrator types the ntfy user name and password **once**; the hub calls the ntfy API to make an access token for that user, **keeps only the token, sealed**, and discards the password at once (SEC-6). A server with no access control needs no token. How exactly ntfy answers (the token call, the limits of a user) is checked against the ntfy version the Store lists in a `[Test]` issue: it is not verified here. **Where it lives:** [#1047](https://github.com/Stellatinus/Regulus/issues/1047) moves the ntfy channel out of the core into a `notify.channel` plugin (ECO-8); the app API, the inspection and the descriptions are core and come first, and the automatic form belongs to whichever side holds the ntfy channel when it is built.

## Built in the app API (#1103)

Choices made while building the hub side, inside SEC-1, SEC-3, SEC-5, SEC-6, ARCH-5, NODE-6, ENG-6, UX-2 and UPD-2. What a reader of the API needs is in [Apps](../../../apps.md#the-app-api-of-the-hub-1103).

- **The relay question is settled for the hub:** a remote node's call goes through the agent's own connection (`RelayAppCall`), and the hub accepts only a token whose node is the calling agent's. An agent cannot speak for another node's app.
- **Plain HTTP from another machine is refused** (SEC-7). The relay is exempt: it arrives over mTLS. There is no setting that accepts plain HTTP.
- **A revoked node's tokens are deleted** with the revocation and with the forget, and `Verify` also refuses a token whose node is revoked.
- **Health, log lines and events are memory only**, bounded in count and bytes. They are not replicated: they are what an app says now, not something a person keeps. Storing them is a change of this choice.
- **Notifications answer 503** until something delivers them; the channels an administrator allows for an app (ECO-4) are not built.
- **Not built:** issuing the token at install and writing the files, the agent-side client and its local endpoint, delivery and channel permissions, `host-sync`, replacing the token on reinstall or restore, revoking it on app removal, and any screen.

## What this changes in #289

[#289](../managers/0289-managers-containers.md) says the agent never gets the socket and an app can never ask for it, privileged or the host network. **That stays.** What is reworded is the first-phase note that apps stay isolated from the hub: it is replaced by the standard above, in [Managers, backends and apps](../../../managers-and-apps.md#containers-289) and in [Apps](../../../apps.md#how-the-hub-and-an-app-talk-731). The rule was not dropped silently: the old direction is kept in its own file and says what replaced it.

## Rejected

- A client certificate per app: more to issue, renew and move than a token, for a credential that only reaches one small API (the maintainer chose the token).
- The hub reading the Docker socket (#289, ECO-3).
- A sidecar in every app, or labels as the only description: a plain container would never be integrated.
- The hub connecting to a node or to an app on another node (ARCH-5).
- Pasting an access token into the ntfy form: it would be typed again for every channel and kept in the clipboard.

## Implementation issues

The app API and the token (the relay for a remote node, the hub address an app calls, the add-only protocol fields and the host-sync that brings the files to an existing installation); the manifest settings schema and the push of the configuration (with #746); health and logs of an app; the manifest description of an app that does not know Regulus (with Regulus-Apps); the automatic ntfy setup (after #1047); a `[Test]` of the app API on two nodes and across a failover. They are opened in the pull request that records this decision.
