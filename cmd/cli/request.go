package cli

import (
	"fmt"

	"github.com/spf13/pflag"

	"github.com/rollwright/waas/internal/services"
)

// requestFlags are the flags saying which repository asks, and where its
// services file is.
func requestFlags(fs *pflag.FlagSet, r *services.Request) {
	fs.StringVarP(&r.File, "file", "f", "", "the repository's services file, YAML or JSON, the extension optional; it need not exist")
	fs.StringVar(&r.Catalog, "catalog", "", "shared services file, YAML or JSON, a repository without its own is looked up in")
	fs.StringVar(&r.Repository, "repository", "", "the repository's name, looked up in the catalog (default: the CI's, else the git repository's directory)")
	fs.StringVar(&r.Service, "service", "", "the service a polyrepo deploys as")
	fs.BoolVar(&r.Monorepo, "monorepo", true, "the repository deploys several services")
	fs.BoolVar(&r.ByName, "by-name", false, "skip the files: deploy --service by its name alone")
}

func checkRequest(cmd string, r services.Request) error {
	if r.File == "" && !r.ByName {
		return fmt.Errorf("%s: -f is required (or --by-name)", cmd)
	}
	if !r.Monorepo && r.Service == "" {
		return fmt.Errorf("%s: a polyrepo (--monorepo=false) needs --service", cmd)
	}
	return nil
}

// fill sets what r leaves unset from the CI: its repository.
func (a *app) fill(r *services.Request) {
	if r.Repository == "" {
		r.Repository = a.ci.Repository()
	}
}
