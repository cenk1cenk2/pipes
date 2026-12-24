package node

type (
	// PackageManagerCommands is how one package manager spells each operation
	// the pipes run through it.
	PackageManagerCommands struct {
		Install         []string
		InstallWithLock []string
		Run             []string
		RunDelimiter    []string
		Add             []string
		Global          []string
		Cache           []string
		Version         []string
	}

	AvailablePackageManagerCommands map[string]PackageManagerCommands

	// PackageManager is the resolved package manager a task builds its commands
	// out of.
	PackageManager struct {
		Exe      string
		Commands PackageManagerCommands
	}
)

var PackageManagers = AvailablePackageManagerCommands{
	"npm": {
		Install:         []string{"i"},
		InstallWithLock: []string{"ci"},
		Run:             []string{"run"},
		RunDelimiter:    []string{"--"},
		Add:             []string{"install"},
		Global:          []string{"-g"},
		Cache:           []string{"--prefer-offline", "--cache"},
		Version:         []string{"--version"},
	},

	"pnpm": {
		Install:         []string{"i"},
		InstallWithLock: []string{"i", "--frozen-lockfile"},
		Run:             []string{"run"},
		RunDelimiter:    []string{},
		Add:             []string{"add"},
		Global:          []string{"-g"},
		Cache:           []string{"--prefer-offline", "--store-dir"},
		Version:         []string{"--version"},
	},
}
