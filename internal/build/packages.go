package build

import (
	"errors"
	"os"

	"github.com/rollwright/waas/internal/env"
)

// NuGetAuth is the variable the nuget_auth build secret is read from.
const NuGetAuth = "NUGET_AUTH"

// GitHubPackages are the build secrets that give an image build read access
// to GitHub Packages with $WAAS_PACKAGE_TOKEN as user: github_token, the
// token, and nuget_auth, NuGet's "Username=<user>;Password=<token>", which
// it sets in $NUGET_AUTH. The restore's NuGet sources get the same
// credentials (Settings.PackageUser, PackageToken). Secrets never become
// build arguments, which stay in the image's history.
func GitHubPackages(user string) ([]string, error) {
	token := env.Get(env.PackageToken, "")
	if token == "" {
		return nil, errors.New("GitHub Packages: $" + env.PackageToken + " is not set")
	}
	if err := os.Setenv(NuGetAuth, "Username="+user+";Password="+token); err != nil {
		return nil, err
	}
	return []string{"id=github_token,env=" + env.PackageToken, "id=nuget_auth,env=" + NuGetAuth}, nil
}
