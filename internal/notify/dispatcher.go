package notify

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// Text is a message in one language.
type Text struct {
	Subject string
	Body    string
}

// Message is what a part of the hub wants to say. The sender writes the text in
// each language and the payload for a webhook; the dispatcher picks, for each
// channel, what fits it.
type Message struct {
	// Event is the kind of event, which channels take or not (EventAlerts).
	Event string
	// Kind says what changed, for a receiver that filters ("alert.opened").
	Kind string
	// Texts has the email text in each language; a channel whose language is
	// missing gets English.
	Texts map[string]Text
	// Payload is the JSON body of a webhook: the data of the event.
	Payload any
	// Level is how much it matters (LevelInfo, LevelWarning, LevelCritical); an
	// ntfy channel turns it into a priority. Empty means LevelInfo.
	Level string
}

// Failure is a delivery that gave up.
type Failure struct {
	Channel  Channel
	Message  Message
	Err      error
	Attempts int
}

// Message levels (#718).
const (
	LevelInfo     = "info"
	LevelWarning  = "warning"
	LevelCritical = "critical"
)

// PluginDeliverFunc delivers a message through a notify.channel@1 plugin (#718).
type PluginDeliverFunc func(ctx context.Context, c Channel, m Message) error

// QuietCheckFunc reports whether delivery to c at now should be held back
// because of the recipients' quiet hours (#865).
type QuietCheckFunc func(ctx context.Context, c Channel, m Message, now time.Time) bool

// Dispatcher delivers messages. Send never blocks: it puts the message in a
// bounded queue, and workers load the channels, deliver, wait and retry.
type Dispatcher struct {
	store *Store
	log   *slog.Logger

	queue         chan task
	workers       int
	delays        []time.Duration
	now           func() time.Time
	tls           *tls.Config
	client        *http.Client
	onFail        func(Failure)
	pluginDeliver PluginDeliverFunc
	quietCheck    QuietCheckFunc

	dropped   atomic.Int64
	timers    sync.Map // retry timers by number, so that Run stops the ones waiting
	nextTimer atomic.Int64
	closed    atomic.Bool
}

// task is a message for the store to fan out (channel nil) or a delivery of
// one to a channel, which may be a retry.
type task struct {
	msg     Message
	id      string
	channel *Channel
	attempt int
}

// Option changes a Dispatcher.
type Option func(*Dispatcher)

// DefaultRetryDelays are the waits before the 2nd, 3rd, 4th and 5th attempt of a
// delivery: a few seconds, then minutes. A longer outage is not retried: the
// alert is still on the list.
var DefaultRetryDelays = []time.Duration{5 * time.Second, 30 * time.Second, 2 * time.Minute, 10 * time.Minute}

// QueueSize is how many messages (and retries) wait for a worker. A message
// that finds the queue full is dropped and counted, which only happens when
// deliveries are slower than the hub talks.
const QueueSize = 256

// WithRetryDelays sets the waits between attempts (tests make them short).
func WithRetryDelays(d ...time.Duration) Option { return func(x *Dispatcher) { x.delays = d } }

// WithTLSConfig sets the TLS configuration of the mail connections (the roots
// to trust); the host name is always checked.
func WithTLSConfig(c *tls.Config) Option { return func(x *Dispatcher) { x.tls = c } }

// WithHTTPClient sets the client of the webhooks (its transport and its roots);
// redirects stay off and the timeout stays.
func WithHTTPClient(c *http.Client) Option { return func(x *Dispatcher) { x.client = httpClient(c) } }

// WithClock sets the clock (the time of a message and of a signature).
func WithClock(now func() time.Time) Option { return func(x *Dispatcher) { x.now = now } }

// OnFailure is called, once, when a delivery gave up after its last attempt.
// The hub records it in the audit log.
func OnFailure(f func(Failure)) Option { return func(x *Dispatcher) { x.onFail = f } }

// WithWorkers sets how many deliveries run at once (default 4).
func WithWorkers(n int) Option { return func(x *Dispatcher) { x.workers = max(n, 1) } }

// WithPluginDeliverer sets the handler for notify.channel@1 plugin channels (#718).
func WithPluginDeliverer(f PluginDeliverFunc) Option {
	return func(x *Dispatcher) { x.pluginDeliver = f }
}

// WithQuietCheck sets a predicate that holds non-critical deliveries during
// user quiet hours (#865).
func WithQuietCheck(f QuietCheckFunc) Option {
	return func(x *Dispatcher) { x.quietCheck = f }
}

// NewDispatcher makes a dispatcher over the channels of store. Start it with Run.
func NewDispatcher(store *Store, log *slog.Logger, opts ...Option) *Dispatcher {
	d := &Dispatcher{
		store: store, log: log, queue: make(chan task, QueueSize), workers: 4,
		delays: DefaultRetryDelays, now: time.Now, client: httpClient(nil),
	}
	for _, o := range opts {
		o(d)
	}
	return d
}

// Dropped is how many messages were thrown away because the queue was full.
func (d *Dispatcher) Dropped() int64 { return d.dropped.Load() }

// Send hands a message over. It returns at once and never waits for the
// network or the database: the alerts evaluation calls it.
func (d *Dispatcher) Send(m Message) {
	if d.closed.Load() {
		return
	}
	d.enqueue(task{msg: m, id: newID()})
}

// Errors of SendToChannels.
var (
	// ErrNoChannel: no channel that is on takes this kind of event.
	ErrNoChannel = errors.New("no channel takes this message")
	// ErrBusy: the queue has no room for it, or the dispatcher is not running.
	ErrBusy = errors.New("the delivery queue has no room")
)

