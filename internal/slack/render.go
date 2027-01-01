package slack

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode"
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
	// the names of Changes a message shows in all, and the characters of each, which keep
	// even one name of escaped markup with its action within a section.
	changesMax = 20
	nameMax    = 500
	sectionMax = 3000
)

type Link struct {
	Label string
	URL   string
}

// ChangeGroup is the resources a plan changes in one way.
type ChangeGroup struct {
	// the lower-case action, such as "update".
	Action string
	// the full name of each resource, such as "aws_s3_bucket.logs".
	Names []string
}

// Message is what a channel is told of a plan or its apply, in plain text that this
// package makes safe.
type Message struct {
	Title   string
	Context string
	// the counts of the plan without their label, such as "create: 1, delete: 2".
	Resources string
	// names what Resources counts when it is not resources, such as "Files".
	ResourcesLabel string
	Components     string
	// what there is to say of a plan without counts.
	Note string
	// the resources the plan changes by action, of which only the first names are shown,
	// in place of the Resources row of the attachment.
	Changes  []ChangeGroup
	Links    []Link
	Job      Link
	Pipeline Link
	// the job that deploys the plan, a button after those of the pipeline and the job.
	DeployJob Link
	// the merge request that carries the changes, the last of the buttons.
	MergeRequest Link
	// whether the plan deletes or replaces anything.
	Destructive bool
	// whether the apply of the plan failed, which wins over Succeeded.
	Failed bool
	// whether the apply of the plan succeeded.
	Succeeded bool
	// the timestamp of the message this one replies to in its thread, or empty to post
	// to the channel itself.
	ThreadTS string
	// the timestamp of the message of the app this one replaces through chat.update,
	// which a reply or a webhook can not do.
	UpdateTS string
}

