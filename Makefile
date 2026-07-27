VERSION ?= dev
COMMIT ?= $(shell git rev-parse --short=12 HEAD 2>/dev/null || printf unknown)
BUILD_DATE ?= $(shell git show -s --format=%cI HEAD 2>/dev/null || printf unknown)
PUBLIC_MODULE ?=
LDFLAGS := -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.buildDate=$(BUILD_DATE)

.PHONY: build format fmt-check test test-integration test-e2e test-e2e-live check eval-investigation verify-demo package-release

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/opslens ./cmd/opslens

format:
	gofmt -w $$(find . -name '*.go' -not -path './vendor/*')

fmt-check:
	test -z "$$(gofmt -l .)"

test:
	go test ./...

test-integration:
	go test ./internal/cli -run Integration -count=1

test-e2e:
	go test ./e2e -count=1

test-e2e-live:
	OPSLENS_LIVE_GRAFANA_E2E=1 go test ./e2e -run '^TestOpsLensLiveInvestigationViaGrafanaLoki$$' -count=1 -v

eval-investigation:
	go run ./cmd/opslens eval investigation eval/investigations.json

verify-demo:
	sh scripts/verify-demo.sh

check:
	$(MAKE) fmt-check
	go vet ./...
	go test ./...

package-release:
	go run ./scripts/release \
		-version "$(VERSION)" \
		-commit "$(COMMIT)" \
		-build-date "$(BUILD_DATE)" \
		-module "$(PUBLIC_MODULE)"
