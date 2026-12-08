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

.PHONY: check fmt vet test build dist clean release

# check is what a pull request must pass: formatted, vetted, tested.
check: vet test
	@test -z "$$(gofmt -l .)" || { echo "not formatted (run make fmt):"; gofmt -l .; exit 1; }

fmt:
	gofmt -w .

vet:
	go vet ./...

test:
	go test ./...

# build puts waas for this machine in bin/.
build:
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w $(WAAS_LDFLAGS)" -o bin/waas ./cmd/waas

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

# release tags VERSION (vX.Y.Z) on a commit off main whose references to
# WaaS's own workflows, actions and files pin VERSION; pushing the tag
# releases it. See hack/release.sh.
release:
	@sh hack/release.sh "$(VERSION)"
