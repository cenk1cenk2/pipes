package publish

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	. "github.com/cenk1cenk2/plumber/v7"
	"gitlab.kilic.dev/devops/pipes/python/setup"
)

func publish(tl *TaskList) *Task {
	return tl.CreateTask("publish").
		Set(func(ctx context.Context, t *Task) error {
			pkg := P.Package
			tag := os.Getenv("CI_COMMIT_TAG")
			version := tag
			if name, release, ok := strings.Cut(tag, "@"); ok {
				if name == "" || release == "" || (pkg != "" && pkg != name) {
					return fmt.Errorf("tag %q does not select package %q", tag, pkg)
				}

				pkg, version = name, release
			}

			// A restored dist/ can contain other workspace members and earlier versions.
			dir, err := os.MkdirTemp("", "python-publish-*")
			if err != nil {
				return err
			}
			defer os.RemoveAll(dir)

			build := t.CreateCommand("uv", "build", "--out-dir", dir).
				SetDir(setup.C.Cwd).
				AppendEnvironment(setup.C.Env)
			if pkg != "" {
				build.AppendArgs("--package", pkg)
			}
			if err := build.Run(ctx); err != nil {
				return err
			}

			files, err := distributions(dir, pkg, version)
			if err != nil {
				return err
			}

			upload := t.CreateCommand("uv", "publish").
				SetDir(setup.C.Cwd).
				AppendEnvironment(setup.C.Env)
			if P.DryRun {
				upload.AppendArgs("--dry-run")
			}

			return upload.AppendArgs(files...).Run(ctx)
		})
}

var separators = regexp.MustCompile(`[-_.]+`)
var releaseVersion = regexp.MustCompile(`^v?(\d+\.\d+\.\d+)(?:-(alpha|beta|rc)\.(\d+))?$`)

func distributions(dir string, pkg string, version string) ([]string, error) {
	if version != "" {
		match := releaseVersion.FindStringSubmatch(version)
		if match == nil {
			return nil, fmt.Errorf("unsupported release version %q", version)
		}

		// The release preset keeps SemVer in the tag but writes PEP 440 into the project.
		stage := map[string]string{"alpha": "a", "beta": "b", "rc": "rc"}
		version = match[1] + stage[match[2]] + match[3]
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}

	var files []string
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".whl") && !strings.HasSuffix(name, ".tar.gz") {
			continue
		}

		// Wheel and sdist names start with the normalized package name and version.
		project, rest, _ := strings.Cut(strings.TrimSuffix(name, ".tar.gz"), "-")
		built, _, _ := strings.Cut(rest, "-")
		if pkg != "" && !strings.EqualFold(project, separators.ReplaceAllString(pkg, "_")) {
			return nil, fmt.Errorf("distribution %q does not match package %q", name, pkg)
		}
		if version != "" && built != version {
			return nil, fmt.Errorf("distribution %q does not match release version %q", name, version)
		}

		files = append(files, filepath.Join(dir, name))
	}

	// Without explicit files uv publish falls back to dist/*.
	if len(files) == 0 {
		return nil, fmt.Errorf("uv build produced no distributions")
	}

	return files, nil
}
