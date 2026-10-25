# syntax=docker/dockerfile:1.7

FROM golang:1.27-alpine AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build \
    -trimpath \
    -ldflags="-s -w" \
    -o /out/duty-attendance \
    ./cmd/server
RUN CGO_ENABLED=0 GOOS=linux go build \
    -trimpath \
    -ldflags="-s -w" \
    -o /out/reset-admin-password \
    ./cmd/reset-admin-password

FROM gcr.io/distroless/static-debian12:nonroot

WORKDIR /app
COPY --from=build /out/duty-attendance /app/duty-attendance
COPY --from=build /out/reset-admin-password /app/reset-admin-password

ENV LISTEN_ADDR=0.0.0.0:8080 \
    DATABASE_PATH=/data/attendance.db \
    COOKIE_SECURE=false \
    LOG_LEVEL=info

VOLUME ["/data"]
EXPOSE 8080

USER nonroot:nonroot
ENTRYPOINT ["/app/duty-attendance"]

