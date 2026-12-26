package preview

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	. "github.com/cenk1cenk2/plumber/v7"
	"gitlab.kilic.dev/devops/pipes/internal/gitlab"
	"gitlab.kilic.dev/devops/pipes/internal/report/terraform"
	"gitlab.kilic.dev/devops/pipes/internal/slack"
	"gitlab.kilic.dev/devops/pipes/pulumi/setup"
	"gitlab.kilic.dev/devops/pipes/pulumi/stack"
)

// Only the values that actually vary between concurrent preview jobs on one merge
// request belong in the marker, since anything else changes the identifier for every
// consumer without disambiguating anything.
func pulumiReportDiscriminators() []string {
	discriminators := []string{stack.P.Stack}

	if cwd := setup.C.Cwd; cwd != "" && cwd != "." {
		discriminators = append(discriminators, cwd)
	}

	return discriminators
}

// ReportSource reads the saved plan back out, for the preview that saved it and the up
// that applies it alike.
func ReportSource(p Pipe) terraform.Source {
	metadata := p.ReportMetadata
	metadata.Target = stack.P.Stack
	metadata.Cwd = setup.C.Cwd

	return terraform.Source{
		Read: func(ctx context.Context, t *Task) (terraform.Report, error) {
			planPath := p.Plan
			if !filepath.IsAbs(planPath) {
				planPath = filepath.Join(setup.C.Cwd, planPath)
			}

			data, err := os.ReadFile(planPath)
			if err != nil {
				return terraform.Report{}, fmt.Errorf("read Pulumi plan file %s: %w", planPath, err)
			}

			return parsePulumiPlanReport(data, readStackState(ctx, t), metadata)
		},
		Summary:        terraform.Summarize,
		SummaryOutput:  p.Summary.Output,
		Cwd:            setup.C.Cwd,
		MergeRequest:   p.MergeRequestReport,
		Notes:          gitlab.NewNotes,
		MergeRequests:  gitlab.NewMergeRequests,
		Discriminators: pulumiReportDiscriminators,
		Metadata:       metadata,
		Labels:         reportLabels,
		Log:            p.ReportLog,
		Destinations: []terraform.Destination{
			terraform.GitLabDestination{},
			terraform.SlackDestination{Config: p.SlackReport, Posters: slack.NewPoster},
		},
	}
}

// The state is what turns a change into a comparison, but a report that only shows
// what the plan carries beats no report, so failing to read it does not fail the job.
func readStackState(ctx context.Context, t *Task) map[string]stateResource {
	data, err := exportStackState(ctx, setup.C.Cwd, stack.P.Stack)
	if err == nil {
		var state map[string]stateResource
		if state, err = parseStackState(data); err == nil {
			return state
		}
	}

	t.Log.Warn(fmt.Sprintf("Reporting only the values the plan carries, since the stack state is not readable: %s", err))

	return nil
}

func plan(tl *TaskList) *Task {
	return tl.CreateTask("plan").
		Set(func(_ context.Context, t *Task) error {
			t.CreateCommand(
				"pulumi",
				"preview",
				"--non-interactive",
				"--diff",
				"--save-plan",
				P.Plan,
			).
				SetDir(setup.C.Cwd).
				AddSelfToTheTask()

			return nil
		}).
		ShouldRunAfter(func(ctx context.Context, t *Task) error {
			return t.RunCommandJobAsJobSequence(ctx)
		})
}
