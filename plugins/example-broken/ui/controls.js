// The page of the broken example (components.ui.module). It only says how to
// break the plugin: a plugin's page cannot call its own program yet, so the
// mode is a file in the plugin's data directory, written by
// scripts/example-broken.sh. It has no import and no network access.
const modes = [
  ["ok", "healthy (the default)"],
  ["unhealthy", "answers Health as not serving, until the mode is ok again"],
  ["slow-health", "does not answer Health in time"],
  ["exit-now", "exits right away when it starts"],
  ["crash-after:5", "crashes five seconds after it starts"],
  ["crash-loop", "crashes half a second after every start"],
  ["hang-start", "never serves the socket, so it never becomes ready"],
];
const lines = ["Broken example (test only)", "", "Set the mode with: scripts/example-broken.sh <mode>", ""];
for (const [mode, what] of modes) lines.push(mode + " - " + what);
document.body.style.cssText = "font: 13px monospace; white-space: pre; padding: 12px";
document.body.textContent = lines.join("\n");
