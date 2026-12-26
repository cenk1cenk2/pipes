// Package slack posts a message through a Slack incoming webhook. The URL of a webhook
// is the credential that posts to its channel, so nothing this package returns or logs
// carries it, nor the body Slack answers with.
package slack

import (
	"bytes"
	"context"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Config is whether a job posts to Slack, and where.
type Config struct {
	Enabled    bool
	WebhookUrl string
}

// Poster sends the text of one message.
type Poster interface {
	Post(ctx context.Context, text string) error
}

// Dials only when a message is actually going to be sent, so a job that never sends
// one never needs a webhook that parses.
type PosterFactory func(config Config) (Poster, error)

type webhook struct {
	url    string
	client *http.Client
}

func NewWebhook(config Config) (Poster, error) {
	return newWebhook(config, &http.Client{Timeout: 10 * time.Second})
}

func newWebhook(config Config, client *http.Client) (Poster, error) {
	parsed, err := url.Parse(config.WebhookUrl)
	if config.WebhookUrl == "" || err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return nil, errors.New("the Slack webhook URL is not an https URL")
	}

	return &webhook{url: config.WebhookUrl, client: client}, nil
}

func (w *webhook) Post(ctx context.Context, text string) error {
	body, err := json.Marshal(struct {
		Text string `json:"text"`
	}{Text: text})
	if err != nil {
		return fmt.Errorf("encode the Slack message: %w", err)
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, w.url, bytes.NewReader(body))
	if err != nil {
		return errors.New("the Slack webhook URL is not usable")
	}
	request.Header.Set("Content-Type", "application/json")

	response, err := w.client.Do(request)
	if err != nil {
		// the error of a request names its URL, which is the credential.
		if failure := (*url.Error)(nil); errors.As(err, &failure) && failure.Timeout() {
			return errors.New("Slack did not answer in time")
		}

		return errors.New("the connection to Slack failed")
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 1<<16))

	if response.StatusCode < 200 || response.StatusCode > 299 {
		return fmt.Errorf("Slack answered with status %d", response.StatusCode)
	}

	return nil
}

// Escape keeps text from reading as Slack markup, such as a mention or a link.
func Escape(text string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(text)
}

// Link writes a link to an http or https URL, or the label alone for anything else,
// since a URL that carries markup characters would end the link early.
func Link(target string, label string) string {
	parsed, err := url.Parse(target)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" ||
		strings.ContainsAny(target, "<>| \t\r\n") {
		return Escape(label)
	}

	return fmt.Sprintf("<%s|%s>", strings.ReplaceAll(target, "&", "&amp;"), strings.ReplaceAll(Escape(label), "|", "¦"))
}
