package image

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	clibuild "github.com/rollwright/waas/cmd/cli/build"
	"github.com/rollwright/waas/cmd/cli/test"
	"github.com/rollwright/waas/internal/build"
	"github.com/rollwright/waas/internal/ci"
	"github.com/rollwright/waas/internal/services"
	"github.com/rollwright/waas/internal/tests"
)

// buildCmd is waas image build.
func buildCmd(getCI func() ci.Context) *cobra.Command {
	var p clibuild.Flags
	var img build.Image
	var buildArgs []string
	var list, log string
	var o tests.Options
	cmd := &cobra.Command{
		Use:   "build IMAGE",
		Short: "build an image and push it; with post_build tests, push it only once they pass",
		Long: `Builds IMAGE (registry/name:tag) from --dockerfile with docker buildx, or
docker build where buildx isn't there, and pushes it.

The project flags (--type and those it reads) give the image the type's build
arguments: dotnet ASPNETCORE_ENVIRONMENT, BUILD_CONFIGURATION and SERVICE_DIR,
nx NX_PROJECT. --build-arg adds more, or sets one of those. --secret passes a
build secret (id=<name>,env=<variable> or id=<name>,src=<file>), which a
Dockerfile reads with RUN --mount=type=secret: never a build argument, which
stays in the image's history.

With post_build tests in --tests (a plan entry's "tests"), every path they
name is checked first; the image is built into the local Docker, the tests
run on it, and it is pushed only when they pass. A failed build's error lines
go to the CI's summary.`,
		Example: `  waas image build reg/p/web:build-12-sha-0bf6e22 --dockerfile Dockerfile \
    --type nx --nx-project web --environment staging --tests "$TESTS"`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, c := cmd.Context(), getCI()
			proj, err := p.Project()
			if err != nil {
				return err
			}
			extra, err := pairs(buildArgs)
			if err != nil {
				return err
			}
			o.Root = p.Root() // the tests' paths start there too
			o.Toolchain = proj.Toolchain()
			img.Ref = args[0]
			img = img.WithBuildArgs(proj.BuildArgs()).WithBuildArgs(extra)

			all, err := services.ParseTests(list)
			if err != nil {
				return err
			}
			post := tests.Of(all, services.PostBuild)
			if len(post) > 0 {
				if err := tests.Check(o, all); err != nil {
					return err
				}
				img.Load = true
			}

			out := cmd.OutOrStdout()
			if log != "" {
				f, err := os.Create(log)
				if err != nil {
					return err
				}
				defer f.Close()
				out = io.MultiWriter(out, f)
			}
			buildx, with := build.Buildx(ctx), "docker buildx"
			if !buildx {
				with = "docker build"
			}
			fmt.Fprintf(cmd.OutOrStdout(), "ℹ️ Building %s with %s\n", img.Ref, with)
			if err := img.Build(ctx, buildx, out); err != nil {
				return clibuild.Failure(c, "Image build of "+img.Ref, err)
			}
			if len(post) > 0 {
				o.Phase, o.Image, o.Out = services.PostBuild, img.Ref, cmd.OutOrStdout()
				if err := test.Run(ctx, c, post, o); err != nil {
					return fmt.Errorf("%s not pushed: %w", img.Ref, err)
				}
				if err := img.Push(ctx, out); err != nil {
					return clibuild.Failure(c, "Pushing "+img.Ref, err)
				}
			}
			fmt.Fprintln(cmd.OutOrStdout(), "✅ Built and pushed", img.Ref)
			return c.Output([2]string{"image", img.Ref})
		},
	}
	p.Bind(cmd.Flags())
	f := cmd.Flags()
	f.StringVarP(&img.Dockerfile, "dockerfile", "d", "Dockerfile", "the Dockerfile")
	f.StringVar(&img.Context, "context", ".", "the build context")
	f.StringVar(&img.Target, "target", "", "the Dockerfile stage to build (default: the last)")
	f.StringArrayVar(&buildArgs, "build-arg", nil, "a build argument, KEY=VALUE; repeat for more")
	f.StringArrayVar(&img.Secrets, "secret", nil, "a build secret, id=<name>,env=<variable> or id=<name>,src=<file>; repeat for more")
	f.StringVar(&list, "tests", "", `the service's tests as JSON, a plan entry's "tests": its post_build ones run on the image before the push`)
	f.StringVar(&o.Service, "service", "", "the service, WAAS_SERVICE for the tests")
	f.StringVar(&o.Jig, "jig", "jig", "the jig binary, for jig tests")
	f.StringVar(&log, "log", "", "a file to write the build's output to as well")
	return cmd
}

// pairs is each KEY=VALUE as a pair.
func pairs(list []string) ([][2]string, error) {
	out := make([][2]string, 0, len(list))
	for _, kv := range list {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || k == "" {
			return nil, fmt.Errorf("--build-arg %q: KEY=VALUE", kv)
		}
		out = append(out, [2]string{k, v})
	}
	return out, nil
}
