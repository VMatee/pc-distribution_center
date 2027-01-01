GOFLAGS := -buildvcs=false
BUILD := CGO_ENABLED=0 go build $(GOFLAGS) -trimpath -ldflags="-s -w"
SRC := main.go center.go node.go dashboard.html go.mod go.sum

.PHONY: build test packages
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
	cp NODE.md THIRD-PARTY.txt dist/windows-amd64/
	cp NODE.md THIRD-PARTY.txt pc-node.service dist/linux-amd64/
	cd dist/windows-amd64 && zip -q -FS ../pc-node-windows-x64.zip pc-relay.exe NODE.md THIRD-PARTY.txt
	cd dist/linux-amd64 && tar czf ../pc-node-linux-x64.tar.gz pc-relay NODE.md THIRD-PARTY.txt pc-node.service
	cd dist && sha256sum pc-node-windows-x64.zip pc-node-linux-x64.tar.gz > SHA256SUMS
