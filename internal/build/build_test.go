package build

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	ggcr "github.com/google/go-containerregistry/pkg/registry"

	"github.com/rollwright/waas/internal/command"
	"github.com/rollwright/waas/internal/registry"
)

func line(c command.Command) string { return strings.Join(c.Args, " ") }

func mkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
}

func touch(t *testing.T, path string) {
	t.Helper()
	mkdir(t, filepath.Dir(path))
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestNew(t *testing.T) {
	for typ, want := range map[string]string{"dotnet": DotnetType, ".NET": DotnetType, "nx": NxType, "": NoneType, "none": NoneType, "python": "python"} {
		p, err := New(typ, Settings{})
		if err != nil || p.Type() != want {
			t.Errorf("New(%q) = %v, %v; want %s", typ, p, err, want)
		}
	}
	if p, _ := New("java", Settings{}); len(p.BuildArgs()) != 0 {
		t.Error("a type without a project build has build args")
	}
}

func TestDotnet(t *testing.T) {
	root := t.TempDir()
	p, _ := New("dotnet", Settings{Root: root, Directory: "Api", Environment: "staging", Configuration: "Release",
		NuGetSources: []string{"acme"}, PackageToken: "tok"})

	// The project file is not there: the error lists the ones that are.
	touch(t, filepath.Join(root, "Other", "Other.csproj"))
	touch(t, filepath.Join(root, "Other", "obj", "Gen.csproj"))
	if err := p.Prepare(); err == nil || !strings.Contains(err.Error(), "Other/Other.csproj") || strings.Contains(err.Error(), "Gen.csproj") {
		t.Errorf("missing project: %v", err)
	}
	touch(t, filepath.Join(root, "Api", "Api.csproj"))
	if err := p.Prepare(); err != nil {
		t.Fatal(err)
	}

	cmds, _ := p.Commands()
	if len(cmds) != 1 || line(cmds[0]) != "dotnet restore Api --verbosity quiet" || cmds[0].Dir != root {
		t.Errorf("commands: %v", cmds)
	}
	if got := cmds[0].Env["NuGetPackageSourceCredentials_acme"]; got != "Username=github;Password=tok" {
		t.Errorf("credentials: %q", got)
	}
	want := [][2]string{{"ASPNETCORE_ENVIRONMENT", "staging"}, {"BUILD_CONFIGURATION", "Release"}, {"SERVICE_DIR", "Api"}}
	if got := p.BuildArgs(); !slices.Equal(got, want) {
		t.Errorf("build args: %v", got)
	}

	for _, bad := range []Settings{
		{Root: root},
		{Root: root, Directory: "Api", NuGetSources: []string{"acme"}},
		{Root: root, Directory: "Api", NuGetSources: []string{"a-b"}, PackageToken: "t"},
	} {
		if err := (Dotnet{bad}).Prepare(); err == nil {
			t.Errorf("%+v: no error", bad)
		}
	}
}

func TestNx(t *testing.T) {
	root := t.TempDir()
	p, _ := New("nx", Settings{Root: root, NxProject: "web", Environment: "staging"})
	if err := p.Prepare(); err != nil {
		t.Fatal(err)
	}
	cmds, _ := p.Commands()
	if len(cmds) != 2 || line(cmds[0]) != "npm install --legacy-peer-deps" || line(cmds[1]) != "npx nx build web --configuration=staging" {
		t.Errorf("commands: %v", cmds)
	}
	if err := p.Verify(); err == nil {
		t.Error("no dist: verified")
	}
	mkdir(t, filepath.Join(root, "dist", "apps", "api"))
	if err := p.Verify(); err == nil || !strings.Contains(err.Error(), "apps/web") {
		t.Errorf("another project's artifacts: %v", err)
	}
	mkdir(t, filepath.Join(root, "dist", "apps", "web"))
	if err := p.Verify(); err != nil {
		t.Error(err)
	}
	if err := (Nx{Settings{Root: root, NxProject: "all", Environment: "staging"}}).Verify(); err != nil {
		t.Errorf("all: %v", err)
	}
	if got := p.BuildArgs(); !slices.Equal(got, [][2]string{{"NX_PROJECT", "web"}}) {
		t.Errorf("build args: %v", got)
	}
	if err := (Nx{Settings{NxProject: "web"}}).Prepare(); err == nil {
		t.Error("no environment: no error")
	}
}

func TestRun(t *testing.T) {
	root := t.TempDir()
	mkdir(t, filepath.Join(root, "dist", "apps", "web"))
	p, _ := New("nx", Settings{Root: root, NxProject: "web", Environment: "staging"})
	var ran []string
	defer command.Fake(func(c command.Command) command.Result {
		ran = append(ran, line(c))
		if strings.Contains(line(c), "nx build") {
			return command.Result{ExitCode: 1, Output: "\x1b[31mNX   Error: Cannot find module 'x'\x1b[0m\n"}
		}
		return command.Result{}
	})()
	var out strings.Builder
	err := Run(context.Background(), p, &out)
	if !strings.HasPrefix(out.String(), "▶ build (in node:22): npm install --legacy-peer-deps\n") {
		t.Errorf("each command announced:\n%s", out.String())
	}
	var failed *Failed
	if !errors.As(err, &failed) || len(ran) != 2 || !strings.Contains(failed.Output, "Cannot find module") {
		t.Fatalf("failed build: %v after %v", err, ran)
	}
	if got := Excerpt(failed.Output); got != "NX   Error: Cannot find module 'x'" {
		t.Errorf("excerpt: %q", got)
	}
}

func TestImageCommands(t *testing.T) {
	i := Image{Ref: "reg/p/web:b-1", Dockerfile: "Dockerfile", Target: "api",
		BuildArgs: [][2]string{{"NX_PROJECT", "web"}}, Secrets: []string{"id=github_token,env=TOKEN"}}
	i = i.WithBuildArgs([][2]string{{"NX_PROJECT", "site"}, {"EXTRA", "1"}})

	got := i.Commands(true)
	if len(got) != 1 || line(got[0]) != "docker buildx build --push --progress=plain -t reg/p/web:b-1 -f Dockerfile --target api --build-arg NX_PROJECT=site --build-arg EXTRA=1 --secret id=github_token,env=TOKEN ." {
		t.Errorf("buildx: %v", got)
	}
	i.Load = true
	if got := i.Commands(true); !strings.HasPrefix(line(got[0]), "docker buildx build --load ") {
		t.Errorf("buildx load: %v", got)
	}
	if got := i.Commands(false); len(got) != 1 || got[0].Env["DOCKER_BUILDKIT"] != "1" {
		t.Errorf("docker load: %v", got)
	}
	i.Load = false
	got = i.Commands(false)
	if len(got) != 2 || !strings.HasPrefix(line(got[0]), "docker build -t reg/p/web:b-1 ") || line(got[1]) != "docker push reg/p/web:b-1" {
		t.Errorf("docker: %v", got)
	}
	if err := (Image{}).Build(context.Background(), true, io.Discard); err == nil {
		t.Error("no image: no error")
	}
}

func TestExcerpt(t *testing.T) {
	var log []string
	for i := 0; i < 80; i++ {
		log = append(log, "step")
	}
	if got := strings.Count(Excerpt(strings.Join(log, "\n")), "\n"); got != excerptLines-1 {
		t.Errorf("no error lines: %d lines kept", got+1)
	}
	log = append(log, "#9 ERROR: failed to solve: process did not complete", "done")
	if got := Excerpt(strings.Join(log, "\n")); got != "#9 ERROR: failed to solve: process did not complete" {
		t.Errorf("error lines: %q", got)
	}
}

// TestImageBuild builds and pushes a real image, with buildx and with plain
// docker, to a registry in memory. It runs where Docker does, as in CI.
func TestImageBuild(t *testing.T) {
	ctx := context.Background()
	if !command.Succeeds(ctx, command.Args("docker", "info")) {
		t.Skip("docker not available")
	}
	srv := httptest.NewServer(ggcr.New())
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte("FROM scratch\nARG NOTE\nCOPY note /note\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "note"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, buildx := range []bool{true, false} {
		if buildx && !Buildx(ctx) {
			continue
		}
		ref := fmt.Sprintf("%s/shop/web:buildx-%t", host, buildx)
		i := Image{Ref: ref, Dockerfile: filepath.Join(dir, "Dockerfile"), Context: dir, BuildArgs: [][2]string{{"NOTE", "x"}}}
		if err := i.Build(ctx, buildx, io.Discard); err != nil {
			t.Fatalf("buildx %t: %v", buildx, err)
		}
		if ok, err := (registry.Remote{Insecure: true}).Exists(ctx, ref); err != nil || !ok {
			t.Errorf("buildx %t: pushed? %v, %v", buildx, ok, err)
		}
	}
}

func TestGitHubPackages(t *testing.T) {
	t.Setenv("WAAS_PACKAGE_TOKEN", "")
	if _, err := GitHubPackages("dev"); err == nil {
		t.Error("no token: no error")
	}
	t.Setenv("WAAS_PACKAGE_TOKEN", "tok")
	t.Setenv(NuGetAuth, "")
	got, err := GitHubPackages("dev")
	if err != nil || len(got) != 2 || got[1] != "id=nuget_auth,env=NUGET_AUTH" || os.Getenv(NuGetAuth) != "Username=dev;Password=tok" {
		t.Errorf("%v, %v, %q", got, err, os.Getenv(NuGetAuth))
	}
}
