GOFLAGS := -buildvcs=false
BUILD := CGO_ENABLED=0 go build $(GOFLAGS) -trimpath -ldflags="-s -w"
SRC := $(filter-out %_test.go,$(wildcard *.go internal/release/*.go)) internal/release/signing.pub dashboard.html go.mod go.sum Makefile

.PHONY: build test packages downloads
build: dist/pc-relay

dist/pc-relay: $(SRC)
	$(BUILD) -o $@ .

test:
	go vet $(GOFLAGS) ./...
	go test $(GOFLAGS) -race ./...

dist/windows-amd64/pc-relay.exe: $(SRC)
	GOOS=windows GOARCH=amd64 $(BUILD) -o $@ .

dist/linux-amd64/pc-relay: $(SRC)
	GOOS=linux GOARCH=amd64 $(BUILD) -o $@ .

packages: dist/windows-amd64/pc-relay.exe dist/linux-amd64/pc-relay
	cp README.md THIRD-PARTY.txt dist/windows-amd64/
	sed 's/\r*$$/\r/' packaging/Start-Node.cmd > dist/windows-amd64/Start-Node.cmd
	cp README.md THIRD-PARTY.txt pc-node.service dist/linux-amd64/
	cd dist/windows-amd64 && zip -q -FS ../pc-node-windows-x64.zip pc-relay.exe Start-Node.cmd README.md THIRD-PARTY.txt
	cd dist/linux-amd64 && tar --owner=0 --group=0 --numeric-owner -czf ../pc-node-linux-x64.tar.gz pc-relay README.md THIRD-PARTY.txt pc-node.service
	cd dist && sha256sum pc-node-windows-x64.zip pc-node-linux-x64.tar.gz > SHA256SUMS

# Copy only reviewed distribution files into the public download directory.
downloads: packages
	mkdir -p downloads
	go run $(GOFLAGS) ./cmd/signrelease
	cp dist/pc-node-windows-x64.zip dist/pc-node-linux-x64.tar.gz dist/SHA256SUMS dist/version.json downloads/
