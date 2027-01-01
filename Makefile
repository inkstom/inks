# inks — build, test and package the native macOS app.
#
#   make            build the binary (build/inks)
#   make run        build and run it
#   make test       go vet + unit tests
#   make selftest   end-to-end checks in a real window
#   make app        build/inks.app
#   make dmg        dist/inks_<version>_<arch>.dmg
#   make release    test, then app, dmg and dist/SHA256SUMS
#   make clean      remove build output

VERSION := $(shell cat VERSION)
LDFLAGS := -s -w -X main.version=$(VERSION) -extldflags=-Wl,-no_warn_duplicate_libraries
GOFLAGS := -trimpath

.PHONY: build run test selftest app dmg release clean

build:
	go build $(GOFLAGS) -ldflags "$(LDFLAGS)" -o build/inks ./cmd/inks

run: build
	./build/inks

test:
	go vet ./...
	go test -ldflags=-extldflags=-Wl,-no_warn_duplicate_libraries ./...

# Opens a window, runs the scripted checks (editing, search, git, builds,
# plugins…) against a throwaway profile, and exits non-zero on failure.
selftest: build
	INKS_SELFTEST=1 INKS_NO_SESSION=1 INKS_USER_DATA=$$(mktemp -d) ./build/inks

app:
	sh scripts/package.sh

dmg: app
	sh scripts/make-dmg.sh

# SHA256SUMS goes on the release too: in-app updates refuse an image
# that doesn't match it.
release: test dmg
	cd dist && shasum -a 256 inks_$(VERSION)_*.dmg > SHA256SUMS

clean:
	rm -rf build dist
