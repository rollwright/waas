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

// Result is how one service's delivery ended, as waas deliver --result writes
// it: what a run's notice is made of.
type Result struct {
	Service     string `json:"service"`
	Environment string `json:"environment"`
	// Outcome is unchanged, promoted or built; "" when the
	// deliver failed before it knew.
	Outcome string `json:"outcome"`
	// Status is success or failure.
	Status string `json:"status"`
	Image  string `json:"image,omitempty"`
	// Tag is the image tag the run delivers; Duration how long it took, in
	// seconds.
	Tag      string `json:"tag,omitempty"`
	Duration int    `json:"duration"`
	// ServiceType is the service's type, for its record.
	ServiceType string `json:"service_type,omitempty"`
}

// ReadOne is the result in file.
func ReadOne(file string) (Result, error) {
	var r Result
	raw, err := os.ReadFile(file)
	if err != nil {
		return r, err
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return r, fmt.Errorf("%s: %w", file, err)
	}
	return r, nil
}

// Changed is whether the delivery changed what runs: it built or promoted.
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

// Write writes r to file as JSON, its directory made when missing.
func (r Result) Write(file string) error {
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return os.WriteFile(file, append(raw, '\n'), 0o644)
}

// Read is every result in dir's *.json files, its subdirectories' too (a
// CI's artifacts, one directory each), by service. No dir is no results:
// every delivery failed before writing one.
func Read(dir string) ([]Result, error) {
	var out []Result
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".json") {
			return err
		}
		r, err := ReadOne(path)
		out = append(out, r)
		return err
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Service < out[j].Service })
	return out, err
}

// Run is how a run of several deliveries went.
type Run struct {
	// Status is failure when a delivery, or the job, failed; cancelled when the
	// job was; else success.
	Status string
	// Changed is whether any delivery changed what runs.
	Changed bool
	// Notify is whether the run is worth a notice: something changed, or
	// something failed.
	Notify bool
	// Environment is the deliveries' environment, when they share one.
	Environment string
	// Lines is each delivery's line, by service.
	Lines []string
}

// Expect adds a failed result for each service in want that results lack:
// a delivery that failed before it wrote one, where the CI can't say so.
func Expect(results []Result, want []string) []Result {
	have := map[string]bool{}
	for _, r := range results {
		have[r.Service] = true
	}
	for _, s := range want {
		if !have[s] {
			results = append(results, Result{Service: s, Status: Failure})
		}
	}
	sort.Slice(results, func(i, j int) bool { return results[i].Service < results[j].Service })
	return results
}

// Overall is the run results make. job is the delivery job's own result
// (success, failure, cancelled, skipped; "" unknown): a delivery that failed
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
