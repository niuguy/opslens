.PHONY: build test test-integration test-e2e check eval-investigation verify-demo

build:
	CGO_ENABLED=0 go build -trimpath -o dist/opslens ./cmd/opslens

test:
	go test ./...

test-integration:
	go test ./internal/cli -run Integration -count=1

test-e2e:
	go test ./e2e -count=1

eval-investigation:
	go run ./cmd/opslens eval investigation eval/investigations.json

verify-demo:
	sh scripts/verify-demo.sh

check:
	gofmt -w $$(find . -name '*.go' -not -path './vendor/*')
	go vet ./...
	go test ./...
