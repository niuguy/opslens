FROM golang:1.25.0-alpine AS build

WORKDIR /src
COPY go.mod go.sum ./
COPY examples/demo/cmd/incident-generator ./examples/demo/cmd/incident-generator
RUN CGO_ENABLED=0 GOOS=linux go build \
    -trimpath \
    -ldflags="-s -w" \
    -o /out/incident-generator \
    ./examples/demo/cmd/incident-generator

FROM scratch

COPY --from=build /out/incident-generator /incident-generator
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/incident-generator"]
