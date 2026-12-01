# The test plugin that breaks on purpose (#627)

`plugins/example-broken` is a **fixture of the platform**, in the family of `example-hello`. Its only purpose is to be broken, so the **Health warning**, the supervisor's **restarts** and the **Repair** action can be tried on demand instead of by breaking a real plugin by hand as root.

## Rules

- **Never in the store.** Its manifest has `test_only: true` and its name says *(test only)* (the manifest check refuses a `test_only` plugin that does not). The store's root helper **refuses** a package whose manifest is `test_only` (`test_only`, `422`), so even a signed index that listed it could not install it, and the index builder of regulus-plugins must refuse it too (a rule to add there: Stellatinus/Regulus-Plugins). It is installed from a directory on a development hub, like Hello World.
- It is a test fixture of this repository: its tests are `plugins/example-broken/main_test.go` and the `test_only` cases of `internal/plugin` and `internal/store`.

## Using it

```sh
go build -o plugins/example-broken/bin/example-broken ./plugins/example-broken
cp -r plugins/example-broken /path/to/hub-plugins-dir/      # on a development hub, as root
scripts/example-broken.sh unhealthy                          # in the plugin's data directory
```

The mode is a file, `mode`, in the plugin's data directory (`<hub data dir>/plugins-data/example-broken`, which `scripts/example-broken.sh` finds from `REGULUS_DATA_DIR`), read at start and at every Health call, so it can change while the plugin runs. Without the file, `EXAMPLE_BROKEN_MODE` is the mode, else `ok`.

| Mode | What it does | What you should see |
|---|---|---|
| `ok` | healthy | *running* |
| `unhealthy` | Health answers not serving, until the mode is `ok` again | the Health warning, then restarts |
| `slow-health` | Health does not answer in time | the same, from a timeout |
| `exit-now` | exits at once when it starts | *restarting*, then *failed* with the reason |
| `crash-after:<s>` | crashes `<s>` seconds after it starts | a restart each time |
| `crash-loop` | crashes half a second after every start | *failed* after too many restarts |
| `hang-start` | never serves its socket | a start that times out |

It also asks for a permission it is never given (`example-broken.root`), and its manifest can be spoiled by hand (an invalid version, a missing program) to try the half-installed states that **Repair** handles. The buttons of the issue are not buttons: a plugin's page cannot call its own program yet, so its page (`ui/controls.js`) lists the modes and the command that sets one.

## What is not done

The steps of #327 and #583 that break a plugin as root can use this fixture; they have not been rewritten here. The check that the plugins *index builder* refuses a `test_only` manifest belongs to regulus-plugins. **Not run on a real hub.**
