package build

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/rollwright/waas/internal/command"
)

// Type names.
const (
	DotnetType = "dotnet"
	NxType     = "nx"
	NoneType   = "none"
)

// Dotnet restores a .NET project: <Directory>/<Directory>.csproj.
type Dotnet struct{ Settings }

var _ Project = Dotnet{}

func (Dotnet) Type() string { return DotnetType }

// sourceKeyRE is what a nuget.config source key may be, to name a variable.
var sourceKeyRE = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

func (d Dotnet) project() string {
	return filepath.Join(d.Directory, d.Directory+".csproj")
}

// Prepare checks the project file is where it is expected, listing the
// ones there are when not, and that each NuGet source can be given
// credentials.
func (d Dotnet) Prepare() error {
	if d.Directory == "" {
		return errors.New("dotnet: the service's directory is not set")
	}
	if len(d.NuGetSources) > 0 && d.PackageToken == "" {
		return errors.New("dotnet: NuGet sources need a package token")
	}
	for _, s := range d.NuGetSources {
		if !sourceKeyRE.MatchString(s) {
			return fmt.Errorf("dotnet: NuGet source key %q: letters, digits and underscores only", s)
		}
	}
	if _, err := os.Stat(filepath.Join(d.Root, d.project())); err == nil {
		return nil
	}
	found := csprojs(d.Root)
	if len(found) == 0 {
		return fmt.Errorf("dotnet: no %s, and no .csproj in the repository", d.project())
	}
	return fmt.Errorf("dotnet: no %s; the repository has:\n  %s", d.project(), strings.Join(found, "\n  "))
}

// csprojs are the .csproj files under root, bin and obj left out.
func csprojs(root string) []string {
	var out []string
	_ = filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if e.IsDir() && (e.Name() == "bin" || e.Name() == "obj" || e.Name() == ".git" || e.Name() == "node_modules") {
			return filepath.SkipDir
		}
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".csproj") {
			rel, _ := filepath.Rel(root, path)
			out = append(out, rel)
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// Commands restore the project. Each NuGet source gets the credentials as
// NuGetPackageSourceCredentials_<key>, the variable NuGet reads.
func (d Dotnet) Commands() ([]command.Command, error) {
	c := command.Args("dotnet", "restore", d.Directory, "--verbosity", "quiet")
	c.Dir = d.Root
	if len(d.NuGetSources) > 0 {
		user := d.PackageUser
		if user == "" {
			user = "github"
		}
		c.Env = map[string]string{}
		for _, s := range d.NuGetSources {
			c.Env["NuGetPackageSourceCredentials_"+s] = "Username=" + user + ";Password=" + d.PackageToken
		}
	}
	return []command.Command{c}, nil
}

func (Dotnet) Verify() error { return nil }

func (d Dotnet) Toolchain() Toolchain { return d.toolchain(DotnetType) }

func (d Dotnet) BuildArgs() [][2]string {
	var out [][2]string
	for _, kv := range [][2]string{
		{"ASPNETCORE_ENVIRONMENT", d.Environment},
		{"BUILD_CONFIGURATION", d.Configuration},
		{"SERVICE_DIR", d.Directory},
	} {
		if kv[1] != "" {
			out = append(out, kv)
		}
	}
	return out
}

// Nx builds an Nx project with the environment as its configuration.
type Nx struct{ Settings }

var _ Project = Nx{}

func (Nx) Type() string { return NxType }

func (n Nx) Prepare() error {
	if n.NxProject == "" {
		return errors.New("nx: the Nx project is not set")
	}
	if n.Environment == "" {
		return errors.New("nx: the environment, nx's configuration, is not set")
	}
	return nil
}

func (n Nx) Commands() ([]command.Command, error) {
	install := command.Args("npm", "install", "--legacy-peer-deps")
	build := command.Args("npx", "nx", "build", n.NxProject, "--configuration="+n.Environment)
	install.Dir, build.Dir = n.Root, n.Root
	return []command.Command{install, build}, nil
}

func (n Nx) Toolchain() Toolchain { return n.toolchain(NxType) }

func (n Nx) artifacts() string {
	if n.ArtifactDir == "" {
		return "dist"
	}
	return n.ArtifactDir
}

// Verify checks the build's artifacts: dist/apps/<project>, or for "all"
// a dist that isn't empty.
func (n Nx) Verify() error {
	dir := filepath.Join(n.Root, n.artifacts())
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("nx: no artifact directory %s", n.artifacts())
	}
	if n.NxProject == "all" {
		if len(entries) == 0 {
			return fmt.Errorf("nx: the artifact directory %s is empty", n.artifacts())
		}
		return nil
	}
	if fi, err := os.Stat(filepath.Join(dir, "apps", n.NxProject)); err != nil || !fi.IsDir() {
		return fmt.Errorf("nx: no %s in %s", filepath.Join("apps", n.NxProject), n.artifacts())
	}
	return nil
}

func (n Nx) BuildArgs() [][2]string {
	if n.NxProject == "" {
		return nil
	}
	return [][2]string{{"NX_PROJECT", n.NxProject}}
}

// None is a type without a project build: the Dockerfile does it all.
type None struct{ Name string }

var _ Project = None{}

func (n None) Type() string                       { return n.Name }
func (None) Prepare() error                       { return nil }
func (None) Commands() ([]command.Command, error) { return nil, nil }
func (None) Verify() error                        { return nil }
func (None) BuildArgs() [][2]string               { return nil }
func (None) Toolchain() Toolchain                 { return Toolchain{} }
