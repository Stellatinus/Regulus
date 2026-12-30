import type { updates } from "./updates.en";

export const updatesIt: Record<keyof typeof updates, string> = {
  "updates.loading": "Caricamento…",
  "updates.unknown": "sconosciuta",

  "updates.channel.stable": "stabile",
  "updates.channel.beta": "beta",
  "updates.channel.alpha": "alpha",

  "updates.version.title": "Regulus Mesh su questo hub",
  "updates.version.desc": "Versione installata, controllo rilasci e azioni di aggiornamento per questo hub.",
  "updates.version.runs": "Questo hub esegue",
  "updates.version.platform": "({platform}).",
  "updates.version.devBuild":
    "Questa è una build di sviluppo. Non si confronta con le release, quindi non le viene mai offerto un aggiornamento.",
  "updates.version.checksOffBefore":
    "I controlli degli aggiornamenti sono disattivati nella configurazione (",
  "updates.version.checksOffAfter":
    "), quindi l'hub non contatta nessun server.",
  "updates.version.availableLabel": "Aggiornamento disponibile",
  "updates.version.availableVersion": "Versione {version}",
  "updates.version.isAvailable": "è disponibile.",
  "updates.version.releasePage": "Pagina della release",
  "updates.version.notesEnglish": "Le note di rilascio sono scritte in inglese.",
  "updates.version.upToDate":
    "Regulus è aggiornato: la release {channel} più recente è la {version}.",
  "updates.version.noRelease":
    "Il server delle release non elenca nessuna release {channel}.",
  "updates.version.checked": "Controllato {ago}.",
  "updates.version.notChecked": "Non ancora controllato.",
  "updates.version.checkFailed": "L'ultimo controllo non è riuscito: {error}",
  "updates.version.stale":
    "Questo hub non riesce a cercare nuove release dal {when}. Potrebbe non sapere di un aggiornamento, anche di sicurezza. Controlla che possa raggiungere api.github.com.",
  "updates.version.staleNever":
    "Questo hub non è mai riuscito a cercare nuove release. Potrebbe non sapere di un aggiornamento, anche di sicurezza. Controlla che possa raggiungere api.github.com.",
  // #263: l'indice firmato delle release (latest.json).
  "updates.index.expired":
    "L'elenco firmato delle release che questo hub ha verificato per ultimo è scaduto il {detail}. Il server delle release potrebbe nascondere una release più recente, anche una correzione di sicurezza. Riprova più tardi e guarda la pagina delle release del progetto.",
  "updates.index.replayed":
    "Il server delle release ha offerto un elenco firmato delle release del {detail}, più vecchio di uno che questo hub aveva già verificato. Qualcuno potrebbe ripetere risposte vecchie: l'hub potrebbe non sapere di una release più recente.",
  "updates.index.hidden":
    "L'elenco firmato delle release indica la versione {detail}, ma il server delle release non la elenca. Un mirror o un proxy potrebbe nasconderla: l'hub potrebbe non sapere di una release più recente.",
  "updates.index.missing":
    "Il server delle release non offre più l'elenco firmato che questo hub aveva verificato. Potrebbe nascondere una release più recente, anche una correzione di sicurezza.",
  "updates.index.invalid":
    "Non è stato possibile verificare l'elenco firmato delle release: {detail}. L'hub potrebbe non sapere di una release più recente.",

  "updates.version.lastSuccess": "Ultimo controllo riuscito: {ago}.",

  "updates.staged.label": "Aggiornamento scaricato",
  "updates.staged.version": "La versione",
  "updates.staged.downloaded": "è stata scaricata ({size}, {archive}).",
  "updates.staged.signature":
    "La sua firma è stata verificata: è stata creata dal workflow di release di questo progetto per questa versione e il file corrisponde.",
  "updates.staged.checksum":
    "Il suo SHA-256 corrisponde all'elenco dei checksum della release.",
  "updates.staged.itIs": "Risulta",
  "updates.staged.notInstalled": "non installata",
  "updates.staged.applyOn": ".",
  "updates.staged.applyOff":
    ": questo hub non è configurato per installare da solo gli aggiornamenti (updates.apply e l'unità regulus-update.path dell'installer).",
  "updates.postgres.note":
    "Questo hub usa PostgreSQL. Se un aggiornamento fallisce e Regulus rimette la versione precedente, rimette solo il programma, non il database: l'helper di aggiornamento non può copiare un server di database. Se la nuova versione ha modificato il database, la versione precedente può rifiutarsi di partire finché non ripristini un backup. Imposta una passphrase dei backup in Impostazioni → Backup: l'hub conserva allora un backup prima di ogni aggiornamento, che puoi ripristinare da lì. Senza, fai un backup (pg_dump) prima di aggiornare.",
  "updates.staged.checksumNote":
    "L'elenco dei checksum arriva dallo stesso posto del file: individua un download danneggiato ma non dimostra chi lo ha pubblicato.",

  "updates.downloading": "Download in corso…",
  "updates.applying.head": "Installazione in corso: {what}…",
  "updates.applying.theUpdate": "aggiornamento",
  "updates.applying.rest":
    "L'hub si riavvia tra un momento e questa pagina può smettere di rispondere per un po'; ricontrolla da sola. Se la nuova versione non si avvia correttamente, viene rimessa la precedente.",
  "updates.stalled":
    "Nessuno ha preso in carico la richiesta da alcuni minuti. L'unità che installa gli aggiornamenti probabilmente non è in esecuzione:",
  "updates.noStatusSocket":
    "Questo hub non ha il socket di stato locale, quindi `regulus status` non mostra dati in tempo reale, e un aggiornamento da una release che non scrive ancora running.json (precedente alla correzione di #312) viene annullato su di esso. Gli aggiornamenti da questa versione in poi funzionano. Motivo:",
  "updates.trustFallback":
    "L'hub non è riuscito a scaricare la radice di fiducia Sigstore aggiornata, quindi controlla le release con quella inclusa in questa versione, che non conosce le chiavi di firma revocate da Sigstore dopo la sua creazione. Riprova da solo. Motivo:",
  "updates.last.applied": "Aggiornato alla {version} {ago}.",
  "updates.last.appliedFrom": "Aggiornato alla {version} dalla {from} {ago}.",
  "updates.last.rolledBack":
    "La versione {version} non si è avviata correttamente, quindi è stata rimessa la versione precedente.",
  "updates.last.notInstalled": "La versione {version} non è stata installata.",
  "updates.last.policyRefused":
    "La versione {version} non è stata installata: la politica di aggiornamento di questo server non la ammette. Non è fallito nulla e non è stato cambiato nulla.",
  "updates.policy.refusal":
    "La politica di aggiornamento di questo server non ammette la versione {version}, quindi non viene scaricata e Installa è disattivato. La politica è il file /etc/regulus/update-policy.yaml sul server; non è un problema della release.",
  "updates.blocked.dataDir":
    "Installa è disattivato: la directory dati di questo hub non è quella predefinita e l'installatore di questo server non la controlla ancora, quindi una richiesta da qui resterebbe senza risposta. Esegui una volta sul server questo comando (fa seguire a data_dir le unit dell'installatore; non reinstalla altro), poi ricarica la pagina:",
  "updates.blocked.dataDirUnsafe":
    "Installa è disattivato: la directory dati di questo hub ha caratteri che le unit dell'installatore non possono contenere. Usa per data_dir un percorso assoluto di lettere, cifre e . _ - / , poi esegui sudo regulus host-sync sul server.",
  "updates.policy.change":
    "Per ammetterla, cambia quel file sul server (solo root può), poi controlla di nuovo.",
  "updates.downloadFailed": "Il download non è riuscito: {error}",

  "updates.action.checkNow": "Controlla ora",
  "updates.action.checking": "Controllo in corso…",
  "updates.action.download": "Scarica {version}",
  "updates.action.install": "Installa {version}",
  "updates.action.cancel": "Annulla",
  "updates.action.save": "Salva",
  "updates.action.stop": "Ferma",
  "updates.confirm.title": "Installa {version}",
  "updates.confirm.confirm": "Conferma",
  "updates.confirm.text":
    "L'hub viene verificato e sostituito dalla versione {version} e si riavvia: la dashboard e gli agent si riconnettono da soli. Se la nuova versione non si avvia, viene rimessa la precedente (rollback).",

  "updates.settings.title": "Impostazioni",
  "updates.settings.when": "Quando esce una nuova versione",
  "updates.mode.manual": "Avvisami soltanto",
  "updates.mode.download": "Scaricala e verificala, poi aspetta me",
  "updates.mode.automatic":
    "Scaricala e installala da sola, dentro una finestra di manutenzione",
  "updates.settings.applyOff":
    "L'installazione non è configurata su questo hub (updates.apply e l'unità regulus-update.path, che l'installer abilita).",
  "updates.settings.windowStarts": "Inizio della finestra",
  "updates.settings.windowEnds": "Fine della finestra",
  "updates.settings.windowZone": "Fuso orario della finestra",
  "updates.settings.windowZoneHub": "Ora locale dell'hub",
  "updates.settings.windowNote":
    "La finestra è letta nel fuso orario scelto per lei. L'hub si riavvia durante l'aggiornamento e una versione di cui è stato fatto il rollback non viene riprovata da sola.",
  "updates.settings.windowInYourZone": "Nel tuo fuso orario ({zone}): {start}–{end}.",
  "updates.settings.channel": "Canale",
  "updates.settings.channelStable": "Stabile",
  "updates.settings.channelBeta": "Beta (release e beta)",
  "updates.settings.channelAlpha": "Alpha (ogni release, alpha comprese)",

  "updates.rollout.behindLabel": "Server indietro",
  "updates.alert.title": "Unità non aggiornate da un aggiornamento",
  "updates.alert.units": "Su {server} queste unità non sono quelle di questa versione: {units}",
  "updates.alert.run": "Esegui su quella macchina:",
  "updates.alert.copy": "Copia il comando",
  "updates.alert.dismiss": "Ignora",
  "updates.alert.hub": "l’hub",
  "updates.alert.history": "Avvisi chiusi ({count})",
  "updates.alert.dismissed": "Lo hai ignorato.",
  "updates.alert.recovered": "L’hub l’ha chiuso: le unità corrispondono di nuovo.",
  "updates.alert.replaced": "L’hub l’ha chiuso: un avviso più recente lo ha sostituito.",
  "updates.alert.closed": "L’hub l’ha chiuso.",
  "updates.host.label": "Unit da aggiornare",
  "updates.host.itemsIntro":
    "Questa versione ha bisogno di quanto segue su questo server e non c'è. Ripara lo crea da qui; ciò che esiste non viene modificato.",
  "updates.host.kind.unit": "Unit",
  "updates.host.kind.directory": "Cartella",
  "updates.host.kind.setting": "Impostazione",
  "updates.host.status.missing": "mancante",
  "updates.host.status.unsafe":
    "non usabile in una unit: usa un percorso assoluto di lettere, cifre e . _ - /",
  "updates.host.dataDirSync": "esegui il comando qui sotto sul server",
  "updates.host.status.wrong": "non leggibile dall'hub",
  "updates.host.repair": "Ripara",
  "updates.host.repairOne": "Ripara {name}",
  "updates.host.repairAll": "Ripara tutto",
  "updates.host.repairNote":
    "La riparazione la fa l'helper degli aggiornamenti di questo server, che gira come root. Una unit disattivata di proposito resta com'è.",
  "updates.host.notFixable": "serve l'installer (sotto)",
  "updates.host.repairing": "Riparazione in corso… l'helper ci sta lavorando.",
  "updates.host.repaired": "La riparazione è terminata.",
  "updates.host.repairFailed":
    "La riparazione non ha funzionato: {error}. Usa invece uno dei comandi qui sotto.",
  "updates.host.backupFirst":
    "Prima di lanciare un comando a mano, fai un backup.",
  "updates.host.backupLink": "Come fare il backup",
  "updates.host.intro":
    "Un aggiornamento dalla dashboard sostituisce solo il programma, quindi una release che cambia o aggiunge una unit di systemd non la mette da sola su questo server.",
  "updates.host.differ":
    "Queste unit sono diverse da quelle che questa versione distribuisce: {units}.",
  "updates.host.missing": "Queste unit non sono installate: {units}.",
  "updates.host.fix":
    "Se non le hai modificate tu, aggiornale una volta da un terminale su questo server:",
  "updates.host.syncFix":
    "Per installare solo le unit mancanti (nient'altro viene reinstallato), lancia su questo server:",
  "updates.host.status.inactive": "installata ma non attiva",
  "updates.host.status.differs": "diversa da quella di questa versione",
  "updates.units.label": "Unità Regulus di {name}",
  "updates.units.title": "Unità Regulus su questo server",
  "updates.units.pill.notReported": "non comunicate",
  "updates.units.pill.unmanaged": "non controllate",
  "updates.units.pill.ok": "tutte a posto",
  "updates.units.pill.one": "1 unità da sistemare",
  "updates.units.pill.many": "{count} unità da sistemare",
  "updates.units.desc.notReported":
    "Questo agente non comunica le sue unità: è più vecchio del controllo. Aggiornalo e le comunicherà. Fino ad allora nulla qui dice che le unità siano a posto.",
  "updates.units.desc.unmanaged":
    "Questo server non installa gli aggiornamenti dell'agente tramite systemd, quindi non c'è un elenco di unità con cui confrontarle.",
  "updates.units.desc.ok":
    "Ogni unità che Regulus si aspetta su questo server è installata e attiva.",
  "updates.units.desc.problems":
    "Un aggiornamento dalla dashboard sostituisce solo il programma, quindi un'unità mancante, non attiva o diversa resta così finché non viene sistemata. Ognuna è elencata con ciò a cui serve e il comando che la sistema.",
  "updates.units.item": "{name}: {status}",
  "updates.units.needed": "Serve a: {feature}.",
  "updates.units.feature.service": "l'agente stesso",
  "updates.units.feature.updates": "aggiornare questo server dalla dashboard",
  "updates.units.feature.packages": "pacchetti di sistema (apt)",
  "updates.units.feature.power": "riavviare e spegnere dalla dashboard",
  "updates.units.feature.apps": "Docker e le app",
  "updates.units.fix.hostSync":
    "Esegui su questo server per installarla (nulla di ciò che esiste viene modificato):",
  "updates.units.fix.inactive": "Esegui su questo server per avviarla:",
  "updates.units.fix.reinstall":
    "Esegui una volta su questo server, con le opzioni che mostra Server, Aggiungi un server (il server mantiene certificato e dati):",
  "updates.units.repair": "Ripara",
  "updates.units.repairOne": "Ripara {name}",
  "updates.units.repairAll": "Ripara tutto",
  "updates.units.requested":
    "La riparazione è stata consegnata a questo server. Il risultato compare qui dopo il prossimo rapporto.",
  "updates.units.repairing":
    "Riparazione in corso… l'helper di aggiornamento di questo server ci sta lavorando.",
  "updates.units.repaired": "La riparazione è conclusa.",
  "updates.units.repairFailed":
    "La riparazione non è riuscita: {error}. Usa invece i comandi qui sopra.",
  "updates.units.repairNote":
    "La riparazione la fa l'helper di aggiornamento di questo server, che gira come root. Un'unità non abilitata di proposito resta com'è.",
  "updates.lower.label": "Livello meno stabile",
  "updates.lower.warning":
    "Stai usando {fromLevel} {fromVersion} e questo installa {toLevel} {toVersion}, un livello meno stabile.",
  "updates.lower.meaning":
    "Una release {toLevel} è meno collaudata di una {fromLevel} e potrebbe richiedere un ripristino.",
  "updates.lower.back":
    "Per risalire in seguito, imposta qui sotto il canale su {fromLevel} e aggiorna quando esiste una release {fromLevel} più recente. Nulla ti riporta su da solo.",
  "updates.lower.automatic":
    "La modalità automatica non installa mai da sola un aggiornamento come questo: lo segnala soltanto, e un amministratore lo conferma qui.",
  "updates.lower.confirm":
    "Ho capito che questo porta l'hub a {toLevel}, un livello meno stabile",
  "updates.lower.serversOne":
    "Un server usa un livello più stabile rispetto ad {toLevel} ({versions}). È sconsigliabile aggiornarlo a una versione meno stabile.",
  "updates.lower.serversMany":
    "{count} dei server usano un livello più stabile rispetto ad {toLevel} ({versions}). È sconsigliabile aggiornarli a una versione meno stabile.",
  "updates.lower.serversMeaning":
    "Una release {toLevel} è meno collaudata e potrebbe richiedere un ripristino. È possibile aggiornare forzando il passaggio a una release meno stabile.",
  "updates.lower.serversConfirm": "Forza il passaggio a una release meno stabile",
  "updates.lower.levelsLink": "Cosa significano i livelli",
  "updates.rollout.waitingOne":
    "1 server esegue una versione più vecchia e non si è ancora riconnesso. Si potrà aggiornare appena si connette.",
  "updates.rollout.waitingMany":
    "{count} server eseguono una versione più vecchia e non si sono ancora riconnessi. Si potranno aggiornare appena si connettono.",
  "updates.rollout.waitingLabel": "Server indietro non connessi",
  "updates.rollout.unreported": "Non ancora noto, il server non ha riportato la sua versione: {names}.",
  "updates.rollout.runs": "{name} esegue la {version}",
  "updates.rollout.atATime": "Alla volta",
  "updates.rollout.all": "Tutti",
  "updates.rollout.confirmTitle": "Aggiorna i server alla {target}",
  "updates.rollout.confirmOne":
    "Questo server scarica la {target} dall'hub e la installa, poi si riconnette. Se la nuova versione non si avvia, viene rimessa la precedente (rollback).",
  "updates.rollout.confirmMany":
    "Questi {count} server scaricano la {target} dall'hub e la installano, {wave} alla volta, e si riconnettono. L'aggiornamento si ferma al primo errore. Un server su cui la nuova versione non si avvia riavrà la precedente (rollback).",

  "updates.agent.pending": "in attesa",
  "updates.agent.offered": "sta scaricando l'aggiornamento",
  "updates.agent.installing": "in installazione, in attesa che torni",
  "updates.agent.updated": "aggiornato",
  "updates.agent.failed": "non riuscito",
  "updates.agent.skipped": "non provato",
  "updates.agent.unknown": "esito sconosciuto",
  "updates.agent.row": "{name} ({from}): {status}",
  "updates.agent.rowMessage": "{name} ({from}): {status} — {message}",

  // #368: what the installer on a server wrote (internal/update/applycode.go).
  "updates.applyMsg.request_unreadable":
    "La richiesta di aggiornamento non si poteva leggere (non era una richiesta, era troppo grande o non era un file normale). È stata rimossa.",
  "updates.applyMsg.invalid_version":
    "La richiesta indica una versione non valida: {error}",
  "updates.applyMsg.not_newer":
    "La versione {version} non è più recente di quella installata ({installed}). Gli aggiornamenti non tornano mai indietro.",
  "updates.applyMsg.rolled_back":
    "{error}. È stata rimessa la versione {version}.{note}",
  "updates.applyMsg.rollback_failed":
    "{error}. Rimettere la {version} non è riuscito: {rollback_error}",
  "updates.applyMsg.interrupted_stands":
    "L'installazione è stata interrotta. La nuova versione è stata controllata dopo e resta installata.",
  "updates.applyMsg.interrupted_not_installed":
    "L'installazione è stata interrotta prima che la nuova versione fosse installata. Resta la {version}.",
  "updates.applyMsg.interrupted_rolled_back":
    "L'installazione è stata interrotta. È stata rimessa la versione {version}.{note}",
  "updates.applyMsg.interrupted_rollback_fail":
    "L'installazione è stata interrotta e rimettere la {version} non è riuscito: {error}",

  // #372: i passaggi che falliscono con il testo di un errore di sistema ({error} è quel testo, in inglese).
  "updates.applyMsg.version_unreadable":
    "Non è stato possibile leggere la versione installata: {error}",
  "updates.applyMsg.work_dir_failed":
    "L'installazione non ha potuto creare la sua cartella di lavoro: {error}",
  "updates.applyMsg.fetch_failed":
    "La release scaricata non è utilizzabile: {error}",
  "updates.applyMsg.extract_failed":
    "Non è stato possibile estrarre il programma dall'archivio: {error}",
  "updates.applyMsg.new_binary_mismatch":
    "Il nuovo programma non indica la versione {version} (ha indicato: {got}).",
  "updates.applyMsg.backup_failed":
    "Non è stato possibile conservare il programma attuale per un ripristino: {error}",
  "updates.applyMsg.database_copy_failed":
    "Non è stato possibile conservare una copia del database per un ripristino: {error}. Non è stato cambiato nulla.",
  "updates.applyMsg.pending_write_failed":
    "Non è stato possibile registrare l'aggiornamento in corso: {error}",
  "updates.applyMsg.swap_failed":
    "Non è stato possibile mettere a posto il nuovo programma: {error}",
  "updates.applyMsg.marker_unreadable":
    "La nota di un aggiornamento interrotto non si poteva leggere. È stata rimossa.",
  "updates.applyMsg.marker_outside":
    "La nota di un aggiornamento interrotto indica un file fuori dalla cartella di stato. È stata rimossa.",
  "updates.applyMsg.boot_not_confirmed":
    "La versione {version} non è stata confermata dopo {count} avvii della macchina con essa. È stata rimessa la versione {from}.{note}",
  "updates.applyMsg.boot_not_confirmed_bad":
    "La versione {version} non è stata confermata dopo {count} avvii della macchina con essa, e rimettere la {from} non è riuscito: {error}",
  "updates.applyMsg.boot_unusable":
    "L'aggiornamento è stato interrotto e il programma rimasto non è utilizzabile. È stata rimessa la versione {from}.{note}",
  "updates.applyMsg.boot_unusable_bad":
    "L'aggiornamento è stato interrotto e il programma rimasto non è utilizzabile, e rimettere la {from} non è riuscito: {error}",
  "updates.applyMsg.boot_database_bad":
    "L'aggiornamento è stato interrotto. Resta la {from}, ma il database non si è potuto ripristinare: {error}",
  "updates.applyMsg.boot_database_back":
    "L'aggiornamento è stato interrotto. Resta la versione {from}.{note}",
  "updates.applyMsg.policy_channel":
    "La versione {version} è sul canale {channel}, e la politica di aggiornamento di questo server ammette al massimo {max}.",
  "updates.applyMsg.policy_major":
    "La versione {version} è una nuova versione maggiore, e la politica di aggiornamento di questo server ammette al massimo la {max}.",
  "updates.applyMsg.policy_unreadable":
    "La politica di aggiornamento locale non è utilizzabile, quindi non viene installato nulla: {error}",

  // #368: the message of a server's step in an update of the servers
  // (internal/hub/rollout.go).
  "updates.rolloutMsg.not_connected": "Il server non è collegato.",
  "updates.rolloutMsg.no_archive":
    "L'hub non ha un archivio per questo server: {error}",
  "updates.rolloutMsg.stopped": "Fermato.",
  "updates.rolloutMsg.agent_too_old":
    "Questo agente è troppo vecchio per aggiornarsi da solo: aggiornalo una volta con install.sh.",
  "updates.rolloutMsg.result_unknown":
    "L'aggiornamento dei server è stato fermato prima di conoscere il risultato di questo server.",
  "updates.rolloutMsg.rolled_back":
    "Il server si è collegato con la versione {version}, poi è tornato con la versione {back}: l'installazione ha annullato l'aggiornamento.",
  "updates.rolloutMsg.did_not_take":
    "Il server è tornato con la versione {back} e non con la {version} entro {wait}: l'aggiornamento non ha avuto effetto o è stato annullato.",
  "updates.rolloutMsg.did_not_stay":
    "Il server si è collegato con la versione {version} ma non è rimasto collegato.",
  "updates.rolloutMsg.did_not_return":
    "Il server non si è ricollegato entro {wait}.",
  "updates.rolloutMsg.helper_rolled_back":
    "L'installazione sul server ha annullato l'aggiornamento alla {version}: {detail}",
  "updates.rolloutMsg.helper_policy":
    "La politica di aggiornamento di questo server non ammette la versione {version}, quindi non è stato installato nulla: {detail}",
  "updates.rolloutMsg.helper_failed":
    "L'installazione sul server non ha potuto installare la versione {version}: {detail}",

  // Il blocco di aggiornamenti per server del design (#451): i pacchetti del
  // sistema operativo (apt) e Regulus Mesh, ciascuno con il suo pulsante.

  "updates.apt.title": "Pacchetti di sistema (apt)",
  "updates.apt.stop": "Fermati dopo questo server",
  "updates.apt.pill.one": "1 pacchetto",
  "updates.apt.pill.many": "{count} pacchetti",
  "updates.apt.pill.upToDate": "Aggiornato",
  "updates.apt.pill.security": "{count} di sicurezza",
  "updates.apt.pill.held": "{count} trattenuti",
  "updates.apt.pill.reboot": "Riavvio richiesto",
  "updates.apt.pill.unknown": "Sconosciuto",
  "updates.apt.pill.noApt": "Senza apt",
  "updates.apt.heldTitle":
    "Trattenuti: bloccati, oppure richiedono un pacchetto nuovo, quindi apt upgrade li lascia com'è.",
  "updates.lastCheck": "Ultimo controllo: {ago}.",
  "updates.apt.desc.never":
    "Le liste dei pacchetti non sono state aggiornate su questo server, oppure l'ora non è nota.",
  "updates.apt.desc.stale":
    "Aggiorna la lista prima di applicare: applicare richiede un aggiornamento dell'ultima ora.",
  "updates.apt.desc.reboot":
    "Serve un riavvio. Regulus non riavvia i server: fallo tu.",
  "updates.apt.desc.notReporting":
    "L'agente di questo server non comunica i suoi pacchetti. Aggiorna l'agente (Regulus Mesh, sotto) per gestirli da qui.",
  "updates.apt.desc.noApt":
    "Questo server non usa apt, quindi qui non c'è nulla da gestire.",
  "updates.apt.refresh": "Aggiorna lista",
  "updates.apt.refreshing": "Aggiornamento…",
  "updates.apt.upgrade": "Aggiorna tutti ({count})",
  "updates.apt.upgradeSecurity": "Solo sicurezza ({count})",
  "updates.apt.upgradeSelected": "Aggiorna i selezionati ({count})",
  "updates.apt.select.show": "Scegli i pacchetti",
  "updates.apt.select.hide": "Nascondi la scelta",
  "updates.apt.select.tooOld":
    "L'agente di questo server è troppo vecchio per aggiornare pacchetti scelti. Aggiornalo (Regulus Mesh, sotto).",
  "updates.apt.select.list": "Pacchetti di {name} da aggiornare",
  "updates.apt.select.search": "Cerca pacchetti",
  "updates.apt.select.clear": "Deseleziona",
  "updates.apt.select.empty": "Nessun pacchetto corrisponde.",
  "updates.apt.select.security": "Seleziona sicurezza ({count})",
  "updates.apt.select.all": "Seleziona tutti ({count})",
  "updates.apt.select.limit":
    "Solo i primi {count} pacchetti aggiornabili sono elencati e si possono scegliere; gli altri non sono offerti qui.",
  "updates.apt.working": "In corso…",
  "updates.apt.more": "+{count} altri",
  "updates.apt.tag": "{name}: da {old} a {new}",
  "updates.apt.tagSecurity": "{name}: aggiornamento di sicurezza, da {old} a {new}",
  "updates.apt.packagesLabel": "Pacchetti aggiornabili di {name}",

  "updates.apt.confirm.titleSecurity": "Applica gli aggiornamenti di sicurezza",
  "updates.apt.confirm.titleAll": "Applica tutti gli aggiornamenti",
  "updates.apt.confirm.titleSelected": "Aggiorna i pacchetti scelti",
  "updates.apt.confirm.dryRunSelected":
    "Prova a secco: solo i pacchetti che hai scelto, all'ultima lettura di {name}. Non è stato ancora cambiato nulla. Prima di installare qualcosa il server simula di nuovo questo aggiornamento esatto (apt-get -s --only-upgrade) e lo rifiuta se servisse un pacchetto nuovo o ne togliesse uno.",
  "updates.apt.confirm.intro":
    "Questo aggiorna pacchetti già installati su {count} server, uno alla volta, e si ferma al primo errore. Non installa programmi nuovi, non ne rimuove, non cambia la versione della distribuzione e non riavvia nessun server.",
  "updates.apt.confirm.introOne":
    "Questo aggiorna pacchetti già installati su questo server. Non installa programmi nuovi, non ne rimuove, non cambia la versione della distribuzione e non riavvia il server.",
  "updates.apt.confirm.dryRun":
    "Prova a vuoto (apt-get -s upgrade) all'ultima lettura di {name}: finora non è stato cambiato nulla.",
  "updates.apt.confirm.stale":
    "Le liste dei pacchetti di {name} non sono state aggiornate nell'ultima ora. Chiudi e aggiornale prima.",
  "updates.apt.confirm.nothing": "{name}: niente da aggiornare per questa scelta.",
  "updates.apt.confirm.outsideWindow":
    "Siamo fuori dalla finestra di manutenzione che hai impostato ({start}-{end}, ora dell'hub). La finestra consiglia soltanto: puoi applicare adesso.",
  "updates.apt.confirm.skipped":
    "{count} server selezionati non comunicano i pacchetti, o non hanno apt, e restano esclusi.",
  "updates.apt.confirm.package": "{name}: {old} → {new}",
  "updates.apt.confirm.security": "sicurezza",
  "updates.apt.confirm.apply": "Applica a {count} server",
  "updates.apt.confirm.applyOne": "Applica a questo server",
  "updates.apt.confirm.cancel": "Annulla",

  "updates.apt.run.label": "Esecuzione sui pacchetti",
  "updates.apt.run.refresh": "Aggiornamento delle liste dei pacchetti",
  "updates.apt.run.applySecurity": "Applicazione degli aggiornamenti di sicurezza",
  "updates.apt.run.applyAll": "Applicazione di tutti gli aggiornamenti",
  "updates.apt.run.applySelected": "Aggiornamento dei pacchetti scelti",
  "updates.apt.run.now": "installa {name} ({done} fatti)",
  "updates.apt.run.nowOf": "installa {name} ({done} di {total} fatti)",
  "updates.apt.run.nowShort": "installa {name}",
  "updates.apt.run.running": "in corso",
  "updates.apt.run.done": "terminata",
  "updates.apt.run.failed": "fermata da un errore",
  "updates.apt.run.stopped": "fermata",
  "updates.apt.status.pending": "in attesa",
  "updates.apt.status.running": "al lavoro",
  "updates.apt.status.done": "fatto",
  "updates.apt.status.failed": "fallito",
  "updates.apt.status.skipped": "non provato",
  "updates.apt.run.row": "{name}: {status}",
  "updates.apt.run.rowMessage": "{name}: {status} — {message}",
  "updates.apt.msg.apt_nothing_to_do": "niente da aggiornare su questo server",
  "updates.apt.msg.apt_stopped": "non raggiunto: l'esecuzione si è fermata",
  "updates.apt.msg.apt_not_connected": "il server non è connesso",
  "updates.apt.msg.apt_agent_too_old":
    "questo agente è troppo vecchio per gestire i pacchetti: aggiornalo",

  "updates.mesh.title": "Regulus Mesh",
  "updates.mesh.hubAvailable":
    "La versione {version} è disponibile. Installala da «Regulus Mesh su questo hub», sotto.",
  "updates.mesh.agentUnknown": "Non ha ancora riportato la sua versione.",
  "updates.mesh.agentMixed": "Esegue la {version} mentre l'hub esegue la {target}.",
  "updates.mesh.mixed":
    "L'hub e questo server eseguono release diverse. Aggiorna questo server perché entrambi eseguano la stessa.",
  "updates.mesh.agentBehind": "Esegue una release più vecchia dell'hub ({target}).",
  "updates.mesh.hubFirst": "Aggiorna prima l'hub: l'hub si sta aggiornando.",
  "updates.mesh.update": "Aggiorna Mesh",
  "updates.mesh.updating": "Aggiornamento…",
  "updates.mesh.lowers":
    "Questo porta il server a {level}, un livello meno stabile di quello che usa ora.",
  "updates.mesh.lowersConfirm": "Porta {name} a {level}",
  "updates.mesh.confirmTitle": "Aggiorna {name} alla {target}",
  "updates.mesh.confirmText":
    "{name} scarica la {target} dall'hub e la installa, poi si riconnette. Se la nuova versione non si avvia, viene rimessa la precedente (rollback).",
  "updates.mesh.progress": "Avanzamento dell’aggiornamento di Regulus di questo server",
  "updates.noBackupPassphrase":
    "Nessuna passphrase di backup è salvata in Impostazioni, Backup: i backup automatici prima dell'aggiornamento verranno saltati finché non ne imposti una.",
};
