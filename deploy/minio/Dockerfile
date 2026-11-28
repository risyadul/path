FROM golang:1.26.11-alpine3.23 AS build
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
RUN go install -p 2 -trimpath -ldflags="-s -w -X github.com/minio/minio/cmd.Version=2025-10-15T17:29:55Z -X github.com/minio/minio/cmd.ReleaseTag=RELEASE.2025-10-15T17-29-55Z" \
    github.com/minio/minio@RELEASE.2025-10-15T17-29-55Z && \
    go install -p 2 -trimpath -ldflags="-s -w -X github.com/minio/mc/cmd.Version=2025-08-13T08:35:41Z -X github.com/minio/mc/cmd.ReleaseTag=RELEASE.2025-08-13T08-35-41Z" \
    github.com/minio/mc@RELEASE.2025-08-13T08-35-41Z && \
    go clean -cache -modcache

FROM alpine:3.23.8
COPY --from=build /go/bin/minio /go/bin/mc /usr/local/bin/
COPY start.sh /usr/local/bin/path-minio
ENV HOME=/home/path
RUN chmod 755 /usr/local/bin/path-minio && mkdir -p /data /home/path && chown 65532:65532 /data /home/path
USER 65532:65532
EXPOSE 9000 9001
ENTRYPOINT ["/usr/local/bin/path-minio"]
