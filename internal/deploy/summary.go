package deploy

import (
	"fmt"
	"path"
	"strings"
)

// Row is a deployment, as its summary shows it.
type Row struct {
	Service, Environment string
	// Image is the image as the target writes it.
	Image  string
	Commit string
	// Result is how it went: built and signed, unchanged, ….
	Result string
	// File is the values file.
	File string
	// DashboardURL links the deployment; {environment} and {app} (the
	// values file's name) are filled in. "": no link.
	DashboardURL string
}

// Summary is r as a small table, with a link to it when there is a
// dashboard.
func Summary(r Row) string {
	commit := r.Commit
	if len(commit) > 7 {
		commit = commit[:7]
	}
	var b strings.Builder
	b.WriteString("## Deploy\n\n| | |\n|---|---|\n")
	for _, row := range [][2]string{
		{"Service", "`" + r.Service + "`"},
		{"Environment", r.Environment},
		{"Image", "`" + r.Image + "`"},
		{"Commit", "`" + commit + "`"},
		{"Result", r.Result},
		{"GitOps", "`" + r.File + "`"},
	} {
		fmt.Fprintf(&b, "| %s | %s |\n", row[0], row[1])
	}
	if r.DashboardURL != "" {
		app := strings.TrimSuffix(strings.TrimSuffix(path.Base(r.File), ".yaml"), ".yml")
		url := strings.NewReplacer("{environment}", r.Environment, "{app}", app).Replace(r.DashboardURL)
		fmt.Fprintf(&b, "\n[View the deployment](%s)\n", url)
	}
	return b.String()
}
