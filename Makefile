BIN := winget-dl
VERSION ?= $(shell date -u +v%Y.%m.%d)
LDFLAGS := -s -w -X winget-dl/internal/app.version=$(VERSION)

.PHONY: build build-linux test clean

build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN).exe .

build-linux:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN) .

test:
	go test ./...

clean:
	rm -f $(BIN) $(BIN).exe
	rm -rf dist
