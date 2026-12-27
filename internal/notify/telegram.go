package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const defaultTelegramBaseURL = "https://api.telegram.org"

type telegramProvider struct {
	cfg    TelegramConfig
	client *http.Client
	now    func() time.Time
	h      providerHealth
}

func newTelegramProvider(cfg TelegramConfig, client *http.Client, now func() time.Time) *telegramProvider {
	if now == nil {
		now = time.Now
	}
	return &telegramProvider{cfg: cfg, client: httpClient(client), now: now}
}

func (p *telegramProvider) baseURL() string {
	b := strings.TrimRight(p.cfg.BaseURL, "/")
	if b == "" {
		return defaultTelegramBaseURL
	}
	return b
}

// endpoint builds the Bot API URL in memory only; callers must never log or
// return it in errors (SEC-6, #1150).
func (p *telegramProvider) endpoint(method string) string {
	return p.baseURL() + "/bot" + p.cfg.BotToken + "/" + method
}

func (p *telegramProvider) Health(_ context.Context) HealthStatus {
	return p.h.status(p.cfg.BotToken != "")
}

func (p *telegramProvider) Send(ctx context.Context, m Message, lang string) error {
	if p.cfg.BotToken == "" || p.cfg.ChatID == "" {
		err := errors.New("telegram bot token and chat_id are required")
		p.h.record(err, func(e error) string { return sanitizeTelegramErr(e, p.cfg.BotToken) })
		return err
	}
	t := messageTextForLang(m, lang)
	text := strings.TrimSpace(t.Subject + "\n" + t.Body)
	err := p.sendText(ctx, p.cfg.ChatID, text)
	p.h.record(err, func(e error) string { return sanitizeTelegramErr(e, p.cfg.BotToken) })
	return err
}

// SendTo sends a direct reply to a specific Telegram chat ID.
func (p *telegramProvider) SendTo(ctx context.Context, chatID, text string) error {
	err := p.sendText(ctx, chatID, text)
	p.h.record(err, func(e error) string { return sanitizeTelegramErr(e, p.cfg.BotToken) })
	return err
}

func (p *telegramProvider) sendText(ctx context.Context, chatID, text string) error {
	payload, err := json.Marshal(struct {
		ChatID string `json:"chat_id"`
		Text   string `json:"text"`
	}{ChatID: chatID, Text: text})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint("sendMessage"), bytes.NewReader(payload))
	if err != nil {
		return errors.New(sanitizeTelegramErr(err, p.cfg.BotToken))
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return errors.New(sanitizeTelegramErr(err, p.cfg.BotToken))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("telegram api returned status %d", resp.StatusCode)
	}
	return nil
}

type telegramUpdate struct {
	UpdateID int64 `json:"update_id"`
	Message  *struct {
		From *struct {
			ID int64 `json:"id"`
		} `json:"from"`
		Chat *struct {
			ID int64 `json:"id"`
		} `json:"chat"`
		Text string `json:"text"`
	} `json:"message"`
}

type telegramUpdatesResp struct {
	OK     bool             `json:"ok"`
	Result []telegramUpdate `json:"result"`
}

// Receive starts long-polling Telegram getUpdates and emits verified numeric
// sender IDs with their command text (#1150, SEC-3).
func (p *telegramProvider) Receive(ctx context.Context) (<-chan IncomingCommand, error) {
	if p.cfg.BotToken == "" {
		return nil, errors.New("telegram bot token is required")
	}
	out := make(chan IncomingCommand, 16)
	go func() {
		defer close(out)
		var offset int64
		for {
			if ctx.Err() != nil {
				return
			}
			updates, err := p.pollOnce(ctx, offset)
			if err != nil {
				p.h.record(err, func(e error) string { return sanitizeTelegramErr(e, p.cfg.BotToken) })
				select {
				case <-ctx.Done():
					return
				case <-time.After(2 * time.Second):
					continue
				}
			}
			p.h.record(nil, func(e error) string { return sanitizeTelegramErr(e, p.cfg.BotToken) })
			for _, u := range updates {
				if u.UpdateID >= offset {
					offset = u.UpdateID + 1
				}
				if u.Message == nil || u.Message.From == nil || u.Message.From.ID == 0 {
					continue
				}
				cmd := IncomingCommand{
					SenderID:   strconv.FormatInt(u.Message.From.ID, 10),
					Text:       u.Message.Text,
					ReceivedAt: p.now(),
				}
				select {
				case out <- cmd:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return out, nil
}

func (p *telegramProvider) pollOnce(ctx context.Context, offset int64) ([]telegramUpdate, error) {
	urlStr := fmt.Sprintf("%s?timeout=30&offset=%d", p.endpoint("getUpdates"), offset)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, urlStr, nil)
	if err != nil {
		return nil, errors.New(sanitizeTelegramErr(err, p.cfg.BotToken))
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, errors.New(sanitizeTelegramErr(err, p.cfg.BotToken))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("telegram getUpdates returned status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, errors.New(sanitizeTelegramErr(err, p.cfg.BotToken))
	}
	var parsed telegramUpdatesResp
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, errors.New("telegram getUpdates returned malformed JSON")
	}
	if !parsed.OK {
		return nil, errors.New("telegram getUpdates returned ok=false")
	}
	return parsed.Result, nil
}

func sanitizeTelegramErr(err error, token string) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "telegram timed out"
	}
	if errors.Is(err, context.Canceled) {
		return "telegram canceled"
	}
	msg := err.Error()
	if token != "" {
		msg = strings.ReplaceAll(msg, token, "[redacted]")
	}
	return msg
}
