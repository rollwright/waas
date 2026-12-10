// Package cli is the waas command: validate a services file, plan a push,
// deliver each service of the plan, then notify once. It prints JSON, and
// reports to the CI it runs in (package ci): inside GitHub Actions the step's
// outputs and summary, elsewhere the summary on stderr.
//
//	waas validate -f services
//	waas plan --services-dir services --catalog services --gitops-repo acme/gitops > plan.json
//	waas deliver --plan plan.json --service api --gitops-repo acme/gitops --result results/api.json
//	waas notify --results results
//
// A services file is YAML (.yaml, .yml) or JSON (.json), and a path may leave
// the extension off: "services" is services.yaml, services.yml or
// services.json, whichever exists.
package cli
