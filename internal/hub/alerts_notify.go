package hub

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/CodexCircle/Regulus/internal/alerts"
	"github.com/CodexCircle/Regulus/internal/auth"
	"github.com/CodexCircle/Regulus/internal/notify"
)

// The delivery of the alerts (#414, docs/alerts.md "Where messages go"): every
// change of state the engine tells the hub's notifier becomes a notify.Message,
// with its text in English and in Italian and a JSON payload for a webhook, and
// internal/notify delivers it to the channels that take alerts. Send does not
// wait: the evaluation never waits for a mail server or a webhook.

// alertLevel is how much an alert of this severity matters to a push channel.
func alertLevel(s alerts.Severity) string {
	if s == alerts.Critical {
		return notify.LevelCritical
	}
	return notify.LevelWarning
}

// AlertWebhookKind is the `kind` of the webhook of an alert change.
func alertWebhookKind(k alerts.Kind) string { return "alert." + string(k) }

// alertMessage builds the message of a change.
func alertMessage(c alerts.Change) notify.Message {
	return notify.Message{
		Event: notify.EventAlerts,
		Kind:  alertWebhookKind(c.Kind),
		Texts: map[string]notify.Text{
			notify.LangEN: alertText(notify.LangEN, c),
			notify.LangIT: alertText(notify.LangIT, c),
		},
		Level: alertLevel(c.Alert.Severity),
		Payload: map[string]any{
			"change":   string(c.Kind),
			"previous": string(c.Previous),
			"reason":   c.Reason,
			"alert":    c.Alert,
		},
	}
}

var conditionTitle = map[string]map[alerts.Condition]string{
	notify.LangEN: {
		alerts.AgentOffline: "Server offline", alerts.DiskFull: "Disk full", alerts.MemoryHigh: "Memory high", alerts.CPUHigh: "CPU high",
		alerts.CertificateEnding: "Certificate ending", alerts.UpdateFailed: "Update failed", alerts.HubLockLost: "Active hub changed",
		alerts.UnitsBehind: "Units left behind by an update", alerts.RestoreFailed: "Automation could not stop what it started",
	},
	notify.LangIT: {
		alerts.AgentOffline: "Server non raggiungibile", alerts.DiskFull: "Disco pieno", alerts.MemoryHigh: "Memoria alta", alerts.CPUHigh: "CPU alta",
		alerts.CertificateEnding: "Certificato in scadenza", alerts.UpdateFailed: "Aggiornamento non riuscito", alerts.HubLockLost: "Hub attivo cambiato",
		alerts.UnitsBehind: "Unità non aggiornate", alerts.RestoreFailed: "Automazione: arresto non riuscito",
	},
}

var severityWord = map[string]map[alerts.Severity]string{
	notify.LangEN: {alerts.Warning: "warning", alerts.Critical: "critical"},
	notify.LangIT: {alerts.Warning: "avviso", alerts.Critical: "critico"},
}

var kindWord = map[string]map[alerts.Kind]string{
	notify.LangEN: {alerts.Opened: "opened", alerts.Escalated: "got worse", alerts.Resolved: "resolved", alerts.Reminder: "still open"},
	notify.LangIT: {alerts.Opened: "aperto", alerts.Escalated: "peggiorato", alerts.Resolved: "risolto", alerts.Reminder: "ancora aperto"},
}

var reasonWord = map[string]map[string]string{
	notify.LangEN: {alerts.ReasonRecovered: "the condition is over", alerts.ReasonSubjectGone: "the server is gone", alerts.ReasonRuleOff: "the rule was turned off", alerts.ReasonReplaced: "replaced by a newer alert"},
	notify.LangIT: {alerts.ReasonRecovered: "la condizione è rientrata", alerts.ReasonSubjectGone: "il server non c'è più", alerts.ReasonRuleOff: "la regola è stata disattivata", alerts.ReasonReplaced: "sostituito da un allarme più recente"},
}

