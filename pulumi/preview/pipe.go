package preview

import (
	"context"

	. "github.com/cenk1cenk2/plumber/v7"
	"gitlab.kilic.dev/devops/pipes/internal/gitlab"
	"gitlab.kilic.dev/devops/pipes/internal/report/terraform"
	"gitlab.kilic.dev/devops/pipes/internal/slack"
	"gitlab.kilic.dev/devops/pipes/pulumi/plugins"
)

type (
	Summary struct {
		Output string
	}

	Pipe struct {
		Plan string
		Summary
		MergeRequestReport gitlab.MergeRequestReportConfig
		ReportMetadata     terraform.Metadata
		ReportLog          terraform.LogConfig
		SlackReport        slack.Config
	}

	Ctx struct {
		Report terraform.Reporting
	}
)

var TL = TaskList{}

var P = &Pipe{}
var C = &Ctx{}

func New(p *Plumber) *TaskList {
	return TL.New(p).
		SetRuntimeDepth(3).
		ShouldRunBefore(func(_ context.Context, tl *TaskList) error {
			if P.MergeRequestReport.Enabled && P.MergeRequestReport.Token == "" {
				tl.Log.Debug("Skipping the GitLab report, since no GitLab token is set.")

				P.MergeRequestReport.Enabled = false
			}

			mergeRequest := P.MergeRequestReport.MergeRequestIid
			if !P.MergeRequestReport.Enabled {
				P.MergeRequestReport.MergeRequestIid = 0
			}

			if err := p.Validate(P); err != nil {
				return err
			}

			// the validation is told of no merge request while its report is off, but the pipeline still is of one.
			P.MergeRequestReport.MergeRequestIid = mergeRequest
			C.Report = terraform.NewReporting(ReportSource(*P))

			return nil
		}).
		Set(func(tl *TaskList) Job {
			return JobSequence(
				plan(tl).Job(),
				plugins.Prune(tl).Job(),
				terraform.ReportTask(tl, &C.Report).Job(),
			)
		})
}
