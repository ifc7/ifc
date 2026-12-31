package commands

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/ifc7/ifc/internal"
	"github.com/ifc7/ifc/internal/pkg/fileio"
	"github.com/ifc7/ifc/internal/project"
	"github.com/ifc7/ifc/internal/ui"
)

var initCmd = &cobra.Command{
	Use:   "init",
	Short: "Create ifc.yaml and .ifc/ in the current directory",
	Long: `
Create a new IFC project by writing ifc.yaml and .ifc/manifest.json.

Run once per repository. If ifc.yaml already exists, changes nothing and exits 0.
`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		unlock, err := project.Lock()
		if err != nil {
			return err
		}
		defer unlock()
		if !projectIsInitialized() {
			proj, err := project.New()
			if err != nil {
				return fmt.Errorf("error creating project: %w", err)
			}
			err = proj.Initialize()
			if err != nil {
				return fmt.Errorf("error initializing project: %w", err)
			}
			return nil
		}
		// A broken ifc.yaml is not an initialized project.
		if _, err := project.Load(); err != nil {
			return fmt.Errorf("error loading project config: %w", err)
		}
		ui.Finfoln(cmd.ErrOrStderr(), "project is already initialized")
		return nil
	},
}

func init() {
	rootCmd.AddCommand(initCmd)
}

// lockProject takes the project lock for a command that changes project files, so
// two runs in one workspace can't overwrite each other. Outside a project there is
// nothing to protect and project.Load reports the error, so no lock is taken and no
// .ifc folder is created.
func lockProject() (unlock func(), err error) {
	if !projectIsInitialized() {
		return func() {}, nil
	}
	return project.Lock()
}

func projectIsInitialized() bool {
	return fileio.FileExists(internal.IfcConfigFile)
}
