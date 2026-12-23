package publish

import "github.com/urfave/cli/v3"

const CategoryPublish = "Publish"

var Flags = []cli.Flag{
	&cli.StringFlag{
		Category:    CategoryPublish,
		Name:        "python.publish.package",
		Sources:     cli.NewValueSourceChain(cli.EnvVar("PYTHON_PUBLISH_PACKAGE")),
		Usage:       "Workspace package to build. A package@version tag selects the package and must agree with this setting.",
		Destination: &P.Package,
	},
	&cli.BoolFlag{
		Category:    CategoryPublish,
		Name:        "python.publish.dry-run",
		Sources:     cli.NewValueSourceChain(cli.EnvVar("PYTHON_PUBLISH_DRY_RUN")),
		Usage:       "Check the distributions with uv publish --dry-run without uploading them.",
		Destination: &P.DryRun,
	},
}
