package terraform

import (
	"context"

	. "github.com/cenk1cenk2/plumber/v7"
	"github.com/cenk1cenk2/plumber/v7/tests"
	"github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"gitlab.kilic.dev/devops/pipes/internal/gitlab"
	"gitlab.kilic.dev/devops/pipes/internal/slack"
)

type slackMessages struct {
	texts []string
}

func (f *slackMessages) Post(_ context.Context, text string) error {
	f.texts = append(f.texts, text)

	return nil
}

var _ = ginkgo.Describe("Report destinations", func() {
	var posted *slackMessages
	var notes *deployNotes

	ginkgo.BeforeEach(func() {
		posted = &slackMessages{}
		notes = &deployNotes{bodies: map[int64]string{}}
	})

	source := func(merge gitlab.MergeRequestReportConfig, enabled bool) *Source {
		return &Source{
			Read: func(_ context.Context, _ *Task) (Report, error) {
				return Report{
					Title: "Pulumi preview report",
					Actions: []Action{
						{Action: "create", Resources: []Resource{
							{Name: "team/<!channel> (kilic:gitlab:Project/project-7)", Id: "urn:component", Component: true},
							{Name: "gitlab:index/projectHook:ProjectHook/hook", Id: "urn:hook", Changes: []Change{{Name: "token", Action: ChangeCreate, After: "[secret]"}}},
						}},
						{Action: "delete", Resources: []Resource{{Name: "gitlab:index/project:Project/legacy", Id: "urn:legacy"}}},
					},
				}, nil
			},
			MergeRequest:   merge,
			Notes:          func(_ gitlab.MergeRequestReportConfig) (gitlab.NotesAdapter, error) { return notes, nil },
			Discriminators: func() []string { return []string{"production"} },
			Metadata: Metadata{
				Target:  "production",
				JobName: "preview",
				JobUrl:  "https://gitlab.test/-/jobs/1?a=1&b=2",
			},
			Slack:        slack.Config{Enabled: enabled, WebhookUrl: "https://hooks.slack.test/services/secret"},
			SlackPosters: func(_ slack.Config) (slack.Poster, error) { return posted, nil },
		}
	}

	run := func(src *Source) error {
		return MergeRequestReportTask(NewTaskList(tests.NewPlumber().Plumber), src).Run(context.Background())
	}

	ginkgo.It("posts the counts to Slack alone, without a resource, a value or the webhook", func() {
		Expect(run(source(gitlab.MergeRequestReportConfig{}, true))).To(Succeed())

		Expect(posted.texts).To(Equal([]string{
			"*Pulumi preview report for `production`*\n" +
				"Resources: create: 1, delete: 1\nComponents: create: 1\n" +
				"<https://gitlab.test/-/jobs/1?a=1&amp;b=2|Open the job>",
		}))
		Expect(notes.bodies).To(BeEmpty())
	})

	ginkgo.It("reports imports even when the widget counts no creates, updates or deletes", func() {
		src := source(gitlab.MergeRequestReportConfig{}, true)
		src.Read = func(_ context.Context, _ *Task) (Report, error) {
			return Report{Actions: []Action{{Action: "import", Resources: []Resource{{Name: "private"}}}}}, nil
		}

		Expect(run(src)).To(Succeed())
		Expect(posted.texts).To(ConsistOf(ContainSubstring("Resources: import: 1")))
	})

	ginkgo.It("leaves the notes of a merge request as they were and adds Slack beside them", func() {
		merge := gitlab.MergeRequestReportConfig{Enabled: true, ProjectId: "group/project", MergeRequestIid: 3}

		Expect(run(source(merge, false))).To(Succeed())
		Expect(posted.texts).To(BeEmpty())
		Expect(notes.bodies).To(HaveKey(int64(3)))
		Expect(notes.bodies[3]).To(ContainSubstring("[secret]"))
		Expect(notes.bodies[3]).To(ContainSubstring("[1 component]"))

		notes.bodies = map[int64]string{}
		Expect(run(source(merge, true))).To(Succeed())
		Expect(notes.bodies).To(HaveKey(int64(3)))
		Expect(posted.texts).To(HaveLen(1))
	})

	ginkgo.It("skips the task when no destination shows a plan", func() {
		task := MergeRequestReportTask(NewTaskList(tests.NewPlumber().Plumber), source(gitlab.MergeRequestReportConfig{}, false))

		Expect(task.IsDisabled()).To(BeTrue())
	})
})
