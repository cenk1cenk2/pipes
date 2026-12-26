package plan

import (
	. "github.com/cenk1cenk2/plumber/v7"
	"github.com/urfave/cli/v3"
	"gitlab.kilic.dev/devops/pipes/internal/ci"
	"gitlab.kilic.dev/devops/pipes/internal/gitlab"
	"gitlab.kilic.dev/devops/pipes/internal/report/iac"
	"gitlab.kilic.dev/devops/pipes/internal/slack"
)

const (
	CategoryPlan = "Plan"

	// DefaultPlan is the file the plan is saved to and the apply reads it from.
	DefaultPlan = "plan"
)

//revive:disable:line-length-limit

var Flags = CombineFlags(
	[]cli.Flag{
		&cli.StringFlag{
			Category: CategoryPlan,
			Name:     "terraform.plan.output",
			Sources: cli.NewValueSourceChain(
				cli.EnvVar("TERRAFORM_PLAN_OUTPUT"),
				cli.EnvVar("TF_PLAN_CACHE"),
				cli.EnvVar("TF_APPLY_OUTPUT"),
				cli.EnvVar("TF_PLAN_OUTPUT"),
			),
			Usage:       "Output file for terraform plan.",
			Required:    false,
			Value:       DefaultPlan,
			Destination: &P.Plan.Output,
		},

		&cli.StringFlag{
			Category: CategoryPlan,
			Name:     "terraform.plan.args",
			Sources: cli.NewValueSourceChain(
				cli.EnvVar("TERRAFORM_PLAN_ARGS"),
				cli.EnvVar("TF_PLAN_ARGS"),
			),
			Usage:       "Additional arguments for terraform plan.",
			Required:    false,
			Value:       "",
			Destination: &P.Plan.Args,
		},

		&cli.BoolFlag{
			Category: CategoryPlan,
			Name:     "terraform.plan.preview-for-merge-requests",
			Sources: cli.NewValueSourceChain(
				cli.EnvVar("TERRAFORM_PLAN_PREVIEW_FOR_MERGE_REQUESTS"),
				cli.EnvVar("TF_PLAN_PREVIEW_FOR_MRS"),
			),
			Usage:       "Run merge request terraform plans as previews without state locking.",
			Required:    false,
			Value:       true,
			Destination: &P.Plan.PreviewForMergeRequests,
		},

		&cli.StringFlag{
			Category: CategoryPlan,
			Name:     "terraform.plan.pipeline-source",
			Sources: cli.NewValueSourceChain(
				cli.EnvVar("TERRAFORM_PLAN_PIPELINE_SOURCE"),
				cli.EnvVar("CI_PIPELINE_SOURCE"),
			),
			Usage:       "GitLab CI pipeline source used to detect merge request pipelines.",
			Required:    false,
			Value:       "",
			Destination: &P.Plan.PipelineSource,
		},

		&cli.StringFlag{
			Category: CategoryPlan,
			Name:     "terraform.plan.summary.output",
			Sources: cli.NewValueSourceChain(
				cli.EnvVar("TERRAFORM_PLAN_SUMMARY_OUTPUT"),
				cli.EnvVar("TERRAFORM_SUMMARY_OUTPUT"),
			),
			Usage:       "Output file for terraform plan summary. Leave empty to skip summary generation.",
			Required:    false,
			Value:       "terraform-summary.json",
			Destination: &P.Summary.Output,
		},
	},
	gitlab.NewFlags(gitlab.Options{Destination: &P.MergeRequestReport}),
	slack.NewFlags(slack.Options{Destination: &P.SlackReport}),
	ci.NewFlags(ci.Options{Destination: &P.ReportMetadata}),
	iac.NewFlags(iac.Options{Destination: &P.ReportLog}),
)
