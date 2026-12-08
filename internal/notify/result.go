package notify

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Result is how one service's deploy ended, as waas deploy --result writes
// it: what a run's notice is made of.
type Result struct {
	Service     string `json:"service"`
	Environment string `json:"environment"`
	// Outcome is unchanged, promoted, built or build-needed; "" when the
	// deploy failed before it knew.
	Outcome string `json:"outcome"`
	// Status is success or failure.
	Status string `json:"status"`
	Image  string `json:"image,omitempty"`
}

// Changed is whether the deploy changed what runs: it built or promoted.
func (r Result) Changed() bool { return r.Outcome == "built" || r.Outcome == "promoted" }

// Line is r as a line of a notice.
func (r Result) Line() string {
	switch {
	case r.Status == Failure:
		return r.Service + ": ❌ failed"
	case r.Outcome == "unchanged":
		return r.Service + ": unchanged"
	case r.Image != "":
		return r.Service + ": " + r.Outcome + " " + r.Image
	}
	return r.Service + ": " + r.Outcome
}

// Write writes r to file as JSON.
func (r Result) Write(file string) error {
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return os.WriteFile(file, append(raw, '\n'), 0o644)
}

// Read is every result in dir's *.json files, its subdirectories' too (a
// CI's artifacts, one directory each), by service. No dir is no results:
// every deploy failed before writing one.
func Read(dir string) ([]Result, error) {
	var out []Result
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".json") {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var r Result
		if err := json.Unmarshal(raw, &r); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		out = append(out, r)
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Service < out[j].Service })
	return out, err
}

// Run is how a run of several deploys went.
type Run struct {
	// Status is failure when a deploy, or the job, failed; cancelled when the
	// job was; else success.
	Status string
	// Changed is whether any deploy changed what runs.
	Changed bool
	// Notify is whether the run is worth a notice: something changed, or
	// something failed.
	Notify bool
	// Environment is the deploys' environment, when they share one.
	Environment string
	// Lines is each deploy's line, by service.
	Lines []string
}

// Overall is the run results make. job is the deploy job's own result
// (success, failure, cancelled, skipped; "" unknown): a deploy that failed
// before it wrote its result fails the job.
func Overall(results []Result, job string) Run {
	run := Run{Status: Success}
	envs := map[string]bool{}
	for _, r := range results {
		envs[r.Environment] = true
		run.Changed = run.Changed || r.Changed()
		if r.Status == Failure {
			run.Status = Failure
		}
		run.Lines = append(run.Lines, r.Line())
	}
	switch {
	case run.Status == Failure, job == Failure:
		run.Status = Failure
	case job == Cancelled:
		run.Status = Cancelled
	}
	if len(envs) == 1 {
		run.Environment = results[0].Environment
	}
	run.Notify = run.Changed || run.Status != Success
	return run
}
