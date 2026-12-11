# The waas CLI. The workflows run these targets too, so a check that passes
# here passes in CI.

# Version stamping — reads from git; CI injects the same flags.
GIT_VERSION := $(shell git describe --tags --match 'v*' --always 2>/dev/null || echo "dev")
GIT_COMMIT  := $(shell git rev-parse --short HEAD 2>/dev/null || echo "none")
GIT_DATE    := $(shell date -u +"%Y-%m-%dT%H:%M:%SZ")

WAAS_LDFLAGS := -X github.com/rollwright/waas/cmd/cli.Version=$(GIT_VERSION) \
               -X github.com/rollwright/waas/cmd/cli.Commit=$(GIT_COMMIT) \
               -X github.com/rollwright/waas/cmd/cli.Date=$(GIT_DATE)
# The platforms a release ships, as os/arch.
PLATFORMS := linux/amd64 linux/arm64 darwin/amd64 darwin/arm64

UI_LDFLAGS := -X main.Version=$(GIT_VERSION)

.PHONY: check fmt vet test e2e build dist clean release ui ui-check build-ui run-ui image-ui chart-check chart-ui manifest-ui

# check is what a pull request must pass: formatted, vetted, tested.
check: vet test
	@test -z "$$(gofmt -l .)" || { echo "not formatted (run make fmt):"; gofmt -l .; exit 1; }

fmt:
	gofmt -w .

vet:
	go vet ./...

test:
	go test ./...

# e2e delivers with the waas binary, as a CI does: plan, deliver, promote,
# notify, against a registry and GitOps repository of its own. It needs git
# and Docker; with jig installed, a test runs in its cluster too.
e2e:
	go test -tags e2e -count=1 -v ./e2e/

# build puts waas for this machine in bin/.
build: fmt
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w $(WAAS_LDFLAGS)" -o bin/waas ./cmd/waas
	@echo "✅ waas built: successfully"

# dist builds the release binaries, waas-<os>-<arch>, and their checksums.
dist: clean
	@mkdir -p dist
	@for target in $(PLATFORMS); do \
		os=$${target%/*}; arch=$${target#*/}; \
		echo "waas-$$os-$$arch"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags "-s -w $(WAAS_LDFLAGS)" \
			-o dist/waas-$$os-$$arch ./cmd/waas || exit 1; \
	done
	cd dist && sha256sum waas-* > checksums.txt

clean:
	rm -rf bin dist

# ui builds the frontend into internal/ui/web/dist, where waas-ui embeds it.
ui:
	cd ui && npm ci --no-audit --no-fund && npm run build

# ui-check typechecks the frontend.
ui-check:
	cd ui && npm ci --no-audit --no-fund && npm run typecheck

# build-ui puts waas-ui, its frontend built and embedded, in bin/.
build-ui: ui
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w $(UI_LDFLAGS)" -o bin/waas-ui ./cmd/waas-ui

# run-ui builds the UI and runs it here, in memory, with a key made for the
# run: PORT (default 8080); SEED=1 records sample deliveries. Ctrl-C stops it.
run-ui: build-ui
	@PORT="$(PORT)" SEED="$(SEED)" LOGIN="$(LOGIN)" hack/run-ui.sh

# image-ui builds the waas-ui image, tagged UI_IMAGE (default waas-ui:dev).
UI_IMAGE ?= waas-ui:dev
image-ui:
	docker build -f cmd/waas-ui/Dockerfile --build-arg VERSION=$(GIT_VERSION) -t $(UI_IMAGE) .

# chart-check lints the waas-ui chart and renders it with every option on.
chart-check:
	helm lint charts/waas-ui -f charts/waas-ui/ci/test-values.yaml
	helm template waas-ui charts/waas-ui -f charts/waas-ui/ci/test-values.yaml > /dev/null

# chart-ui packages the waas-ui chart as VERSION (vX.Y.Z), its image the
# same release, into dist/.
chart-ui:
	@test -n "$(VERSION)" || { echo "VERSION is required, such as v1.2.3"; exit 1; }
	@mkdir -p dist
	helm package charts/waas-ui --version "$(VERSION:v%=%)" --app-version "$(VERSION)" -d dist

# manifest-ui renders the packaged chart (chart-ui) as one file for kubectl
# apply, dist/waas-ui.yaml: in memory, its keys the Secret waas-ui-keys.
manifest-ui: chart-ui
	helm template waas-ui "dist/waas-ui-$(VERSION:v%=%).tgz" --set keys.secret=waas-ui-keys > dist/waas-ui.yaml

# release tags VERSION (vX.Y.Z) on a commit off main whose references to
# WaaS's own workflows, actions and files pin VERSION; pushing the tag
# releases it. See hack/release.sh.
release:
	@sh hack/release.sh "$(VERSION)"
