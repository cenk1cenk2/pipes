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

const (
	apiUrl      = "https://slack.com/api/"
	postMessage = "chat.postMessage"
	update      = "chat.update"
)

var (
	channelId = regexp.MustCompile(`^[CDG][A-Z0-9]+$`)
	// the error codes of the Web API, the only part of an answer a failure names.
	errorCode = regexp.MustCompile(`^[a-z_]{1,64}$`)
	messageTs = regexp.MustCompile(`^[0-9]+\.[0-9]+$`)
)

// Config is whether a job posts to Slack, and where: a channel through the bot token of
// a Slack app, or else an incoming webhook.
type Config struct {
	Enabled     bool
	WebhookUrl  string
	Token       string
	Channel     string
	ProjectPath string
	ProjectUrl  string
	// what the runner says of the pipeline, which decides whether it is one to post for.
	PipelineSource string
	RefProtected   bool
	// the pipeline that triggered a child pipeline, which only names what GitLab is asked
	// about: the variable is passed on by a trigger job, not set by the runner.
	ParentPipelineId string
}

// Configured says whether the job has anywhere to post, which a token without its
// channel is not.
func (c Config) Configured() bool {
	return c.Enabled && (c.HasApp() || c.WebhookUrl != "")
}

func (c Config) HasApp() bool {
	return c.Token != "" && c.Channel != ""
}

// Adapter posts messages to the one channel its configuration names.
type Adapter interface {
	// Send posts the message, or updates the one its UpdateTS names, and returns the
	// timestamp a reply names as its thread, which is empty for a webhook, since Slack
	// does not tell it.
	Send(ctx context.Context, message Message) (string, error)
}

// NewAdapter posts through the app once it has its token and its channel, and through
// the webhook otherwise, so each message is posted once.
func NewAdapter(config Config) (Adapter, error) {
	client := &http.Client{Timeout: 10 * time.Second}
	if config.HasApp() {
		return newApp(config, client, apiUrl)
	}

	return newWebhook(config, client)
}

type app struct {
	token   string
	channel string
	url     string
	client  *http.Client
}

// newApp calls the methods of the Web API under the given URL, which ends with a slash.
func newApp(config Config, client *http.Client, endpoint string) (Adapter, error) {
	if !strings.HasPrefix(config.Token, "xoxb-") {
		return nil, errors.New("the Slack token is not the bot token of an app")
	}

	if !channelId.MatchString(config.Channel) {
		return nil, errors.New("the Slack channel is not a channel ID")
	}

	return &app{token: config.Token, channel: config.Channel, url: endpoint, client: client}, nil
}

func (a *app) Send(ctx context.Context, message Message) (string, error) {
	if message.ThreadTS != "" && !messageTs.MatchString(message.ThreadTS) {
		return "", errors.New("the Slack thread is not a message timestamp")
	}

	if message.UpdateTS != "" && !messageTs.MatchString(message.UpdateTS) {
		return "", errors.New("the Slack message to update is not a message timestamp")
	}

	if message.UpdateTS != "" && message.ThreadTS != "" {
		return "", errors.New("a Slack message can not be updated and posted as a reply at once")
	}

	method := postMessage
	if message.UpdateTS != "" {
		method = update
	}

	body, err := message.encode(a.channel)
	if err != nil {
		return "", err
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, a.url+method, bytes.NewReader(body))
	if err != nil {
		return "", errors.New("the Slack API URL is not usable")
	}
	request.Header.Set("Content-Type", "application/json; charset=utf-8")
	request.Header.Set("Authorization", "Bearer "+a.token)

	data, err := send(a.client, request)
	if err != nil {
		return "", err
	}

	// the Web API answers a refused message with status 200 as well.
	var answer struct {
		Ok      bool   `json:"ok"`
		Error   string `json:"error"`
		Ts      string `json:"ts"`
		Message struct {
			ThreadTs string `json:"thread_ts"`
		} `json:"message"`
	}
	if err := json.Unmarshal(data, &answer); err != nil {
		return "", errors.New("Slack answered with a body that is not readable")
	}

	if !answer.Ok {
		if errorCode.MatchString(answer.Error) {
			return "", fmt.Errorf("Slack refused the message: %s", answer.Error)
		}

		return "", errors.New("Slack refused the message")
	}

	if message.UpdateTS != "" && answer.Ts != message.UpdateTS {
		return "", errors.New("Slack updated another message than the one it was asked to")
	}

	// Slack posts a reply to a deleted message to the channel and still answers ok.
	if message.ThreadTS != "" && answer.Message.ThreadTs != message.ThreadTS {
		return "", errors.New("Slack posted the reply outside of its thread")
	}

	if !messageTs.MatchString(answer.Ts) {
		return "", errors.New("Slack posted the message without a usable timestamp")
	}

	return answer.Ts, nil
}

type webhook struct {
	url    string
	client *http.Client
}

func newWebhook(config Config, client *http.Client) (Adapter, error) {
	parsed, err := url.Parse(config.WebhookUrl)
	if config.WebhookUrl == "" || err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return nil, errors.New("the Slack webhook URL is not an https URL")
	}

	return &webhook{url: config.WebhookUrl, client: client}, nil
}

func (w *webhook) Send(ctx context.Context, message Message) (string, error) {
	if message.ThreadTS != "" {
		return "", errors.New("a Slack webhook can not reply to a message")
	}

	if message.UpdateTS != "" {
		return "", errors.New("a Slack webhook can not update a message")
	}

	body, err := message.encode("")
	if err != nil {
		return "", err
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, w.url, bytes.NewReader(body))
	if err != nil {
		return "", errors.New("the Slack webhook URL is not usable")
	}
	request.Header.Set("Content-Type", "application/json")

	_, err = send(w.client, request)

	return "", err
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
