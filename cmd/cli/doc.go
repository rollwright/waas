// Package cli is the waas command: it does the data work of WaaS's
// workflows. It reads the services file, answers what a repository delivers,
// and routes a push to its environment. It prints JSON, and reports to the
// CI it runs in (package ci): inside GitHub Actions the step's outputs and
// summary, elsewhere the summary on stderr.
//
//	waas validate -f services
//	waas plan -f services/shop --catalog services/services --repository shop --branch dev
//	waas matrix -f services/shop --catalog services/services --repository shop
//	waas test --phase pre_build -f services --service api
//	waas gitops write --dir gitops --service api-staging --environment staging --image-tag build-12-sha-0bf6e22 --push
//
// A services file is YAML (.yaml, .yml) or JSON (.json), and a path may leave
// the extension off: "services" is services.yaml, services.yml or
// services.json, whichever exists.
package cli
