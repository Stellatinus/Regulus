# Capabilities between plugins

A plugin can offer a **capability** to other plugins and use the capabilities of others. The manifest says it with `provides` and `needs` ([Manifest](manifest.md#kind-audience-and-capabilities)); the store checks them before installing, updating, removing and starting a plugin ([Store](store.md#requirements)).

```yaml
# the plugin that sends mail
provides:
  - mail.send@1
# the plugin that wants to send alerts by mail
needs:
  - capability: mail.send@1
  - capability: sms.send@1
    optional: true          # works without it, with less
```

## The rules

- A capability is a **name and a major version**: `mail.send@1`. Names are lower-case and dotted (`a.b.c`), the major starts at 1. The same name with another major is another capability: `mail.send@1` and `mail.send@2` do not satisfy each other.
- The name says **what** the capability does, never which plugin provides it. A plugin needs *sending mail*, not *the SMTP plugin*: another plugin may send mail another way.
- The major changes only when the contract of the capability changes (what is sent, what it answers). A new or better implementation keeps the major.
- A plugin may not need what it provides itself: that is refused, because nothing would satisfy it.
- `needs` is checked and nothing more: how one plugin calls what another provides is the host side of plugins, which is not designed yet ([Plugins](README.md), open question 1, #261). Until then a plugin with an unmet, non-optional need is not started and is shown as `unmet`, with the capability.

## The names registered here

The names of the platform's own plugins are registered in this page, so that two plugins do not invent two names for the same thing. A plugin of another repository adds its names here by a pull request to this page, with one line: the name, the major, what it does and what it needs to hear back.

| Capability | What it does | Since |
|---|---|---|
| `mail.send@1` | Sends one message (subject, text or HTML body, recipients) and reports whether it was accepted. | 2026-12-10, first name of the page (#464) |
| `sms.send@1` | Sends one short message to a telephone number; it may report nothing back. | 2026-12-10, first name of the page (#464) |
| `hello.greet@1` | Does nothing: the capability of the test plugin `hello-world`, which exists so the store can be tried end to end before a real plugin depends on another ([Store](store.md#the-layout-of-regulus-plugins)). | 2026-12-10 |

`hello-guest` needs `hello.greet@1` and is the test of the requirement path; both fixtures are deleted once the first real plugin is released.

The manifest is validated (`regulus plugin check`, the store's helper), and since #518 the store refuses an install or update whose needs are not met, a removal or change that would leave another plugin without a capability, and a cycle; the supervisor does not start a plugin with an unmet need. This page feeds those checks.
