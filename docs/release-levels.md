# What the version numbers and levels mean

A Regulus version has two parts that say different things: the **number** (`1.4.2`) says how much changed, and the **level** (alpha, beta, stable) says how well tested it is. This page is the maintainer's definition (2026-12-02); the dashboard links to it from the warning about a less stable level. The mechanics of channels and updates are in [Updates](updates.md) and [Releases](releases.md).

## Levels: how well tested

| Level | Version looks like | What was tested | Who should use it |
|---|---|---|---|
| **alpha** | `0.5.0-alpha.1` | Basic tests in a local environment: the code builds and the checks pass. | Nobody who needs a working system. It can break and may need a rollback. |
| **beta** | `0.5.0-beta.1` (or `-rc.1`) | An alpha with the fixes that make it stable enough to be tested properly, on real machines. | People who help test. |
| **stable** | `0.5.0` (no suffix) | A beta after its fixes and optimizations were made. | Everyone. |

Stable is the level with no suffix. Moving to a less stable level (stable to beta, beta to alpha) is never done by itself and asks first: see "Moving to a less stable level asks first" in [Updates](updates.md).

## Numbers: how much changed

| Part | Example | Meaning |
|---|---|---|
| **Major** (first) | `0.x.y` to `1.0.0` | A set of agreed changes that become the base from then on. Everyone is advised to move: new features, the apps and the plugin store may need the new major, and what it adds becomes required. |
| **Minor** (second) | `0.1.0` to `0.2.0` | One or a group of substantial, stable new features that most people can do without: a new interface, a theme, support for a new kind of application (for example Kubernetes). When a feature becomes the foundation that plugins depend on, it belongs in a major instead. |
| **Tiny** (third) | `0.1.0` to `0.1.1` | Quality of life and small fixes: spacing, a graphical bug that did not make the system unstable, a shorter path to something that took many clicks, one more export format for the account activity. Nothing a person depends on is added. |

A change may start at any of the three; something very small goes in a tiny.

## Not decided yet

- The address of a page for Regulus on GitHub Pages: until it exists, the dashboard links to this file.
- A plugin or app that needs a minimum Regulus version: the store must check it (see the issue about it).