// alertText writes the subject and the body in one language. The arguments are
// the engine's (server, mount, percent, days, ...); what the system said in its
// own words (the message of a failed update) stays as it was.
func alertText(lang string, c alerts.Change) notify.Text {
	a := c.Alert
	it := lang == notify.LangIT
	pick := func(en, ita string) string {
		if it {
			return ita
		}
		return en
	}
	title := conditionTitle[lang][a.Condition]
	if title == "" {
		title = string(a.Condition)
	}
	name := a.SubjectName
	if m := a.Args["mount"]; m != "" {
		name += " " + m
	}
	subject := fmt.Sprintf("[Regulus] %s: %s — %s (%s)", severityWord[lang][a.Severity], title, name, kindWord[lang][c.Kind])

	var b strings.Builder
	line := func(s string) { b.WriteString(s + "\n") }
	line(fmt.Sprintf("%s — %s", title, name))
	line(pick("State: ", "Stato: ") + kindWord[lang][c.Kind] + " (" + severityWord[lang][a.Severity] + ")")
	switch a.Condition {
	case alerts.AgentOffline:
		line(pick("The server has no connection to the hub.", "Il server non ha una connessione con l'hub."))
	case alerts.DiskFull:
		line(fmt.Sprintf(pick("%s%% of %s is used (the rule is %s%%).", "Il %s%% di %s è usato (la regola è %s%%)."), a.Args["percent"], a.Args["mount"], a.Args["threshold"]))
	case alerts.MemoryHigh, alerts.CPUHigh:
		line(fmt.Sprintf(pick("%s%% in use (the rule is %s%%).", "%s%% in uso (la regola è %s%%)."), a.Args["percent"], a.Args["threshold"]))
	case alerts.CertificateEnding:
		line(fmt.Sprintf(pick("The certificate ends in %s days (%s).", "Il certificato scade tra %s giorni (%s)."), a.Args["days"], a.Args["not_after"]))
	case alerts.UpdateFailed:
		line(fmt.Sprintf(pick("The update to %s did not work: %s", "L'aggiornamento a %s non è riuscito: %s"), a.Args["version"], a.Args["message"]))
	case alerts.UnitsBehind:
		line(fmt.Sprintf(pick("These units are not the ones of this version: %s", "Queste unità non sono quelle di questa versione: %s"), a.Args["units"]))
		line(pick("Run on that machine:", "Esegui su quella macchina:"))
		line(a.Args["command"])
	case alerts.RestoreFailed:
		line(fmt.Sprintf(pick("The automation %s started %s on %s and could not stop it again: it may still be running.", "L'automazione %s ha avviato %s su %s e non è riuscita a fermarlo: potrebbe essere ancora in esecuzione."), a.Args["automation"], a.Args["name"], a.Args["server"]))
	case alerts.HubLockLost:
		line(pick("Another hub holds the active-hub lock: this one stopped its timers.", "Un altro hub ha il lock dell'hub attivo: questo ha fermato i suoi timer."))
	}
	if c.Kind == alerts.Escalated && c.Previous != "" {
		line(fmt.Sprintf(pick("It was %s before.", "Prima era %s."), severityWord[lang][c.Previous]))
	}
	if c.Kind == alerts.Resolved && c.Reason != "" {
		line(pick("Resolved: ", "Risolto: ") + reasonWord[lang][c.Reason])
	}
	line(fmt.Sprintf(pick("Opened at %s.", "Aperto alle %s."), a.OpenedAt.UTC().Format("2006-01-02 15:04 UTC")))
	line("")
	line(pick("You can see and acknowledge it in the Regulus dashboard.", "Puoi vederlo e prenderlo in carico nella dashboard di Regulus."))
	return notify.Text{Subject: subject, Body: b.String()}
}

// recordDeliveryFailure writes the audit event of a delivery that gave up. The
// reason is not in it: a mail server's or a webhook's own words can name hosts
// and paths, so they stay in the log, where the dispatcher wrote them.
func (h *Hub) recordDeliveryFailure(f notify.Failure) {
	if h.auth == nil {
		return
	}
	// A source can publish into a dead channel as fast as its rate allows: one
	// entry a minute per channel is enough, or it would push out the rest of
	// the audit log (SEC-12).
	if f.Message.Event == notify.EventRelay && h.relay.dueAudit("delivery:"+f.Channel.Name) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	h.auth.RecordCode(ctx, auth.SystemActor, auth.EventAlertDeliveryFailed, f.Channel.Name, "could not deliver to "+f.Channel.Name,
		auth.CodeAlertDeliveryFailed, "channel", f.Channel.Name, "kind", f.Channel.Kind, "attempts", fmt.Sprint(f.Attempts))
}

// alertChannels is the channel store for the API, or nil when there is none
// (a nil *notify.Store in an interface is not nil).
func (h *Hub) alertChannels() AlertChannels {
	if h.notifyStore == nil {
		return nil
	}
	return h.notifyStore
}

func (h *Hub) channelTester() ChannelTester {
	if h.notifier == nil {
		return nil
	}
	return h.notifier
}

// Notifications returns the delivery of messages, for the API that manages the
// channels (a later step, docs/alerts.md).
func (h *Hub) Notifications() (*notify.Store, *notify.Dispatcher) { return h.notifyStore, h.notifier }

// isQuietForChannel reports whether a non-critical notification to c at now
// falls inside all matching recipients' quiet hours (#865). Critical alerts are
// never held back.
func (h *Hub) isQuietForChannel(ctx context.Context, c notify.Channel, m notify.Message, now time.Time) bool {
	if h.auth == nil || m.Level == notify.LevelCritical {
		return false
	}
	profiles, err := h.auth.QuietProfiles(ctx)
	if err != nil || len(profiles) == 0 {
		return false
	}
	hubTZ := time.Local.String()
	if c.Kind == notify.KindEmail && c.Email != nil && len(c.Email.To) > 0 {
		matched := 0
		for _, addr := range c.Email.To {
			for _, p := range profiles {
				if p.Email != "" && strings.EqualFold(strings.TrimSpace(addr), strings.TrimSpace(p.Email)) {
					matched++
					if !notify.IsQuiet(now, p.EffectiveTimezone(hubTZ), hubTZ, p.QuietStart, p.QuietEnd) {
						return false
					}
				}
			}
		}
		if matched > 0 {
			return true
		}
	}
	for _, p := range profiles {
		if !notify.IsQuiet(now, p.EffectiveTimezone(hubTZ), hubTZ, p.QuietStart, p.QuietEnd) {
			return false
		}
	}
	return true
}
