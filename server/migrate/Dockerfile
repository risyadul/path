FROM golang:1.26.11-alpine3.23 AS build
# Built from the repository root; server/go.mod replaces the spec module with ../spec.
WORKDIR /src/server
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
COPY spec/go.mod spec/go.sum /src/spec/
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/internal ./internal
COPY server/migrate ./migrate
RUN go build -trimpath -ldflags="-s -w" -o /out/migrate ./migrate

FROM alpine:3.23.8
COPY --from=build /out/migrate /usr/local/bin/migrate
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/migrate"]
