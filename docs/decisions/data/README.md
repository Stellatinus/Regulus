# Hub data and storage

The hub's database (SQLite, PostgreSQL), backups, the stored metrics history.

Each subcategory is a folder with one file per decision. A decision here names the [principles](../../principles.md) it applies (GOV-3); the streamlining of this category against the principles is #995.

| Subcategory | What it holds |
|---|---|
| [backup](backup/) | Exporting, encrypting, scheduling and restoring backups. |
| [database](database/) | SQLite and PostgreSQL: choice, installer, moving between them, writers. |
| [metrics-history](metrics-history/) | How the metrics history is stored, pruned and read. |
