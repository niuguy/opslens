VERSION ?= dev
COMMIT ?= $(shell git rev-parse --short=12 HEAD 2>/dev/null || printf unknown)
BUILD_DATE ?= $(shell git show -s --format=%cI HEAD 2>/dev/null || printf unknown)
PUBLIC_MODULE ?=
VHS ?= vhs
LDFLAGS := -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.buildDate=$(BUILD_DATE)

.PHONY: build web-install web-build web-check format fmt-check test test-integration test-e2e test-e2e-live check eval-investigation verify-demo verify-demo-stack demo-up demo-status demo-down demo-reset demo-tapes-validate demo-tape-onboarding demo-tape-live demo-tape-readme package-release

build:
	mkdir -p dist
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/opslens ./cmd/opslens

web-install:
	npm --prefix web ci

web-build:
	npm --prefix web run build

web-check:
	npm --prefix web run check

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

verify-demo-stack: build
	OPSLENS_BIN=$(CURDIR)/dist/opslens sh scripts/verify-demo-stack.sh

demo-up:
	sh scripts/demo-stack.sh up

demo-status:
	sh scripts/demo-stack.sh status

demo-down:
	sh scripts/demo-stack.sh down

demo-reset:
	sh scripts/demo-stack.sh reset

demo-tapes-validate:
	command -v "$(VHS)" >/dev/null
	$(VHS) validate examples/demo/tapes/*.tape

demo-tape-onboarding: build demo-tapes-validate
	mkdir -p dist/vhs
	$(VHS) examples/demo/tapes/onboarding.tape

demo-tape-live: build demo-tapes-validate
	@test -n "$$OPENAI_API_KEY" || (echo "OPENAI_API_KEY is required for the live recording" >&2; exit 1)
	$(MAKE) demo-up
	mkdir -p dist/vhs
	$(VHS) examples/demo/tapes/live-investigation.tape

demo-tape-readme: build demo-tapes-validate
	@test -n "$$OPENAI_API_KEY" || (echo "OPENAI_API_KEY is required for the README recording" >&2; exit 1)
	$(MAKE) demo-up
	mkdir -p docs/assets
	$(VHS) examples/demo/tapes/readme-investigation.tape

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
