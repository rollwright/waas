// Package cmdutil holds what waas's commands share: the flags saying which
// repository asks and where its services file is, and printing results.
package cmdutil

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/spf13/pflag"

	"github.com/rollwright/waas/internal/ci"
	"github.com/rollwright/waas/internal/services"
)

// RequestFlags are the flags saying which repository asks, and where its
// services file is.
func RequestFlags(fs *pflag.FlagSet, r *services.Request) {
	fs.StringVarP(&r.File, "file", "f", "", "the repository's services file, YAML or JSON, the extension optional; it need not exist")
	fs.StringVar(&r.Catalog, "catalog", "", "shared services file, YAML or JSON, a repository without its own is looked up in")
	fs.StringVar(&r.Repository, "repository", "", "the repository's name, looked up in the catalog (default: the CI's, else the git repository's directory)")
	fs.StringVar(&r.Service, "service", "", "the service a polyrepo delivers as")
	fs.BoolVar(&r.Monorepo, "monorepo", true, "the repository delivers several services")
	fs.BoolVar(&r.ByName, "by-name", false, "skip the files: deliver --service by its name alone")
}

// CheckRequest checks r as cmd was given it.
func CheckRequest(cmd string, r services.Request) error {
	if r.File == "" && !r.ByName {
		return fmt.Errorf("%s: -f is required (or --by-name)", cmd)
	}
	if !r.Monorepo && r.Service == "" {
		return fmt.Errorf("%s: a polyrepo (--monorepo=false) needs --service", cmd)
	}
	return nil
}

// Fill sets what r leaves unset from c: its repository.
func Fill(r *services.Request, c ci.Context) {
	if r.Repository == "" {
		r.Repository = c.Repository()
	}
}

// SourceOf names where m's services came from: the file, or the service
// name alone.
func SourceOf(m *services.Matrix) string {
	if m.Source == "" {
		return "the service name"
	}
	return m.Source
}

// PrintJSON writes v to w as indented JSON.
func PrintJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
