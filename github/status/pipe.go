package status

import (
	"cmp"
	"context"
	"fmt"
	"strings"

	. "github.com/cenk1cenk2/plumber/v7"

	"gitlab.kilic.dev/devops/pipes/github/client"
)

type (
	Status struct {
		Token       string
		Project     string `validate:"required"`
		State       string `validate:"oneof=pending success failure error"`
		Sha         string `validate:"required"`
		TargetUrl   string `validate:"omitempty,url"`
		Context     string `validate:"required"`
		Description string
	}

	// Fallback is what the runner exports under the names the status flags fall back to.
	Fallback struct {
		Token     string
		State     string
		Sha       string
		TargetUrl string
	}

	Pipe struct {
		App client.Config
		Status
		Fallback Fallback
	}

	// the client lives in the context, since it is dialled only once the flags
	// carrying its address have been parsed.
	Ctx struct {
		Client     client.ApplicationClientAdapter
		Repository string
		Token      string
	}
)

var TL = TaskList{}

var P = &Pipe{}
var C = &Ctx{}

func New(p *Plumber) *TaskList {
	return TL.New(p).
		SetRuntimeDepth(3).
		ShouldRunBefore(func(_ context.Context, tl *TaskList) error {
			// an empty variable still sets its flag, which would hide the value the
			// runner exports under the name the flag falls back to.
			P.Status.Token = cmp.Or(P.Status.Token, P.Fallback.Token)
			P.Status.State = cmp.Or(P.Status.State, P.Fallback.State)
			P.Status.Sha = cmp.Or(P.Status.Sha, P.Fallback.Sha)
			P.Status.TargetUrl = cmp.Or(P.Status.TargetUrl, P.Fallback.TargetUrl)

			p.AppendSecrets(P.Status.Token)

			if err := p.Validate(P); err != nil {
				return err
			}

			if P.Status.Token == "" && !P.App.Enabled() {
				return fmt.Errorf("Either a GitHub token or the GitHub App credentials are required to post a status.")
			}

			owner, repository, ok := strings.Cut(P.Status.Project, "/")

			if !ok || owner == "" || repository == "" || strings.Contains(repository, "/") {
				return fmt.Errorf("Project has to be in the form of owner/repository: %s", P.Status.Project)
			}

			C.Repository = repository
			C.Client = client.NewApplicationClient(P.App.ApiUrl, p.Cli.Name)

			return nil
		}).
		Set(func(tl *TaskList) Job {
			return JobSequence(
				authenticate(tl).Job(),
				post(tl).Job(),
			)
		})
}
