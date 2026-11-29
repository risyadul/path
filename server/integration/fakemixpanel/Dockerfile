# Test-only fake of Mixpanel's Query API (server/integration/testdata/parity.compose.yml).
FROM golang:1.26.11-alpine3.23 AS build
WORKDIR /src/server
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
COPY server/go.mod server/go.sum ./
COPY server/integration/fakemixpanel ./integration/fakemixpanel
RUN go build -trimpath -ldflags="-s -w" -o /out/fakemixpanel ./integration/fakemixpanel

FROM alpine:3.23.8
COPY --from=build /out/fakemixpanel /usr/local/bin/fakemixpanel
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/fakemixpanel"]
