// Package build builds a service: its project, by type, then its image.
// Each step is commands (internal/command) that are returned before they
// run, so the tests check what would run without running it.
//
// A project type knows what to check before its commands, what to check
// after them, and the build arguments it gives the image:
//
//   - dotnet: <directory>/<directory>.csproj, restored with dotnet restore;
//     the image gets ASPNETCORE_ENVIRONMENT, BUILD_CONFIGURATION, SERVICE_DIR
//   - nx: npm install, nx build <project> --configuration=<environment>, and
//     its artifacts under dist/apps/<project>; the image gets NX_PROJECT
//   - any other type (none, generic, node, …): no project build; the
//     Dockerfile does it all
//
// The commands run in the type's toolchain image (Toolchain): .NET's SDK or
// Node, of the project's version. Only Docker is needed on the runner.
package build

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"

	"github.com/rollwright/waas/internal/command"
)

// Project is a project type's build.
type Project interface {
	// Type is the project type's name.
	Type() string
	// Prepare checks what the commands need, before any runs.
	Prepare() error
	// Commands are what the build runs, in order.
	Commands() ([]command.Command, error)
	// Verify checks what the commands made.
	Verify() error
	// BuildArgs are the build arguments the image gets, in order.
	BuildArgs() [][2]string
	// Toolchain is where the commands run.
	Toolchain() Toolchain
}

// Types are the project types with a project build; ".net" is dotnet too.
var Types = []string{DotnetType, NxType}

// Settings are what a project build is told; each type reads its own.
type Settings struct {
	// Root is the repository's root; "" is the working directory.
	Root string
	// Directory is the service's directory (dotnet).
	Directory string
	// Environment is the environment delivered (nx's configuration, .NET's
	// ASPNETCORE_ENVIRONMENT).
	Environment string
	// Version is the toolchain's version (.NET's, Node's for nx); "" is
	// the type's default.
	Version string
	// Image is the toolchain's image; "" is the type's for Version.
	Image string
	// Configuration is the build configuration (.NET's Release).
	Configuration string
	// NxProject is the Nx project; "all" builds every one.
	NxProject string
	// ArtifactDir is where nx writes its builds; "" is dist.
	ArtifactDir string
	// NuGetSources are nuget.config source keys given PackageUser and
	// PackageToken as credentials (dotnet).
	NuGetSources []string
	PackageUser  string
	PackageToken string
}

// New is the project of type typ, told s. A type without a project build
// (none, generic, node, …; "" is none) is None.
func New(typ string, s Settings) (Project, error) {
	if s.Root == "" {
		s.Root = "."
	}
	switch strings.ToLower(typ) {
	case DotnetType, ".net":
		return Dotnet{s}, nil
	case NxType:
		return Nx{s}, nil
	case "":
		return None{Name: NoneType}, nil
	}
	return None{Name: typ}, nil
}

// Run builds p: Prepare, its commands, each announced on out with its
// output streamed there, then Verify. A failed command's error is a *Failed.
func Run(ctx context.Context, p Project, out io.Writer) error {
	if err := p.Prepare(); err != nil {
		return err
	}
	cmds, err := p.Commands()
	if err != nil {
		return err
	}
	where := ""
	if image := p.Toolchain().Image; image != "" {
		where = " (in " + image + ")"
	}
	for _, c := range cmds {
		fmt.Fprintf(out, "▶ build%s: %s\n", where, c)
		if c, err = p.Toolchain().Wrap(c); err != nil {
			return err
		}
		if err := runLogged(ctx, c, out); err != nil {
			return err
		}
	}
	return p.Verify()
}

// Failed is a build command that failed, with its whole output.
type Failed struct {
	Command string
	Code    int
	Output  string
}

func (e *Failed) Error() string {
	return fmt.Sprintf("%s: exit code %d", e.Command, e.Code)
}

// runLogged runs c, streaming its output to out; a non-zero exit is a
// *Failed holding the output, for Excerpt.
func runLogged(ctx context.Context, c command.Command, out io.Writer) error {
	c.Stream = out
	r, err := command.Run(ctx, c)
	if err != nil {
		return err
	}
	if r.ExitCode != 0 {
		return &Failed{Command: r.Command, Code: r.ExitCode, Output: r.Output}
	}
	return nil
}

var (
	ansiRE  = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)
	errorRE = regexp.MustCompile(`(?i)error|failed|not found|undefined|cannot find module|heap out of memory|ERR!`)
)

// excerptLines is how much of a log Excerpt keeps.
const excerptLines = 50

// Excerpt is the part of a failed build's log worth reading: its last
// lines that look like errors, else its last lines; colours stripped.
func Excerpt(log string) string {
	lines := strings.Split(strings.TrimRight(ansiRE.ReplaceAllString(log, ""), "\n"), "\n")
	var errs []string
	for _, l := range lines {
		if errorRE.MatchString(l) {
			errs = append(errs, l)
		}
	}
	if len(errs) == 0 {
		errs = lines
	}
	if len(errs) > excerptLines {
		errs = errs[len(errs)-excerptLines:]
	}
	return strings.Join(errs, "\n")
}

// withArgs is base with each of over set: a key already there takes the
// new value in place, a new one is added at the end.
func withArgs(base, over [][2]string) [][2]string {
	out := slices.Clone(base)
	for _, kv := range over {
		if i := slices.IndexFunc(out, func(b [2]string) bool { return b[0] == kv[0] }); i >= 0 {
			out[i] = kv
			continue
		}
		out = append(out, kv)
	}
	return out
}

// toolchain is the Toolchain of a project of type typ told s.
func (s Settings) toolchain(typ string) Toolchain {
	image := s.Image
	if image == "" {
		image = ImageFor(typ, s.Version)
	}
	return Toolchain{Image: image, Root: s.Root}
}
