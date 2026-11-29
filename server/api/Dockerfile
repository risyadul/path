FROM golang:1.26.11-alpine3.23 AS build
# Built from the repository root; server/go.mod replaces the spec module with ../spec.
WORKDIR /src/server
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
COPY spec/go.mod spec/go.sum /src/spec/
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY spec /src/spec
COPY server/internal ./internal
COPY server/api ./api
RUN go build -trimpath -ldflags="-s -w" -o /out/api ./api

FROM alpine:3.23.8
COPY --from=build /out/api /usr/local/bin/api
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/api"]
