BINARY   := screeny
BIN_DIR  := bin
DIST_DIR := dist
PKG      := ./src
LDFLAGS  := -s -w

.PHONY: all build test vet install cross clean

all: build

build:
	@mkdir -p $(BIN_DIR)
	CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o $(BIN_DIR)/$(BINARY) $(PKG)

test:
	go vet $(PKG)
	go test -v $(PKG)

vet:
	go vet $(PKG)

install: build
	install -d "$(DESTDIR)/usr/local/bin"
	install -m 0755 $(BIN_DIR)/$(BINARY) "$(DESTDIR)/usr/local/bin/$(BINARY)"

cross:
	@rm -rf $(DIST_DIR)
	@mkdir -p $(DIST_DIR)
	@for target in \
		"linux amd64 amd64 " \
		"linux arm64 arm64 " \
		"linux arm armv7 7" \
		"linux arm armv6 6" \
		"darwin amd64 amd64 " \
		"darwin arm64 arm64 "; do \
		set -- $$target; \
		os=$$1; arch=$$2; label=$$3; goarm=$$4; \
		stage=$(DIST_DIR)/stage_$${os}_$${label}; \
		mkdir -p $$stage; \
		echo "Building $${os}/$${label}..."; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch GOARM=$$goarm \
			go build -trimpath -ldflags="$(LDFLAGS)" -o $$stage/$(BINARY) $(PKG); \
		cp README.md $$stage/README.md; \
		tar -C $$stage -czf $(DIST_DIR)/$(BINARY)_$${os}_$${label}.tar.gz $(BINARY) README.md; \
		rm -rf $$stage; \
	done
	(cd $(DIST_DIR) && (command -v sha256sum >/dev/null 2>&1 && sha256sum *.tar.gz || shasum -a 256 *.tar.gz) > checksums.txt)

clean:
	rm -rf $(BIN_DIR) $(DIST_DIR)
