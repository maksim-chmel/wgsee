# Settings (override: make deploy HOST=user@192.168.1.10)
HOST       ?= user@homeserver
GOARCH     ?= amd64
BIN_DIR    ?= /usr/local/bin

LDFLAGS     = -X main.version=$$(git describe --tags --always 2>/dev/null || echo dev)

.PHONY: build install linux deploy run test check cover integration tidy

build:
	go build -ldflags "$(LDFLAGS)" -o wgtui .

# Install on this machine: afterwards just run `wgtui`
install: build
	@command -v qrencode >/dev/null || echo "note: install qrencode (apt/dnf/pacman) to show QR codes with 'c'"
	sudo install -m 755 wgtui $(BIN_DIR)/wgtui

test:
	go test -race ./...

cover:
	go test -race -coverprofile=cover.out ./... && go tool cover -func=cover.out | tail -1

# Add, disable, enable and delete a peer on a real WireGuard interface, in a
# throwaway network namespace. Needs root and the wireguard kernel module.
integration:
	go test -c -tags integration -o /tmp/wgtui-peers.test ./internal/peers
	sudo ip netns add wgtui-test
	sudo ip netns exec wgtui-test /tmp/wgtui-peers.test -test.run Integration -test.v; \
	status=$$?; sudo ip netns del wgtui-test; rm -f /tmp/wgtui-peers.test; exit $$status

# What CI runs: formatting, vet, tests
check:
	@test -z "$$(gofmt -l .)" || { echo "gofmt needed on:"; gofmt -l .; exit 1; }
	go vet ./...
	go test ./...

# Update go.mod/go.sum on purpose, not as a side effect of every build
tidy:
	go mod tidy

# Cross-build for a Linux server
linux:
	GOOS=linux GOARCH=$(GOARCH) CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o wgtui-linux .

# Build here, copy to the server, install there
deploy: linux
	scp wgtui-linux $(HOST):/tmp/wgtui
	ssh -t $(HOST) 'sudo install -m 755 /tmp/wgtui $(BIN_DIR)/wgtui && rm /tmp/wgtui'

run:
	ssh -t $(HOST) wgtui
