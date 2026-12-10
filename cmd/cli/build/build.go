// Package build is waas build: a service's project, built by its type. Its
// Flags are what tells a project build what to build, shared with waas
// image build, which gives the image the type's build arguments.
package build

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/rollwright/waas/internal/build"
	"github.com/rollwright/waas/internal/ci"
	"github.com/rollwright/waas/internal/env"
)

// Flags say which project to build, and how.
type Flags struct {
	typ string
	s   build.Settings
}

// Bind adds the flags to f.
func (p *Flags) Bind(f *pflag.FlagSet) {
	f.StringVar(&p.typ, "type", "", "the project type: dotnet and nx have a project build; any other (none, generic, node, …) has none")
	f.StringVar(&p.s.Version, "project-version", "", "the toolchain's version: .NET's, Node's for nx, such as 9.0.x (default: the type's)")
	f.StringVar(&p.s.Image, "project-image", "", "the toolchain's image the commands run in (default: the type's for --project-version)")
	f.StringVar(&p.s.Root, "root", ".", "the repository's root")
	f.StringVar(&p.s.Directory, "directory", "", "dotnet: the service's directory, holding <directory>.csproj")
	f.StringVar(&p.s.Environment, "environment", "", "the environment: nx's configuration, .NET's ASPNETCORE_ENVIRONMENT")
	f.StringVar(&p.s.Configuration, "configuration", "", "dotnet: the build configuration, such as Release")
	f.StringVar(&p.s.NxProject, "nx-project", "", `nx: the Nx project; "all" builds every one`)
	f.StringVar(&p.s.ArtifactDir, "artifact-dir", "dist", "nx: where the builds are written")
	f.StringSliceVar(&p.s.NuGetSources, "nuget-source", nil, "dotnet: a nuget.config source key given the package credentials; repeat or comma-separate")
	f.StringVar(&p.s.PackageUser, "package-user", "", "dotnet: the user for the NuGet sources (default github); the token is $WAAS_PACKAGE_TOKEN")
}

// Environment is --environment.
func (p *Flags) Environment() string { return p.s.Environment }

// Root is the repository's root.
func (p *Flags) Root() string { return p.s.Root }

// Project is the project the flags name.
func (p *Flags) Project() (build.Project, error) {
	s := p.s
	s.PackageToken = env.Get(env.PackageToken, "")
	return build.New(p.typ, s)
}

// Command is waas build. getCI is the CI it reports to.
func Command(getCI func() ci.Context) *cobra.Command {
	var p Flags
	cmd := &cobra.Command{
		Use:   "build",
		Short: "build a service's project, by its type",
		Long: `Builds the project before its image, by --type:

  dotnet  checks <directory>/<directory>.csproj is there (listing the
          projects there are when not) and restores it; --nuget-source keys
          get --package-user and $WAAS_PACKAGE_TOKEN as credentials
  nx      npm install, nx build <nx-project> --configuration=<environment>,
          then checks <artifact-dir>/apps/<nx-project> was made
  other   (none, generic, node, …) nothing: the Dockerfile builds it all

The commands run in the type's toolchain image, .NET's SDK or Node of
--project-version (or --project-image), with the repository mounted: only
Docker is needed. A failed build's error lines go to the CI's summary.`,
		Example: `  waas build --type nx --nx-project web --environment staging
  WAAS_PACKAGE_TOKEN=… waas build --type dotnet --directory Api --nuget-source acme`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			proj, err := p.Project()
			if err != nil {
				return err
			}
			if _, none := proj.(build.None); none {
				fmt.Fprintf(cmd.OutOrStdout(), "ℹ️ No project build for type %s: the Dockerfile builds it\n", proj.Type())
				return nil
			}
			if err := build.Run(cmd.Context(), proj, cmd.OutOrStdout()); err != nil {
				return Failure(getCI(), proj.Type()+" build", err)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "✅ %s build done\n", proj.Type())
			return nil
		},
	}
	p.Bind(cmd.Flags())
	return cmd
}

// Failure reports err, a failed what, to c's summary, with the error lines
// of a failed command's output, and returns it.
func Failure(c ci.Context, what string, err error) error {
	summary := fmt.Sprintf("## ❌ %s failed\n\n", what)
	var failed *build.Failed
	if errors.As(err, &failed) {
		summary += fmt.Sprintf("`%s` exited %d:\n\n```\n%s\n```\n", failed.Command, failed.Code, build.Excerpt(failed.Output))
	} else {
		summary += "```\n" + err.Error() + "\n```\n"
	}
	if serr := c.Summary(summary); serr != nil {
		return errors.Join(err, serr)
	}
	return err
}