// SendToChannels queues m for the channels that are on and take m.Event,
// narrowed to channelIDs when it is not empty: naming a channel never gets past
// its switch or its kinds of event. It is for messages from outside the hub
// (the relay, #729), so it says when nothing was queued, and it only fills half
// of the queue: what a source publishes must not crowd out the hub's own alerts.
// It reads the channels but never waits for a delivery.
func (d *Dispatcher) SendToChannels(ctx context.Context, channelIDs []string, m Message) error {
	if d.closed.Load() {
		return ErrBusy
	}
	channels, err := d.store.All(ctx)
	if err != nil {
		return err
	}
	var to []Channel
	for _, c := range channels {
		if c.Takes(m.Event) && (len(channelIDs) == 0 || slices.Contains(channelIDs, strconv.FormatInt(c.ID, 10))) {
			to = append(to, c)
		}
	}
	if len(to) == 0 {
		return ErrNoChannel
	}
	if len(d.queue)+len(to) > QueueSize/2 {
		d.dropped.Add(1)
		return ErrBusy
	}
	id := newID()
	for _, c := range to {
		d.enqueue(task{msg: m, id: id, channel: &c})
	}
	return nil
}

func (d *Dispatcher) enqueue(t task) {
	select {
	case d.queue <- t:
	default:
		d.dropped.Add(1)
		d.log.Warn("a message was not sent: the delivery queue is full", "event", t.msg.Event, "kind", t.msg.Kind)
	}
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// Run starts the workers and returns when ctx ends and they have finished what
// they were doing. Messages still in the queue are dropped.
func (d *Dispatcher) Run(ctx context.Context) {
	d.closed.Store(false) // a hub that takes over again starts it again
	var wg sync.WaitGroup // this run's workers: a second Run does not wait for them
	for range d.workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case t := <-d.queue:
					d.handle(ctx, t)
				}
			}
		}()
	}
	<-ctx.Done()
	d.closed.Store(true)
	d.timers.Range(func(_, v any) bool {
		if tm, ok := v.(*time.Timer); ok {
			tm.Stop()
		}
		return true
	})
	wg.Wait()
}

func (d *Dispatcher) handle(ctx context.Context, t task) {
	if t.channel == nil {
		channels, err := d.store.All(ctx)
		if err != nil {
			if ctx.Err() == nil {
				d.log.Warn("reading the notification channels", "err", err)
			}
			return
		}
		for _, c := range channels {
			if c.Takes(t.msg.Event) {
				c := c
				d.enqueue(task{msg: t.msg, id: t.id, channel: &c})
			}
		}
		return
	}
	if t.attempt == 0 && d.quietCheck != nil && d.quietCheck(ctx, *t.channel, t.msg, d.now()) {
		d.log.Info("notification held by quiet hours", "channel", t.channel.Name, "event", t.msg.Event, "kind", t.msg.Kind)
		return
	}
	err := d.deliver(ctx, *t.channel, t)
	if err == nil {
		return
	}
	if ctx.Err() != nil {
		return
	}
	if t.attempt < len(d.delays) {
		next := t
		next.attempt++
		d.log.Warn("a notification failed, it will be tried again", "channel", t.channel.Name, "attempt", t.attempt+1, "err", err)
		key := d.nextTimer.Add(1)
		d.timers.Store(key, time.AfterFunc(d.delays[t.attempt], func() {
			d.timers.Delete(key)
			if !d.closed.Load() {
				d.enqueue(next)
			}
		}))
		return
	}
	d.log.Error("a notification could not be delivered", "channel", t.channel.Name, "attempts", t.attempt+1, "err", err)
	if d.onFail != nil {
		d.onFail(Failure{Channel: *t.channel, Message: t.msg, Err: err, Attempts: t.attempt + 1})
	}
}

// deliver sends the task's message through the channel once.
func (d *Dispatcher) deliver(ctx context.Context, c Channel, t task) error {
	if c.Kind == KindWebhook && c.Webhook != nil {
		return newWebhookProvider(*c.Webhook, d.client, d.now).sendDelivery(ctx, t.msg, t.id)
	}
	if c.Kind != KindEmail && c.Kind != KindWebhook && c.Kind != KindTelegram {
		if d.pluginDeliver == nil {
			return errors.New("notification channel plugin is unavailable")
		}
		return d.pluginDeliver(ctx, c, t.msg)
	}
	p := c.Provider(d.client, d.tls, d.now)
	if p == nil {
		return nil
	}
	return p.Send(ctx, t.msg, c.Language)
}

// TestTimeout bounds a test message: a mail server or a receiver that does not
// answer is reported, not waited for.
const TestTimeout = 20 * time.Second

// SendTest delivers one test message through c, once, and waits for the answer
// (no retry: the person is looking). The text says it is a test and promises
// nothing about alerts. The error is the delivery's own and can name hosts and
// URLs: the caller reports a generic failure and keeps this one for the log
// only after removing what is secret, or not at all.
func (d *Dispatcher) SendTest(ctx context.Context, c Channel) error {
	ctx, cancel := context.WithTimeout(ctx, TestTimeout)
	defer cancel()
	msg := Message{
		Event: EventAlerts,
		Kind:  "test",
		Texts: map[string]Text{
			LangEN: {Subject: "Regulus: test message", Body: "This is a test message from Regulus. If you can read it, this channel works."},
			LangIT: {Subject: "Regulus: messaggio di prova", Body: "Questo è un messaggio di prova di Regulus. Se lo leggi, questo canale funziona."},
		},
		Payload: map[string]any{"test": true},
	}
	return d.deliver(ctx, c, task{msg: msg, id: newID()})
}
