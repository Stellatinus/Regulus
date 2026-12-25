# Apps: answers stored by setting id, and install profiles (#907)

- **Status:** partly done
- **Issues:** #907
- **Date:** 2026-12-25
- **Principles:** SEC-1, SEC-6, NODE-6, UPD-4, UPD-5, ENG-6

The format of a profile and of the settings is defined by Regulus-Apps (`docs/quick-deploy.md`, `docs/app-settings.md`); Regulus reads the fields under the names the signed index uses (`quick_deploy`, `required_inputs`, `tested`, `tested_on`).

- **Answers are stored by setting id** in the replicated table `app_install_answers` (one row per node and app), so they survive a failover (NODE-6).
- **A secret's value is never stored there**, only its id (SEC-6). An id the version's settings do not describe, or a value they refuse, stores nothing (SEC-1).
- **A profile holds only portable answers:** never a secret, a path or a host port, nor an id the settings do not describe. Paths are inside the container, but are left out anyway: the cautious choice until the settings form exists (#746).
- **Applying a profile only makes a plan:** ignored ids, answers to ask again, missing answers, secrets to type and changed defaults. Installing it stays an install, with its permission and confirmation.

**Built:** the index fields, the answer store, export and apply as functions. **Not built:** reading `settings` from the index, saving answers from the install lifecycle, the API, quick install, deleting the answers when an app is removed with its data, and the screens. Nothing here can be used from the dashboard yet, so there is no line for it in the verification lists.
