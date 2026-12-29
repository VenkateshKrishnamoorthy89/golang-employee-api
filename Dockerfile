FROM golang:1.26.2-alpine AS builder

WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download

COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -mod=readonly -o /out/api ./cmd/api \
    && CGO_ENABLED=0 go build -trimpath -mod=readonly -o /out/migrate ./cmd/migrate \
    && CGO_ENABLED=0 go build -trimpath -mod=readonly -o /out/provision-admin ./cmd/provision-admin

FROM alpine:3.22

WORKDIR /app
COPY --from=builder /out/ ./
USER 10001:10001
EXPOSE 8080
CMD ["/app/api"]
