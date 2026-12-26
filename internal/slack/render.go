package slack

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"

	clientslack "github.com/slack-go/slack"
)

const (
	colorSucceeded   = "#2eb886"
	colorFailed      = "#a30200"
	colorDestructive = "#daa038"
	colorChanged     = "#439fe0"
	colorUnchanged   = "#9e9e9e"

	// Slack refuses a longer header.
	titleMax    = 150
	detailMax   = 500
	urlMax      = 1500
	labelMax    = 75
	fallbackMax = 4000
)

type Link struct {
	Label string
	URL   string
}

// Message is what a channel is told of a plan or its apply, in plain text that this
// package makes safe.
type Message struct {
	Title   string
	Context string
	// the counts of the plan without their label, such as "create: 1, delete: 2".
	Resources  string
	Components string
	// what there is to say of a plan without counts.
	Note  string
	Links []Link
	Job   Link
	// whether the plan deletes or replaces anything.
	Destructive bool
	// whether the apply of the plan failed.
	Failed bool
	// the timestamp of the plan whose apply the message tells, which it replies to, or
	// empty to post a plan to the channel itself.
	ThreadTS string
}

type payload struct {
	Channel     string                   `json:"channel,omitempty"`
	ThreadTS    string                   `json:"thread_ts,omitempty"`
	Text        string                   `json:"text"`
	Blocks      clientslack.Blocks       `json:"blocks"`
	Attachments []clientslack.Attachment `json:"attachments"`
	UnfurlLinks bool                     `json:"unfurl_links"`
	UnfurlMedia bool                     `json:"unfurl_media"`
}

// encode uses encoding/json, since the omitempty tags of slack-go mean something else
// to encoding/json/v2. The channel is empty for a webhook, which has its own.
func (m Message) encode(channel string) ([]byte, error) {
	title := clip(m.Title, titleMax)
	fallback := []string{escape(title)}
	details := []clientslack.Block{}

	if context := clip(m.Context, detailMax); context != "" {
		fallback = append(fallback, escape(context))
		details = append(details, clientslack.NewContextBlock("", plain(context)))
	}

	for _, count := range []struct {
		label string
		value string
	}{
		{label: "Resources", value: clip(m.Resources, detailMax)},
		{label: "Components", value: clip(m.Components, detailMax)},
	} {
		if count.value == "" {
			continue
		}

		fallback = append(fallback, count.label+": "+escape(count.value))
		details = append(details, clientslack.NewSectionBlock(nil, []*clientslack.TextBlockObject{
			markdown("*" + count.label + "*"),
			plain(count.value),
		}, nil))
	}

	if note := clip(m.Note, detailMax); note != "" {
		fallback = append(fallback, escape(note))
		details = append(details, clientslack.NewSectionBlock(plain(note), nil, nil))
	}

	text := strings.Join(fallback, "\n")
	if utf8.RuneCountInString(text) > fallbackMax {
		text = clip(text, fallbackMax)
	}
	job := link(m.Job.URL, m.Job.Label)
	if job != "" && utf8.RuneCountInString(text)+utf8.RuneCountInString(job) < fallbackMax {
		text += "\n" + job
	}
	var links []string
	remaining := 3000
	for _, item := range m.Links {
		target := link(item.URL, item.Label)
		if target == "" || utf8.RuneCountInString(target) > remaining {
			continue
		}
		links = append(links, target)
		remaining -= utf8.RuneCountInString(target) + 3
	}
	if len(links) > 0 {
		row := strings.Join(links, " · ")
		if utf8.RuneCountInString(text)+utf8.RuneCountInString(row) < fallbackMax {
			text += "\n" + row
		}
		details = append(details, clientslack.NewSectionBlock(markdown(row), nil, nil))
	}
	if job != "" {
		button := clientslack.NewButtonBlockElement("open_job", "", plain(clip(m.Job.Label, labelMax))).WithURL(m.Job.URL)
		details = append(details, clientslack.NewActionBlock("", button))
	}

	body, err := json.Marshal(payload{
		Channel:  channel,
		ThreadTS: m.ThreadTS,
		// Slack shows the text as the body of a message without top-level blocks, so the
		// title is one of them and the text stays what notifications and screen readers use.
		Text:        text,
		Blocks:      clientslack.Blocks{BlockSet: []clientslack.Block{clientslack.NewHeaderBlock(plain(title))}},
		Attachments: []clientslack.Attachment{{Color: m.color(), Fallback: text, Blocks: clientslack.Blocks{BlockSet: details}}},
	})
	if err != nil {
		return nil, errors.New("the Slack message can not be encoded")
	}

	return body, nil
}

func (m Message) color() string {
	switch {
	case m.Failed:
		return colorFailed
	case m.ThreadTS != "":
		return colorSucceeded
	case m.Destructive:
		return colorDestructive
	case m.Resources != "" || m.Components != "":
		return colorChanged
	default:
		return colorUnchanged
	}
}

// Slack reads no markup, mention or link in a plain text object.
func plain(text string) *clientslack.TextBlockObject {
	return clientslack.NewTextBlockObject(clientslack.PlainTextType, text, false, false)
}

func markdown(text string) *clientslack.TextBlockObject {
	return clientslack.NewTextBlockObject(clientslack.MarkdownType, text, false, true)
}

// clip puts the text on one line of at most the given number of characters.
func clip(text string, limit int) string {
	text = strings.Join(strings.Fields(text), " ")
	if utf8.RuneCountInString(text) <= limit {
		return text
	}

	return string([]rune(text)[:limit-1]) + "…"
}

// escape keeps text from reading as Slack markup, such as a mention or a link.
func escape(text string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(text)
}

// link writes a link to an http or https URL, or nothing for anything else, since a URL
// that carries markup characters would end the link early.
func link(target string, label string) string {
	label = clip(label, labelMax)
	parsed, err := url.Parse(target)
	if err != nil || label == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" || parsed.User != nil ||
		strings.ContainsAny(target, "<>| \t\r\n") || utf8.RuneCountInString(target) > urlMax {
		return ""
	}

	return fmt.Sprintf("<%s|%s>", escape(target), strings.ReplaceAll(escape(label), "|", "¦"))
}
