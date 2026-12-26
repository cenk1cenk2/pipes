// Package slack posts a message to a Slack channel, through the bot token of a Slack app
// or an incoming webhook. The token and the URL of a webhook are the credentials that
// post to the channel, so nothing this package returns or logs carries them, nor the
// body Slack answers with.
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
	"regexp"
	"strings"
	"time"
)

const postMessageUrl = "https://slack.com/api/chat.postMessage"

var (
	channelId = regexp.MustCompile(`^[CDG][A-Z0-9]+$`)
	// the error codes of the Web API, the only part of an answer a failure names.
	errorCode = regexp.MustCompile(`^[a-z_]{1,64}$`)
)

// Config is whether a job posts to Slack, and where: a channel through the bot token of
// a Slack app, or else an incoming webhook.
type Config struct {
	Enabled    bool
	WebhookUrl string
	Token      string
	Channel    string
}

// Configured says whether the job has anywhere to post, which a token without its
// channel is not.
func (c Config) Configured() bool {
	return c.Enabled && (c.app() || c.WebhookUrl != "")
}

func (c Config) app() bool {
	return c.Token != "" && c.Channel != ""
}

// Poster sends the text of one message.
type Poster interface {
	Post(ctx context.Context, text string) error
}

// Dials only when a message is actually going to be sent, so a job that never sends
// one never needs credentials that parse.
type PosterFactory func(config Config) (Poster, error)

// NewPoster posts through the app once it has its token and its channel, and through
// the webhook otherwise, so each message is posted once.
func NewPoster(config Config) (Poster, error) {
	client := &http.Client{Timeout: 10 * time.Second}
	if config.app() {
		return newApp(config, client, postMessageUrl)
	}

	return newWebhook(config, client)
}

type app struct {
	token   string
	channel string
	url     string
	client  *http.Client
}

func newApp(config Config, client *http.Client, endpoint string) (Poster, error) {
	if !strings.HasPrefix(config.Token, "xoxb-") {
		return nil, errors.New("the Slack token is not the bot token of an app")
	}

	if !channelId.MatchString(config.Channel) {
		return nil, errors.New("the Slack channel is not a channel ID")
	}

	return &app{token: config.Token, channel: config.Channel, url: endpoint, client: client}, nil
}

func (a *app) Post(ctx context.Context, text string) error {
	body, err := json.Marshal(struct {
		Channel string `json:"channel"`
		Text    string `json:"text"`
	}{Channel: a.channel, Text: text})
	if err != nil {
		return fmt.Errorf("encode the Slack message: %w", err)
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, a.url, bytes.NewReader(body))
	if err != nil {
		return errors.New("the Slack API URL is not usable")
	}
	request.Header.Set("Content-Type", "application/json; charset=utf-8")
	request.Header.Set("Authorization", "Bearer "+a.token)

	data, err := send(a.client, request)
	if err != nil {
		return err
	}

	// the Web API answers a refused message with status 200 as well.
	var answer struct {
		Ok    bool   `json:"ok"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(data, &answer); err != nil {
		return errors.New("Slack answered with a body that is not readable")
	}

	if !answer.Ok {
		if errorCode.MatchString(answer.Error) {
			return fmt.Errorf("Slack refused the message: %s", answer.Error)
		}

		return errors.New("Slack refused the message")
	}

	return nil
}

type webhook struct {
	url    string
	client *http.Client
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

	_, err = send(w.client, request)

	return err
}

// send makes the request and reads at most 64 KiB of what Slack answers, which only a
// successful status hands back.
func send(client *http.Client, request *http.Request) ([]byte, error) {
	response, err := client.Do(request)
	if err != nil {
		// the error of a request names its URL, which is the credential of a webhook.
		if failure := (*url.Error)(nil); errors.As(err, &failure) && failure.Timeout() {
			return nil, errors.New("Slack did not answer in time")
		}

		return nil, errors.New("the connection to Slack failed")
	}
	defer response.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(response.Body, 1<<16))

	if response.StatusCode < 200 || response.StatusCode > 299 {
		return nil, fmt.Errorf("Slack answered with status %d", response.StatusCode)
	}

	return data, nil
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
