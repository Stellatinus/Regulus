import type { plugins } from "./plugins.en";

// Italian draft, to be read by the maintainer.
export const pluginsIt: Record<keyof typeof plugins, string> = {
  "plugins.title": "Plugin",
  "plugins.loading": "Caricamento…",
  "plugins.loadError": "Impossibile caricare i plugin: {message}",

  "plugins.hub.off": "I plugin sono disattivati: imposta plugins_dir nella configurazione e riavvia Regulus.",
  "plugins.hub.problem": "Nessun plugin è in esecuzione: {problem}",
  "plugins.hub.none": "Nessun plugin installato.",
  "plugins.hub.openStore": "Apri il Regulus Store",


  "plugins.column.server": "Server",
  "plugins.column.plugin": "Plugin",
  "plugins.column.version": "Versione",
  "plugins.column.state": "Stato",
  "plugins.column.restarts": "Riavvii",
  "plugins.column.lastError": "Ultimo errore",
  "plugins.column.actions": "Azioni",
  "plugins.remove.refusal": "Se l'hub rifiuta (per esempio perché un altro plugin ha bisogno di questo), il motivo viene mostrato e non viene rimosso nulla.",
  "plugins.remove.dialogLabel": "Rimuovi {name} da questo hub",
  "plugins.column.since": "Da",
  "plugins.column.memory": "Memoria",
  "plugins.memory.noProcess": "nessun processo proprio",
  "plugins.memory.unknown": "non nota",

  "plugins.state.starting": "in avvio",
  "plugins.state.running": "in esecuzione",
  "plugins.state.restarting": "in riavvio",
  "plugins.state.failed": "fallito",
  "plugins.state.incompatible": "incompatibile",
  "plugins.state.stopped": "fermato",
  "plugins.state.loaded": "installato",
  "plugins.state.invalid": "non valido",
  "plugins.state.unmet": "requisiti mancanti",

  "plugins.ownWords": "Non tradotto: sono le parole del plugin o del suo ambiente di esecuzione.",
  "plugins.state.failedHint": "Si è fermato troppe volte e non viene riavviato finché Regulus non si riavvia.",
  "plugins.state.incompatibleHint": "Non funziona con questa versione di Regulus e non viene mai avviato.",
  "plugins.state.invalidHint": "Questa directory non è un plugin utilizzabile e non viene mai avviata: correggila o rimuovila, poi riavvia Regulus.",
  "plugins.state.unmetHint": "Richiede una capacità che nessun plugin installato fornisce, quindi non viene avviato.",
  "plugins.error.pure_hub_plugin_not_allowed": "Questo plugin non è consentito o non è approvato su un pure hub.",
  "plugins.error.role_has_workloads": "Impossibile rendere puro questo hub finché esistono carichi.",
};
