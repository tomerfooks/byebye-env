# Your own binary, tied to your vault repo:
#   make build REPO=you/env      ./byebye-env with the current vault embedded
#   make release REPO=you/env    the same for every platform, attached to the 'vault' release
REPO ?=
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null)
FLAGS = -trimpath -ldflags "-s -w -X main.repo=$(REPO) -X main.version=$(VERSION)"
TARGETS = darwin/arm64 darwin/amd64 linux/amd64 linux/arm64 windows/amd64

build: snapshot
	go build $(FLAGS) -o byebye-env .

# Embed the published vault: it becomes the -offline copy and the floor for the rollback check.
snapshot:
	@test -n "$(REPO)" || { echo "usage: make build REPO=owner/name"; exit 2; }
	@rm -f snapshot/vault.bin
	@gh release download vault -p vault.bin -O snapshot/vault.bin -R $(REPO) 2>/dev/null \
		&& echo "embedding the vault from $(REPO)" \
		|| { rm -f snapshot/vault.bin; echo "no vault in $(REPO) yet, building without a snapshot"; }

release: snapshot
	@rm -rf dist
	for t in $(TARGETS); do \
		os=$${t%/*}; arch=$${t#*/}; ext=; [ $$os = windows ] && ext=.exe; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build $(FLAGS) -o dist/byebye-env-$$os-$$arch$$ext . || exit 1; \
	done
	gh release upload vault dist/* --clobber -R $(REPO)

test:
	go vet ./... && go test ./...

.PHONY: build snapshot release test
