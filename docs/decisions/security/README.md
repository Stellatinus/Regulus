# Security, identity and access

Authentication, API tokens, certificates, the web surface, the audit log, the agent port, the root helper.

Each subcategory is a folder with one file per decision. A decision here names the [principles](../../principles.md) it applies (GOV-3); the streamlining of this category against the principles is #998.

| Subcategory | What it holds |
|---|---|
| [agent-port](agent-port/) | What the agent port accepts. |
| [api-tokens](api-tokens/) | API tokens: storage, scope, rotation, the account page. |
| [audit](audit/) | The audit log: retention and search. |
| [authentication](authentication/) | Sign-in, step-up, passkeys, two-factor, accounts. |
| [pki](pki/) | The hub's certificate authority and its certificates. |
| [privileges](privileges/) | The one root helper that runs privileged actions on a node. |
| [web](web/) | The web surface: headers, proxies, listening addresses. |
