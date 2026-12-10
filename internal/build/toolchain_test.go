package build

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/rollwright/waas/internal/command"
)

func TestImageFor(t *testing.T) {
	for _, tc := range [][3]string{
		{"dotnet", "9.0.x", "mcr.microsoft.com/dotnet/sdk:9.0"},
		{".NET", "8.0.100", "mcr.microsoft.com/dotnet/sdk:8.0.100"},
		{"dotnet", "", "mcr.microsoft.com/dotnet/sdk:9.0"},
		{"nx", "22.2.x", "node:22.2"},
		{"nx", "v20", "node:20"},
		{"nx", "", "node:22"},
		{"generic", "1.0", ""},
	} {
		if got := ImageFor(tc[0], tc[1]); got != tc[2] {
			t.Errorf("ImageFor(%q, %q) = %q, want %q", tc[0], tc[1], got, tc[2])
		}
	}
}

func TestToolchain_Wrap(t *testing.T) {
	root, home := t.TempDir(), t.TempDir()
	c := command.Command{Args: []string{"dotnet", "restore"}, Dir: filepath.Join(root, "src", "Api"),
		Env: map[string]string{"B": "secret", "A": "1"}}

	same, err := Toolchain{}.Wrap(c)
	if err != nil || strings.Join(same.Args, " ") != "dotnet restore" || same.Dir != c.Dir {
		t.Errorf("no image runs on the runner: %+v, %v", same, err)
	}

	got, err := Toolchain{Image: "sdk:9.0", Root: root, Home: home}.Wrap(c)
	if err != nil {
		t.Fatal(err)
	}
	args := strings.Join(got.Args, " ")
	want := "docker run --rm -v " + root + ":/src -w /src/src/Api -v " + home + ":/tmp/waas-home -e HOME=/tmp/waas-home "
	if !strings.HasPrefix(args, want) || !strings.HasSuffix(args, " -e A -e B sdk:9.0 dotnet restore") || !strings.Contains(args, " --user ") {
		t.Errorf("args:\n%s", args)
	}
	// Values reach docker through its environment, never its arguments.
	if strings.Contains(args, "secret") || got.Env["B"] != "secret" {
		t.Errorf("env: %s, %v", args, got.Env)
	}

	sh, err := Toolchain{Image: "node:22", Root: root, Home: home}.Wrap(command.Command{Shell: "npm test", Dir: root})
	if a := strings.Join(sh.Args, " "); err != nil || !strings.Contains(a, " -w /src ") || !strings.HasSuffix(a, " node:22 sh -c npm test") {
		t.Errorf("shell: %v, %v", sh.Args, err)
	}

	if _, err := (Toolchain{Image: "x", Root: root, Home: home}).Wrap(command.Command{Args: []string{"ls"}, Dir: t.TempDir()}); err == nil {
		t.Error("a directory outside the repository: no error")
	}
}
