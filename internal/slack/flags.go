package slack

import (
	"cmp"

	"github.com/urfave/cli/v3"
)

//revive:disable:line-length-limit

const (
	CategorySlackReport = "Slack Report"
)

// Options is what the Slack report flags are built onto.
type Options struct {
	Destination *Config
	// what enabling the report posts, for a pipe that reports something other than a plan.
	Usage string
}

func NewFlags(opts Options) []cli.Flag {
	return []cli.Flag{
		&cli.BoolFlag{
			Category: CategorySlackReport,
			Name:     "slack-report.enabled",
			Sources: cli.NewValueSourceChain(
				cli.EnvVar("SLACK_REPORT_ENABLED"),
			),
			Usage: cmp.Or(
				opts.Usage,
				"Update the Slack message with the deployment outcome and keep planned resources and apply attempts in its thread after a merge to the protected default branch. Requires GitLab API access. For child pipelines, pass CI_PARENT_PIPELINE_ID from the push pipeline's trigger job. Webhooks only post plan counts.",
			),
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
			Category:    CategorySlackReport,
			Name:        "slack-report.project-path",
			Sources:     cli.NewValueSourceChain(cli.EnvVar("CI_PROJECT_PATH")),
			Usage:       "GitLab project path to identify the repository in Slack reports.",
			Hidden:      true,
			Destination: &opts.Destination.ProjectPath,
		},

		&cli.StringFlag{
			Category:    CategorySlackReport,
			Name:        "slack-report.project-url",
			Sources:     cli.NewValueSourceChain(cli.EnvVar("CI_PROJECT_URL")),
			Usage:       "GitLab project URL for the repository link in Slack reports.",
			Hidden:      true,
			Destination: &opts.Destination.ProjectUrl,
		},

		&cli.StringFlag{
			Category: CategorySlackReport,
			Name:     "slack-report.pipeline-source",
			Sources: cli.NewValueSourceChain(
				cli.EnvVar("CI_PIPELINE_SOURCE"),
			),
			Usage:       "GitLab CI pipeline source, since only push pipelines and their child pipelines post the plan counts.",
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

		&cli.StringFlag{
			Category: CategorySlackReport,
			Name:     "slack-report.parent-pipeline-id",
			Sources: cli.NewValueSourceChain(
				cli.EnvVar("CI_PARENT_PIPELINE_ID"),
			),
			Usage:       "Id of the push pipeline that triggered a child pipeline, which GitLab is asked to confirm before the child posts the plan counts.",
			Required:    false,
			Hidden:      true,
			Value:       "",
			Destination: &opts.Destination.ParentPipelineId,
		},
	}
}
