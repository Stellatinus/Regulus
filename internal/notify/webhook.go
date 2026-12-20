package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

// Headers of a webhook.
const (
	HeaderSignature = "X-Regulus-Signature"
	HeaderTimestamp = "X-Regulus-Timestamp"
	HeaderEvent     = "X-Regulus-Event"
	HeaderDelivery  = "X-Regulus-Delivery"
)

// webhookTimeout bounds one POST.
const webhookTimeout = 15 * time.Second

// Sign is the signature of a webhook: the HMAC-SHA256, with the channel's
// secret, of the timestamp, a dot and the body, in hexadecimal and prefixed
// "sha256=". The timestamp is in the signed text so that a receiver can refuse
// an old message (a replay) as well as a forged one:
//
//	expected = "sha256=" + hex(HMAC_SHA256(secret, timestamp + "." + body))
func Sign(secret, timestamp string, body []byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(timestamp))
	m.Write([]byte("."))
	m.Write(body)
	return "sha256=" + hex.EncodeToString(m.Sum(nil))
}

// Verify is what a receiver does: it reports whether signature is the one Sign
// makes for the secret, the timestamp and the body, in constant time.
func Verify(secret, timestamp string, body []byte, signature string) bool {
	return hmac.Equal([]byte(Sign(secret, timestamp, body)), []byte(signature))
}

// httpClient is the client of the webhooks: it never follows a redirect (the URL
// is the one the administrator set, and a redirect could send the message, and
// its signature, somewhere else) and has a timeout.
func httpClient(base *http.Client) *http.Client {
	if base == nil {
		base = &http.Client{}
	}
	c := *base
	c.Timeout = webhookTimeout
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &c
}

// sendWebhookMessage marshals a Message and delivers it as a signed webhook.
func sendWebhookMessage(ctx context.Context, client *http.Client, w WebhookConfig, m Message, delivery string, now time.Time) error {
	body, err := json.Marshal(map[string]any{
		"id": delivery, "event": m.Event, "kind": m.Kind, "sent_at": now.UTC().Format(time.RFC3339), "data": m.Payload,
	})
	if err != nil {
		return err
	}
	return postWebhook(ctx, client, w, m.Event, delivery, body, now)
}

// postWebhook sends one signed message. Any answer but 2xx is an error; the
// body of the answer is read only a little and never kept.
func postWebhook(ctx context.Context, client *http.Client, w WebhookConfig, event, delivery string, body []byte, now time.Time) error {
	ts := strconv.FormatInt(now.Unix(), 10)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.URL, bytes.NewReader(body))
	if err != nil {
		return errors.New("the webhook URL is not usable")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Regulus-notify")
	req.Header.Set(HeaderTimestamp, ts)
	req.Header.Set(HeaderSignature, Sign(w.Secret, ts, body))
	req.Header.Set(HeaderEvent, event)
	req.Header.Set(HeaderDelivery, delivery)
	resp, err := client.Do(req)
	if err != nil {
		// The URL can carry a token: leave it out of the error.
		return errors.New("the webhook could not be reached: " + shortErr(err))
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.CopyN(io.Discard, resp.Body, 4096)
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("the webhook answered %d", resp.StatusCode)
	}
	return nil
}

// shortErr is the cause of a transport error without the URL that net/http puts
// in the text.
func shortErr(err error) string {
	var ue interface{ Unwrap() error }
	for errors.As(err, &ue) {
		inner := ue.Unwrap()
		if inner == nil {
			break
		}
		err = inner
	}
	return err.Error()
}
