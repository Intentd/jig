package cli

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/intentd/jig"
	"github.com/intentd/jig/pkg/spec"
	"github.com/intentd/tools/term"
	"github.com/spf13/cobra"
)

func renderCmd() *cobra.Command {
	var file string
	var output string
	var dryRun bool
	var view []string

	cmd := &cobra.Command{
		Use:   "render [file]",
		Short: "Render the files needed to reproduce a jig run",
		Long: `Render the run as files and a README, in the order a run takes them, nothing
secret written. --dry-run lists the files; --view prints the ones it names
instead of writing anything: a path from the render root, its ending
(deployment.yaml, hello-web/deployment.yaml), or a folder (hello-web,
03-deploy). The YAML ones come as one stream, each under a comment naming
it, so they pipe into kubectl apply -f - or a validator.`,
		Example: `  jig render
  jig render --dry-run
  jig render --view README.md
  jig render --view deployment.yaml,service.yaml | kubectl apply --dry-run=client -f -`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path := target(args, file)

			d, _, err := load(path)
			if err != nil {
				return err
			}

			result, err := jig.Render(d)
			if err != nil {
				return err
			}

			if len(view) > 0 {
				files, err := result.View(view)
				if err != nil {
					return err
				}
				writeView(cmd.OutOrStdout(), files)
				return nil
			}
			if dryRun {
				out := cmd.OutOrStdout()
				for _, f := range result.All() {
					fmt.Fprintln(out, filepath.Join(output, f.Path))
				}
				fmt.Fprintln(out, "Dry run: no files written")
				return nil
			}
			if err := result.Write(output); err != nil {
				return err
			}

			fmt.Fprintf(
				cmd.OutOrStdout(),
				term.Green("Rendered to %s/: follow its README.md\n"),
				term.Bold(output),
			)

			return nil
		},
	}

	fileFlag(cmd, &file)
	cmd.Flags().StringVarP(&output, "output", "o", jig.DefaultRenderDirectory, "directory to write rendered files")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "show files that would be rendered without writing them")
	cmd.Flags().StringSliceVar(&view, "view", nil, "print these rendered files (a path, its ending, or a folder; comma-separated) instead of writing any")

	return cmd
}

// writeView prints files: the YAML ones as one stream, each under a
// comment naming it, the others under a ==> path <== header when there is
// more than one file.
func writeView(w io.Writer, files spec.RenderFiles) {
	yamlSeen := false
	for i, f := range files {
		content := strings.TrimRight(string(f.Content), "\n") + "\n"
		if f.YAML {
			if yamlSeen {
				fmt.Fprintln(w, "---")
			}
			yamlSeen = true
			fmt.Fprintf(w, "# %s\n%s", f.Path, content)
			continue
		}
		if len(files) > 1 {
			if i > 0 {
				fmt.Fprintln(w)
			}
			fmt.Fprintf(w, "==> %s <==\n", f.Path)
		}
		fmt.Fprint(w, content)
	}
}
