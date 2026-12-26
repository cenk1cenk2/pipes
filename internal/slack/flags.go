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
			Usage:       "Post plan counts and threaded deployment results to Slack after a merge to the protected default branch. Requires GitLab API access. Webhooks only post plans.",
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
			Usage:       "Secret incoming webhook URL for plan summaries only. Used when no bot token and channel are configured.",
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
			Usage:       "Secret Slack bot token (xoxb) with chat:write for plan summaries and threaded deployment results.",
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
			Usage:       "Slack channel ID for plan summaries and deployment replies, such as C0123456789. Use the same channel in both jobs.",
			Required:    false,
			Value:       "",
			Destination: &opts.Destination.Channel,
		},

		// the runner exports these, so they are hidden instead of offered as settings.
		&cli.StringFlag{
			Category: CategorySlackReport,
			Name:     "slack-report.pipeline-source",
			Sources: cli.NewValueSourceChain(
				cli.EnvVar("CI_PIPELINE_SOURCE"),
			),
			Usage:       "GitLab CI pipeline source, since only push pipelines post the plan counts.",
			Required:    false,
			Hidden:      true,
			Value:       "",
			Destination: &opts.Destination.PipelineSource,
		},

		&cli.BoolFlag{
			Category: CategorySlackReport,
			Name:     "slack-report.ref-protected",
			Sources: cli.NewValueSourceChain(
				cli.EnvVar("CI_COMMIT_REF_PROTECTED"),
			),
			Usage:       "Whether the ref of the pipeline is protected, since only protected refs post the plan counts.",
			Required:    false,
			Hidden:      true,
			Value:       false,
			Destination: &opts.Destination.RefProtected,
		},
	}
}
