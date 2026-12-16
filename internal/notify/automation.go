package notify

import "fmt"

// AutomationKind is the `kind` of the message of a `notify` action, which a
// webhook receiver can filter on.
const AutomationKind = "automation.notify"

// AutomationMessage builds the message of a `notify` action: the name of the
// automation and the `detail` text its author wrote, in both languages (the
// detail is the author's own words and is not translated). The detail is in
// the text of an email, in the payload of a webhook and in the body of an ntfy
// push; a minimal ntfy channel shows none of it (SEC-13). It is never written
// to the audit log or to the hub log (SEC-12): nothing in this package does,
// and a failed delivery tells the hub only the channel and the attempts.
func AutomationMessage(automation, detail string) Message {
	text := func(lang string) Text {
		head, foot := "An automation sent this message.", "Sent by the automation: "
		subject := "[Regulus] Automation: " + automation
		if lang == LangIT {
			head, foot = "Un'automazione ha inviato questo messaggio.", "Inviato dall'automazione: "
			subject = "[Regulus] Automazione: " + automation
		}
		return Text{Subject: subject, Body: fmt.Sprintf("%s\n\n%s\n\n%s%s\n", head, detail, foot, automation)}
	}
	return Message{
		Event:   EventAutomations,
		Kind:    AutomationKind,
		Texts:   map[string]Text{LangEN: text(LangEN), LangIT: text(LangIT)},
		Level:   LevelInfo,
		Payload: map[string]any{"automation": automation, "detail": detail},
	}
}

// SendAutomation is the entry point of the `notify` action (#1168 calls it):
// it hands the message to the channels that take automations and returns at
// once, like Send. A channel that does not take them gets nothing.
func (d *Dispatcher) SendAutomation(automation, detail string) {
	d.Send(AutomationMessage(automation, detail))
}
