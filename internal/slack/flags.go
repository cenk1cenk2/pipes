package slack

import (
	"github.com/urfave/cli/v3"
)

//revive:disable:line-length-limit

const (
	CategorySlackReport = "Slack Report"
)

// Options is what the Slack report flags are built onto.
type Options struct {
	Destination *Config
}

func NewFlags(opts Options) []cli.Flag {
	return []cli.Flag{
		&cli.BoolFlag{
			Category: CategorySlackReport,
			Name:     "slack-report.enabled",
			Sources: cli.NewValueSourceChain(
				cli.EnvVar("SLACK_REPORT_ENABLED"),
			),
			Usage:       "Post the counts of the plan to Slack, without any resource or value, once a Slack app token and channel or a webhook URL is set.",
			Required:    false,
			Value:       true,
			Destination: &opts.Destination.Enabled,
		},

		&cli.StringFlag{
			Category: CategorySlackReport,
			Name:     "slack-report.webhook-url",
			Sources: cli.NewValueSourceChain(
				cli.EnvVar("SLACK_REPORT_WEBHOOK_URL"),
			),
			Usage:       "Slack incoming webhook URL to post the plan counts to, which is a secret. Used only without a Slack app token and channel.",
			Required:    false,
			Value:       "",
			Destination: &opts.Destination.WebhookUrl,
		},

		&cli.StringFlag{
			Category: CategorySlackReport,
			Name:     "slack-report.token",
			Sources: cli.NewValueSourceChain(
				cli.EnvVar("SLACK_REPORT_TOKEN"),
			),
			Usage:       "Bot token (xoxb) of the Slack app with chat:write that posts the plan counts to the channel, which is a secret.",
			Required:    false,
			Value:       "",
			Destination: &opts.Destination.Token,
		},

		&cli.StringFlag{
			Category: CategorySlackReport,
			Name:     "slack-report.channel",
			Sources: cli.NewValueSourceChain(
				cli.EnvVar("SLACK_REPORT_CHANNEL"),
			),
			Usage:       "ID of the Slack channel the app posts the plan counts to, such as C0123456789.",
			Required:    false,
			Value:       "",
			Destination: &opts.Destination.Channel,
		},
	}
}
