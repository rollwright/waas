package build

import (
	"context"
	"fmt"
	"io"

	"github.com/rollwright/waas/internal/command"
)

// Image is an image build: Dockerfile in Context, tagged Ref.
type Image struct {
	// Ref is the image, registry/name:tag.
	Ref        string
	Dockerfile string
	// Context is the build context; "" is the working directory.
	Context string
	// Target is the Dockerfile stage to build; "" is the last.
	Target string
	// BuildArgs are the build arguments, in order.
	BuildArgs [][2]string
	// Secrets are build secrets as docker takes them: id=<name>,env=<var>
	// or id=<name>,src=<file>. Never build arguments: those stay in the
	// image's history.
	Secrets []string
	// Load keeps the image in the local Docker, unpushed, for tests to
	// run on; Push pushes it after.
	Load bool
}

// Buildx reports whether docker buildx is there.
func Buildx(ctx context.Context) bool {
	return command.Succeeds(ctx, command.Args("docker", "buildx", "version"))
}

// Commands build the image: with buildx, one build that pushes (or loads);
// without, docker build, then docker push unless loading. Plain docker
// gets BuildKit, which secrets need.
func (i Image) Commands(buildx bool) []command.Command {
	ctxDir := i.Context
	if ctxDir == "" {
		ctxDir = "."
	}
	var args []string
	if buildx {
		out := "--push"
		if i.Load {
			out = "--load"
		}
		args = []string{"docker", "buildx", "build", out, "--progress=plain"}
	} else {
		args = []string{"docker", "build"}
	}
	args = append(args, "-t", i.Ref, "-f", i.Dockerfile)
	if i.Target != "" {
		args = append(args, "--target", i.Target)
	}
	for _, kv := range i.BuildArgs {
		args = append(args, "--build-arg", kv[0]+"="+kv[1])
	}
	for _, s := range i.Secrets {
		args = append(args, "--secret", s)
	}
	build := command.Command{Args: append(args, ctxDir)}
	if buildx {
		return []command.Command{build}
	}
	build.Env = map[string]string{"DOCKER_BUILDKIT": "1"}
	if i.Load {
		return []command.Command{build}
	}
	return []command.Command{build, i.pushCommand()}
}

func (i Image) pushCommand() command.Command { return command.Args("docker", "push", i.Ref) }

// Build runs the image's commands, their output streamed to out. A failed
// command's error is a *Failed.
func (i Image) Build(ctx context.Context, buildx bool, out io.Writer) error {
	if i.Ref == "" || i.Dockerfile == "" {
		return fmt.Errorf("an image build needs the image and its Dockerfile")
	}
	for _, c := range i.Commands(buildx) {
		if err := runLogged(ctx, c, out); err != nil {
			return err
		}
	}
	return nil
}

// Push pushes a loaded image.
func (i Image) Push(ctx context.Context, out io.Writer) error {
	return runLogged(ctx, i.pushCommand(), out)
}

// WithBuildArgs is i with args set over its build arguments: a key there
// already takes the new value.
func (i Image) WithBuildArgs(args [][2]string) Image {
	i.BuildArgs = withArgs(i.BuildArgs, args)
	return i
}

// Docker builds on this machine: the project's commands, then the image
// with buildx where it is installed, else docker build.
type Docker struct{}

// Project builds p; a type without a project build does nothing.
func (Docker) Project(ctx context.Context, p Project, out io.Writer) error {
	if _, none := p.(None); none {
		return nil
	}
	return Run(ctx, p, out)
}

// Image builds img, and pushes it unless img.Load.
func (Docker) Image(ctx context.Context, img Image, out io.Writer) error {
	return img.Build(ctx, Buildx(ctx), out)
}

// Push pushes a loaded img.
func (Docker) Push(ctx context.Context, img Image, out io.Writer) error {
	return img.Push(ctx, out)
}
