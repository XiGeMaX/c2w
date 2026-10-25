APP := duty-attendance
RESET_APP := reset-admin-password
GO ?= go

.PHONY: build run test test-race fmt vet check clean

build:
	mkdir -p bin
	CGO_ENABLED=0 $(GO) build -trimpath -o bin/$(APP) ./cmd/server
	CGO_ENABLED=0 $(GO) build -trimpath -o bin/$(RESET_APP) ./cmd/reset-admin-password

run:
	$(GO) run ./cmd/server

test:
	$(GO) test ./...

test-race:
	$(GO) test -race ./...

fmt:
	$(GO) fmt ./...

vet:
	$(GO) vet ./...

check: fmt vet test

clean:
	$(GO) clean

