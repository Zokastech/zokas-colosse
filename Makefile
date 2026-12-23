VERSION ?= 0.5.2
LDFLAGS = -s -w -X main.version=$(VERSION)
TARGETS = darwin/arm64/macos-arm64 darwin/amd64/macos-intel windows/amd64/windows-x64.exe windows/arm64/windows-arm64.exe windows/386/windows-x86.exe linux/amd64/linux-x64 linux/arm64/linux-arm64
export CGO_ENABLED = 0

.PHONY: build test dist
build:
	go build -trimpath -buildvcs=false -ldflags="$(LDFLAGS)" -o bin/colosse ./cmd/colosse

# COLOSSE_TEST_MODELS : dossier contenant moe.gguf et dense.gguf, faits par tools/faux_modele.py, et mmproj.gguf, fait par tools/faux_images.py
# COLOSSE_TEST_ENGINE : chemin d'un llama-server
test:
	go vet ./... && go test ./...

dist:
	@mkdir -p dist
	@set -e; for t in $(TARGETS); do IFS=/ read os arch name <<< "$$t"; GOOS=$$os GOARCH=$$arch go build -trimpath -buildvcs=false -ldflags="$(LDFLAGS)" -o dist/colosse-$$name ./cmd/colosse; done
	@cd dist && shasum -a 256 colosse-* > SHA256SUMS.txt
SHELL = /bin/bash
