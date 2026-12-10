package build

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/rollwright/waas/internal/command"
)

// Toolchain is the image a project's commands run in: nothing is installed
// on the runner, only Docker is needed. The repository's root is mounted
// at /src, the commands run as the runner's user, and HOME is a directory
// kept on the runner, so package caches (NuGet's, npm's) outlive the run.
type Toolchain struct {
	// Image is the toolchain's image; "" runs on the runner.
	Image string
	// Root is the repository's root; "" is the working directory.
	Root string
	// Home is the runner's directory mounted as HOME; "" is waas/home in
	// the user's cache directory.
	Home string
}

// toolchains are each type's toolchain image and its default version.
var toolchains = map[string][2]string{
	DotnetType: {"mcr.microsoft.com/dotnet/sdk", "9.0"},
	NxType:     {"node", "22"},
}

// ImageFor is typ's toolchain image for version: "9.0.x" is the tag 9.0,
// "" the type's default. A type without a toolchain has none: "".
func ImageFor(typ, version string) string {
	tc, ok := toolchains[typeName(typ)]
	if !ok {
		return ""
	}
	parts := strings.Split(strings.TrimPrefix(version, "v"), ".")
	for len(parts) > 0 && (parts[len(parts)-1] == "x" || parts[len(parts)-1] == "*" || parts[len(parts)-1] == "") {
		parts = parts[:len(parts)-1]
	}
	if len(parts) == 0 {
		return tc[0] + ":" + tc[1]
	}
	return tc[0] + ":" + strings.Join(parts, ".")
}

// typeName is typ as the toolchains know it: ".net" is dotnet.
func typeName(typ string) string {
	typ = strings.ToLower(typ)
	if typ == ".net" {
		return DotnetType
	}
	return typ
}

// containerHome is HOME inside the toolchain.
const containerHome = "/tmp/waas-home"

// Wrap is c run in t's image, its directory the same place under /src; c
// itself for no image. c's variables are handed to docker by name only, so
// no value shows in the command.
func (t Toolchain) Wrap(c command.Command) (command.Command, error) {
	if t.Image == "" {
		return c, nil
	}
	root := t.Root
	if root == "" {
		root = "."
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return c, err
	}
	dir := c.Dir
	if dir == "" {
		dir = "."
	}
	if dir, err = filepath.Abs(dir); err != nil {
		return c, err
	}
	rel, err := filepath.Rel(root, dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return c, fmt.Errorf("%s is outside the repository %s", dir, root)
	}
	home := t.Home
	if home == "" {
		cache, err := os.UserCacheDir()
		if err != nil {
			return c, err
		}
		home = filepath.Join(cache, "waas", "home")
	}
	if err := os.MkdirAll(home, 0o755); err != nil {
		return c, err
	}
	args := []string{"docker", "run", "--rm",
		"-v", root + ":/src", "-w", path.Join("/src", filepath.ToSlash(rel)),
		"-v", home + ":" + containerHome, "-e", "HOME=" + containerHome}
	if runtime.GOOS != "windows" {
		args = append(args, "--user", strconv.Itoa(os.Getuid())+":"+strconv.Itoa(os.Getgid()))
	}
	names := make([]string, 0, len(c.Env))
	for k := range c.Env {
		names = append(names, k)
	}
	slices.Sort(names)
	for _, k := range names {
		args = append(args, "-e", k)
	}
	args = append(args, t.Image)
	if c.Shell != "" {
		args = append(args, "sh", "-c", c.Shell)
	} else {
		args = append(args, c.Args...)
	}
	return command.Command{Args: args, Env: c.Env, Stdin: c.Stdin, Timeout: c.Timeout, Stream: c.Stream}, nil
}
