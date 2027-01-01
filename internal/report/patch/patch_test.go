package patch_test

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"gitlab.kilic.dev/devops/pipes/internal/report/patch"
)

var _ = Describe("Filename", func() {
	It("names a renamed file with spaces by where it ends up", func() {
		Expect(patch.Filename("diff --git a/old name.md b/new name.md\nsimilarity index 100%\n")).To(Equal("new name.md"))
	})
})

var _ = Describe("Previous", func() {
	It("names a renamed file with spaces by where it comes from", func() {
		Expect(patch.Previous("diff --git a/old name.md b/new name.md\nsimilarity index 100%\n")).To(Equal("old name.md"))
	})
})

var _ = Describe("Action", func() {
	DescribeTable("tells what the change does to the file",
		func(header string, action string) {
			Expect(patch.Action("diff --git a/a b/a\n" + header)).To(Equal(action))
		},
		Entry("added", "new file mode 100644\nindex 0000000..1\n", patch.ActionCreate),
		Entry("removed", "deleted file mode 100644\nindex 1..0000000\n", patch.ActionDelete),
		Entry("changed to carry a header", "index 1..2 100644\n@@ -1 +1,2 @@\n a\n+deleted file mode 100644\n", patch.ActionUpdate),
		Entry("renamed", "similarity index 100%\nrename from b\nrename to a\n", patch.ActionUpdate),
		Entry("made executable", "old mode 100644\nnew mode 100755\n", patch.ActionUpdate),
	)
})

var _ = Describe("Fence", func() {
	It("stays at three backticks for a diff without a fence of its own", func() {
		Expect(patch.Fence("@@ -1 +1 @@\n-a\n+b\n")).To(Equal("```"))
	})

	It("grows past the longest backtick run the diff carries", func() {
		Expect(patch.Fence("@@ -1,3 +1,3 @@\n+```go\n+````\n")).To(Equal("`````"))
	})
})
