FROM golang:1.26.11-alpine3.23 AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
COPY go.mod go.sum ./
RUN go mod download
COPY internal ./internal
COPY collector ./collector
RUN go build -trimpath -ldflags="-s -w" -o /out/collector ./collector

FROM alpine:3.23.8
COPY --from=build /out/collector /usr/local/bin/collector
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/collector"]
