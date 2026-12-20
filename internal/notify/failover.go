package notify

import "fmt"

// FailoverKind is the `kind` of a failover/redundancy message (#1149).
const FailoverKind = "failover.event"

// FailoverMessage builds an out-of-band failover message in English and Italian
// without secrets, tokens, or TOTP codes (SEC-6, SEC-13, UX-1).
func FailoverMessage(eventKind string, term uint64, detailEN, detailIT string) Message {
	if eventKind == "" {
		eventKind = FailoverKind
	}
	subjectEN := fmt.Sprintf("[Regulus] Failover (term %d)", term)
	subjectIT := fmt.Sprintf("[Regulus] Failover (termine %d)", term)
	bodyEN := fmt.Sprintf("Failover event (%s), term %d.", eventKind, term)
	if detailEN != "" {
		bodyEN += "\n\n" + detailEN
	}
	bodyIT := fmt.Sprintf("Evento di failover (%s), termine %d.", eventKind, term)
	if detailIT != "" {
		bodyIT += "\n\n" + detailIT
	}
	return Message{
		Event: EventFailover,
		Kind:  eventKind,
		Texts: map[string]Text{
			LangEN: {Subject: subjectEN, Body: bodyEN + "\n"},
			LangIT: {Subject: subjectIT, Body: bodyIT + "\n"},
		},
		Level: LevelCritical,
		Payload: map[string]any{
			"event": eventKind,
			"term":  term,
		},
	}
}
