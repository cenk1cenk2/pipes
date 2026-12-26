package up

import (
	"context"

	. "github.com/cenk1cenk2/plumber/v7"
	"gitlab.kilic.dev/devops/pipes/internal/gitlab"
	"gitlab.kilic.dev/devops/pipes/internal/report/terraform"
	"gitlab.kilic.dev/devops/pipes/internal/slack"
	"gitlab.kilic.dev/devops/pipes/pulumi/preview"
)

type (
	Pipe struct {
		Plan               string
		MergeRequestReport gitlab.MergeRequestReportConfig
		ReportMetadata     terraform.Metadata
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
			mergeRequest := P.MergeRequestReport.MergeRequestIid
			if !P.MergeRequestReport.Enabled {
				P.MergeRequestReport.MergeRequestIid = 0
			}

			if err := p.Validate(P); err != nil {
				return err
			}

			// the validation is told of no merge request while its report is off, but the pipeline still is of one.
			P.MergeRequestReport.MergeRequestIid = mergeRequest
			C.Report = terraform.NewReporting(preview.ReportSource(preview.Pipe{
				Plan:               P.Plan,
				MergeRequestReport: P.MergeRequestReport,
				ReportMetadata:     P.ReportMetadata,
				SlackReport:        P.SlackReport,
			}))

			return nil
		}).
		Set(func(tl *TaskList) Job {
			return JobSequence(
				up(tl).Job(),
			)
		})
}
