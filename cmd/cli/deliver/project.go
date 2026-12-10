package deliver

import (
	"errors"
	"fmt"

	"github.com/spf13/pflag"

	"github.com/rollwright/waas/internal/build"
	"github.com/rollwright/waas/internal/ci"
	"github.com/rollwright/waas/internal/env"
)

// projectFlags say which project to build, and how.
type projectFlags struct {
	typ            string
	s              build.Settings
	githubPackages bool
}

// Bind adds the flags to f.
func (p *projectFlags) Bind(f *pflag.FlagSet) {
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
	f.BoolVar(&p.githubPackages, "github-packages", false, "read GitHub Packages with $WAAS_PACKAGE_TOKEN: the --nuget-source feeds, and the build secrets github_token and nuget_auth")
	f.StringVar(&p.s.PackageUser, "package-user", "", "dotnet: the user for the NuGet sources (default github); the token is $WAAS_PACKAGE_TOKEN")
}

// Environment is --environment.
func (p *projectFlags) Environment() string { return p.s.Environment }

// Root is the repository's root.
func (p *projectFlags) Root() string { return p.s.Root }

// Project is the project the flags name.
func (p *projectFlags) Project() (build.Project, error) {
	s := p.s
	s.PackageToken = env.Get(env.PackageToken, "")
	return build.New(p.typ, s)
}

// failure reports err, a failed what, to c's summary, with the error lines
// of a failed command's output, and returns it.
func failure(c ci.Context, what string, err error) error {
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
