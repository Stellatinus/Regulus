// Package notify sends the messages of the hub to people and to other
// programs: email through an SMTP server (STARTTLS or TLS) and webhooks signed
// with HMAC-SHA256 (#414, docs/alerts.md "Where messages go").
//
// It is written once for every part of the hub that needs a message to leave
// the machine: alerts are the first user, and the failover (#112) and Regulus
// Access (#157) will use the same two transports. A channel lists the kinds of
// event it takes, so alerts can go to a mailing list and a failover message to
// a phone.
//
// The kinds of event a channel takes are alerts, automations (the `notify`
// action, #1171: AutomationMessage and Dispatcher.SendAutomation; the detail
// is never logged and a minimal ntfy channel shows none of it), and failover
// (#112, #1149: FailoverMessage, in English and Italian).
//
// Providers implement the Provider interface (Send and Health, where Health
// never contains a host or secret) and optionally Receiver (Receive, returning
// incoming commands with a provider-verified sender identity). The built-in
// email, webhook and ntfy channels implement Provider.
//
// What it does: stores the channels with their secrets encrypted with a key
// derived from secret.key (Store); takes a Message from the hub without ever
// blocking the caller (Dispatcher.Send puts it in a bounded queue); delivers it
// on worker goroutines, with a timeout on every attempt and a few retries with
// growing delays, and tells the hub when a delivery gave up.
//
// What it does not do: decide what is a message (internal/alerts and the hub
// do), write the text of a message (the sender gives a subject and a body in
// each language), keep the queue across a restart (a message waiting for a
// retry is lost when the hub stops; the alert it is about is not), follow
// redirects of a webhook, authenticate incoming override commands (the hub's
// failover handler does), or offer an HTTP API (the hub does).
package notify
