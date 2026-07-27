.PHONY: build test test-integration test-e2e test-e2e-live check eval-investigation verify-demo

build:
	CGO_ENABLED=0 go build -trimpath -o dist/opslens ./cmd/opslens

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
	gofmt -w $$(find . -name '*.go' -not -path './vendor/*')
	go vet ./...
	go test ./...
