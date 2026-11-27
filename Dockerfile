FROM golang:1.26.11-alpine3.24@sha256:ecb67f987aa1a57794c91d19ade7ae0209f2f0f5496aaef9e6ae85ddf92d02ab AS builder

WORKDIR /app

COPY go.mod go.sum ./

RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build -o marcatempo .

RUN CGO_ENABLED=0 GOOS=linux go build -o make_admin scripts/make_admin.go
RUN CGO_ENABLED=0 GOOS=linux go build -o make_system_admin scripts/make_system_admin.go
RUN CGO_ENABLED=0 GOOS=linux go build -o identity_links ./cmd/identity-links
RUN CGO_ENABLED=0 GOOS=linux go build -o oidc_check ./cmd/oidc-check
RUN CGO_ENABLED=0 GOOS=linux go build -o integration_schema ./cmd/integration-schema
RUN CGO_ENABLED=0 GOOS=linux go build -o people_schema ./cmd/people-schema

RUN CGO_ENABLED=0 GOOS=linux go build -o insert_device_record scripts/insert_device_record.go
RUN CGO_ENABLED=0 GOOS=linux go build -o import_anviz_extract scripts/import_anviz_extract.go
RUN CGO_ENABLED=0 GOOS=linux go build -o fix_anviz_extract_dst scripts/fix_anviz_extract_dst.go

FROM builder AS checks
RUN go test -skip '^TestResolverValidationCopy' . ./internal/... ./cmd/...
RUN go test ./scripts/migrate_badge_history.go ./scripts/migrate_badge_history_test.go \
    && go test ./scripts/reassign_badge.go ./scripts/reassign_badge_test.go
RUN cd scripts && go mod download \
    && go test replace_device_from_extract.go replace_device_from_extract_test.go \
    && go build -o /tmp/replace_device_from_extract replace_device_from_extract.go

FROM checks AS security-audit
RUN go install golang.org/x/vuln/cmd/govulncheck@v1.10.0

FROM alpine:3.24.4@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf

RUN apk upgrade --no-cache \
    && apk add --no-cache tzdata ca-certificates
ENV TZ=Europe/Rome

WORKDIR /app

COPY --from=builder /app/marcatempo .
COPY --from=builder /app/make_admin .
COPY --from=builder /app/make_system_admin .
COPY --from=builder /app/identity_links .
COPY --from=builder /app/oidc_check .
COPY --from=builder /app/integration_schema .
COPY --from=builder /app/people_schema .
COPY --from=builder /app/insert_device_record .
COPY --from=builder /app/import_anviz_extract .
COPY --from=builder /app/fix_anviz_extract_dst .

COPY admin.html admin.css index.html index.css system_admin.html system_admin.css ./
COPY people_admin.html people_admin.css people_admin.js ./

EXPOSE 8080

CMD ["./marcatempo"]
