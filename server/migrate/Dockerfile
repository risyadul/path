FROM golang:1.26.11-alpine3.23 AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
COPY go.mod go.sum ./
RUN go mod download
COPY internal ./internal
COPY migrate ./migrate
RUN go build -trimpath -ldflags="-s -w" -o /out/migrate ./migrate

FROM alpine:3.23.8
COPY --from=build /out/migrate /usr/local/bin/migrate
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/migrate"]
