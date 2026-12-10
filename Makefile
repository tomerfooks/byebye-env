REPO ?= lionjovani/steel
FLAGS = -trimpath -ldflags "-s -w -X main.repo=$(REPO)"

build:
	go build $(FLAGS) -o steel .

# Cross-compile with the current vault.bin embedded and attach to the 'vault' release.
release:
	for t in darwin/arm64 darwin/amd64 linux/amd64 linux/arm64 windows/amd64; do \
		GOOS=$${t%/*} GOARCH=$${t#*/} go build $(FLAGS) -o dist/steel-$${t%/*}-$${t#*/} . || exit 1; \
	done
	gh release upload vault dist/* --clobber -R $(REPO)
