package plan

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	. "github.com/cenk1cenk2/plumber/v7"
	"gitlab.kilic.dev/devops/pipes/internal/gitlab"
	"gitlab.kilic.dev/devops/pipes/internal/report/terraform"
	"gitlab.kilic.dev/devops/pipes/internal/shell"
	"gitlab.kilic.dev/devops/pipes/internal/slack"
	"gitlab.kilic.dev/devops/pipes/terraform/setup"
	"gitlab.kilic.dev/devops/pipes/terraform/state"
)

// The state name only means something once it has been set away from its default,
// which most backends never do.
func terraformStateName() string {
	if name := state.P.State.Name; name != "default" {
		return name
	}

	return ""
}

// Only the values that actually vary between concurrent plan jobs on one merge
// request belong in the marker, since anything else changes the identifier for every
// consumer without disambiguating anything.
func terraformReportDiscriminators() []string {
	discriminators := []string{}

	if name := terraformStateName(); name != "" {
		discriminators = append(discriminators, name)
	}

	if cwd := setup.C.Cwd; cwd != "" && cwd != "." {
		discriminators = append(discriminators, cwd)
	}

	return discriminators
}

// ReportSource reads the saved plan back out, for the plan that saved it and the apply
// that applies it alike.
func ReportSource(p Pipe) terraform.Source {
	metadata := p.ReportMetadata
	metadata.Target = terraformStateName()
	metadata.Cwd = setup.C.Cwd

	// terraform show reads the plan back out of the file terraform plan wrote, so
	// without one there is nothing to summarize.
	summaryOutput := p.Summary.Output
	if p.Plan.Output == "" {
		summaryOutput = ""
	}

	return terraform.Source{
		Read: func(ctx context.Context, t *Task) (terraform.Report, error) {
			if p.Plan.Output == "" {
				return terraform.Report{}, fmt.Errorf("terraform plan output is required for the plan report")
			}

			var output string

			show := t.CreateCommand(
				"terraform",
				"show",
				"-json",
				p.Plan.Output,
			).
				SetDir(setup.C.Cwd).
				AppendEnvironment(setup.C.Env).
				SetLogLevel(LogLevelTrace, LogLevelWarn, LogLevelDebug).
				CaptureStdout(&output)

			if err := show.Run(ctx); err != nil {
				return terraform.Report{}, err
			}

			return parseTerraformShowPlan([]byte(output), metadata)
		},
		Summary:        terraform.Summarize,
		SummaryOutput:  summaryOutput,
		PlanOutput:     p.Plan.Output,
		Cwd:            setup.C.Cwd,
		MergeRequest:   p.MergeRequestReport,
		Slack:          p.SlackReport,
		GitLabAdapter:  gitlab.NewReportAdapter,
		SlackAdapter:   slack.NewAdapter,
		Discriminators: terraformReportDiscriminators,
		Metadata:       metadata,
		Labels:         reportLabels,
		Log:            p.ReportLog,
	}
}

func plan(tl *TaskList) *Task {
	return tl.CreateTask("plan").
		Set(func(_ context.Context, t *Task) error {
			t.CreateCommand(
				"terraform",
				"plan",
				"-input=false",
			).
				Set(func(_ context.Context, c *Command) error {
					if P.Plan.Output != "" {
						c.AppendArgs(fmt.Sprintf("-out=%s", P.Plan.Output))
					}

					if P.Plan.Args != "" {
						args, err := shell.Split(P.Plan.Args)
						if err != nil {
							return err
						}

						c.AppendArgs(args...)
					}

					if P.Plan.PreviewForMergeRequests && P.Plan.PipelineSource == "merge_request_event" {
						c.AppendArgs("-lock=false")
					}

					return nil
				}).
				SetDir(setup.C.Cwd).
				AppendEnvironment(setup.C.Env).
				AddSelfToTheTask()

			return nil
		}).
		ShouldRunAfter(func(ctx context.Context, t *Task) error {
			return t.RunCommandJobAsJobSequence(ctx)
		})
}

func cleanup(tl *TaskList) *Task {
	return tl.CreateTask("cleanup").
		ShouldDisable(func(t *Task) bool {
			if !P.Plan.PreviewForMergeRequests || P.Plan.PipelineSource != "merge_request_event" {
				return true
			}

			if P.Plan.Output == "" {
				return true
			}

			return false
		}).
		Set(func(_ context.Context, t *Task) error {
			output := P.Plan.Output
			if !filepath.IsAbs(output) {
				output = filepath.Join(setup.C.Cwd, output)
			}

			if err := os.Remove(output); err != nil {
				return fmt.Errorf("remove Terraform plan file %s: %w", output, err)
			}

			t.Log.Info(fmt.Sprintf("Removed Terraform plan file: %s", output))

			return nil
		})
}
