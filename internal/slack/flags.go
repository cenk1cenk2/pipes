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
			Usage:       "Post the counts of the plan to Slack, without any resource or value.",
			Required:    false,
			Value:       false,
			Destination: &opts.Destination.Enabled,
		},

		&cli.StringFlag{
			Category: CategorySlackReport,
			Name:     "slack-report.webhook-url",
			Sources: cli.NewValueSourceChain(
				cli.EnvVar("SLACK_REPORT_WEBHOOK_URL"),
			),
			Usage:       "Slack incoming webhook URL to post the plan counts to, which is a secret.",
			Required:    false,
			Value:       "",
			Destination: &opts.Destination.WebhookUrl,
		},
	}
}