type payload struct {
	Channel     string                   `json:"channel,omitempty"`
	ThreadTS    string                   `json:"thread_ts,omitempty"`
	TS          string                   `json:"ts,omitempty"`
	Text        string                   `json:"text"`
	Blocks      clientslack.Blocks       `json:"blocks"`
	Attachments []clientslack.Attachment `json:"attachments"`
	// chat.update takes neither, and keeps what the message was posted with.
	UnfurlLinks *bool `json:"unfurl_links,omitempty"`
	UnfurlMedia *bool `json:"unfurl_media,omitempty"`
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

	groups, changes := m.changes()
	resourceLabel, componentLabel := cmp.Or(m.ResourcesLabel, "Resources"), "Components"
	if m.Failed {
		resourceLabel, componentLabel = "Planned resources", "Planned components"
	}
	for _, count := range []struct {
		label string
		value string
		// whether the list of changes shows the count in place of the row.
		hidden bool
	}{
		{label: resourceLabel, value: clip(m.Resources, detailMax), hidden: len(groups) > 0},
		{label: componentLabel, value: clip(m.Components, detailMax)},
	} {
		if count.value == "" {
			continue
		}

		fallback = append(fallback, count.label+": "+escape(count.value))
		if count.hidden {
			continue
		}
		details = append(details, clientslack.NewSectionBlock(nil, []*clientslack.TextBlockObject{
			markdown("*" + count.label + "*"),
			plain(count.value),
		}, nil))
	}

	details = append(details, groups...)

	if note := clip(m.Note, detailMax); note != "" {
		fallback = append(fallback, escape(note))
		details = append(details, clientslack.NewSectionBlock(plain(note), nil, nil))
	}

	text := strings.Join(fallback, "\n")
	if utf8.RuneCountInString(text) > fallbackMax {
		text = clip(text, fallbackMax)
	}
	if changes != "" {
		if list := "Changes:\n" + escape(changes); utf8.RuneCountInString(text)+utf8.RuneCountInString(list) < fallbackMax {
			text += "\n" + list
		}
	}
	// the pipeline and the jobs are each a button only when each is a safe link.
	var buttons []clientslack.BlockElement
	for _, target := range []struct {
		id   string
		link Link
	}{
		{id: "open_pipeline", link: m.Pipeline},
		{id: "open_job", link: m.Job},
		{id: "open_deploy_job", link: m.DeployJob},
		{id: "open_merge_request", link: m.MergeRequest},
	} {
		markup := link(target.link.URL, target.link.Label)
		if markup == "" {
			continue
		}
		if utf8.RuneCountInString(text)+utf8.RuneCountInString(markup) < fallbackMax {
			text += "\n" + markup
		}
		buttons = append(buttons, clientslack.NewButtonBlockElement(target.id, "", plain(clip(target.link.Label, labelMax))).WithURL(target.link.URL))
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
	if len(buttons) > 0 {
		details = append(details, clientslack.NewActionBlock("", buttons...))
	}

	var unfurl *bool
	if m.UpdateTS == "" {
		unfurl = new(false)
	}

	body, err := json.Marshal(payload{
		Channel:  channel,
		ThreadTS: m.ThreadTS,
		TS:       m.UpdateTS,
		// Slack shows the text as the body of a message without top-level blocks, so the
		// title is one of them and the text stays what notifications and screen readers use.
		Text:        text,
		Blocks:      clientslack.Blocks{BlockSet: []clientslack.Block{clientslack.NewHeaderBlock(plain(title))}},
		Attachments: []clientslack.Attachment{{Color: m.color(), Fallback: text, Blocks: clientslack.Blocks{BlockSet: details}}},
		UnfurlLinks: unfurl,
		UnfurlMedia: unfurl,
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
	case m.Succeeded:
		return colorSucceeded
	case m.Destructive:
		return colorDestructive
	case m.Resources != "" || m.Components != "":
		return colorChanged
	default:
		return colorUnchanged
	}
}

// changes writes a section for each action of Changes, a bold subhead that counts its
// non-blank names over a code block of the first of them, and a line that counts the
// names it leaves out, with the same in plain text for the fallback, before escaping.
func (m Message) changes() ([]clientslack.Block, string) {
	var blocks []clientslack.Block
	var lines []string
	shown, omitted := 0, 0
	for _, group := range m.Changes {
		var names []string
		for _, name := range group.Names {
			if name = clip(name, nameMax); name != "" {
				names = append(names, name)
			}
		}
		if len(names) == 0 {
			continue
		}

		head := fmt.Sprintf("%s (%d)", action(group.Action), len(names))
		// the subhead, both fences and their line breaks.
		size := utf8.RuneCountInString(escape(head)) + 10
		var listed, raw []string
		for _, name := range names {
			// no run of backticks in a name can end the code block early.
			quoted := strings.ReplaceAll(escape(name), "`", "ˋ")
			if shown >= changesMax || size+utf8.RuneCountInString(quoted)+1 > sectionMax {
				omitted++
				continue
			}
			listed = append(listed, quoted)
			raw = append(raw, name)
			size += utf8.RuneCountInString(quoted) + 1
			shown++
		}
		if len(listed) == 0 {
			blocks = append(blocks, clientslack.NewSectionBlock(markdown("*"+escape(head)+"*"), nil, nil))
			lines = append(lines, head)
			continue
		}

		blocks = append(blocks, clientslack.NewSectionBlock(markdown("*"+escape(head)+"*\n```\n"+strings.Join(listed, "\n")+"\n```"), nil, nil))
		lines = append(lines, head)
		lines = append(lines, raw...)
	}
	if omitted > 0 && len(blocks) > 0 {
		more := fmt.Sprintf("… and %d more", omitted)
		blocks = append(blocks, clientslack.NewContextBlock("", plain(more)))
		lines = append(lines, more)
	}

	return blocks, strings.Join(lines, "\n")
}

// action writes a lower-case action as a subhead, such as "Update", without the markup
// that would end its bold early, before escaping.
func action(text string) string {
	text = strings.Map(func(r rune) rune {
		if strings.ContainsRune("*_~`", r) {
			return -1
		}
		return r
	}, clip(text, labelMax))
	text = strings.TrimSpace(text)
	if text == "" {
		return "Change"
	}
	first, size := utf8.DecodeRuneInString(text)

	return string(unicode.ToUpper(first)) + text[size:]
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
