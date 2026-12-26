// Texts of the plugins view (GET /api/plugins, #262). Keys start with
// "plugins.". Add the Italian text in plugins.it.ts.
export const plugins = {
  "plugins.title": "Plugins",
  "plugins.loading": "Loading…",
  "plugins.loadError": "Could not load the plugins: {message}",

  "plugins.hub.off": "Plugins are off: set plugins_dir in the configuration and restart Regulus.",
  "plugins.hub.problem": "No plugin runs: {problem}",
  "plugins.hub.none": "No plugin is installed yet.",
  "plugins.hub.openStore": "Open the Regulus Store",


  "plugins.column.server": "Server",
  "plugins.column.plugin": "Plugin",
  "plugins.column.version": "Version",
  "plugins.column.state": "State",
  "plugins.column.restarts": "Restarts",
  "plugins.column.lastError": "Last error",
  "plugins.column.actions": "Actions",
  "plugins.remove.refusal": "If the hub refuses (for example because another plugin needs this one), the reason is shown and nothing is removed.",
  "plugins.remove.dialogLabel": "Remove {name} from this hub",
  "plugins.column.since": "Since",
  "plugins.column.memory": "Memory",
  "plugins.memory.noProcess": "no process of its own",
  "plugins.memory.unknown": "not known",

  "plugins.state.starting": "starting",
  "plugins.state.running": "running",
  "plugins.state.restarting": "restarting",
  "plugins.state.failed": "failed",
  "plugins.state.incompatible": "incompatible",
  "plugins.state.stopped": "stopped",
  "plugins.state.loaded": "installed",
  "plugins.state.invalid": "invalid",
  "plugins.state.unmet": "unmet",

  "plugins.ownWords": "Not translated: these are the words of the plugin or of the plugin runtime.",
  "plugins.state.failedHint": "It stopped too often and is not started again until Regulus restarts.",
  "plugins.state.incompatibleHint": "It does not work with this version of Regulus and is never started.",
  "plugins.state.invalidHint": "This directory is not a usable plugin and is never started: fix or remove it, then restart Regulus.",
  "plugins.state.unmetHint": "It needs a capability that no installed plugin provides, so it is not started.",
  "plugins.error.pure_hub_plugin_not_allowed": "This plugin is not allowed or not approved on a pure hub.",
  "plugins.error.role_has_workloads": "Cannot switch this hub to pure while workloads exist.",
} as const;
