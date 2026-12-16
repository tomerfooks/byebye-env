VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null)

build:
	go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o byebye-env .

test:
	go vet ./... && go test ./...

.PHONY: build test
