BINARY := synocli
DIST_DIR ?= dist
PLATFORMS ?= linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64
BUILD_VERSION ?= $(if $(VERSION),$(VERSION),dev)
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
BUILD_DATE ?= $(shell date -u +"%Y-%m-%dT%H:%M:%SZ")
LDFLAGS := -X 'synocli/internal/cli.buildVersion=$(BUILD_VERSION)' -X 'synocli/internal/cli.buildCommit=$(COMMIT)' -X 'synocli/internal/cli.buildDate=$(BUILD_DATE)'
SHA256_TOOL ?= $(shell command -v sha256sum 2>/dev/null || command -v shasum 2>/dev/null)

.PHONY: build build-platform build-release checksums clean-dist test lint release-check release test-e2e test-e2e-build

build:
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o bin/$(BINARY) ./cmd/synocli

export VERSION GOOS GOARCH DIST_DIR PLATFORMS LDFLAGS

build-platform:
	@bash scripts/build-release.sh platform

build-release:
	@bash scripts/build-release.sh all

checksums:
	@if [ -z "$(SHA256_TOOL)" ]; then \
		echo "sha256sum or shasum is required"; \
		exit 1; \
	fi
	@mkdir -p "$(DIST_DIR)"
	@cd "$(DIST_DIR)" && rm -f SHA256SUMS
	@if command -v sha256sum >/dev/null 2>&1; then \
		cd "$(DIST_DIR)" && sha256sum synocli_* > SHA256SUMS; \
	else \
		cd "$(DIST_DIR)" && shasum -a 256 synocli_* > SHA256SUMS; \
	fi

clean-dist:
	@test "$(DIST_DIR)" = dist || { echo "clean-dist only supports dist"; exit 1; }
	rm -f dist/synocli_v*.tar.gz dist/synocli_v*.zip dist/SHA256SUMS

test:
	go test ./...

lint:
	docker run --rm -v $(CURDIR):/app -w /app golangci/golangci-lint:v2.11.4-alpine golangci-lint run ./...

release-check:
	./scripts/check-release.sh $(if $(VERSION),--tag $(VERSION),)

release:
	@if [ -z "$(VERSION)" ]; then \
		echo "VERSION is required (example: make release VERSION=v0.1.0)"; \
		exit 1; \
	fi
	./scripts/release.sh $(VERSION)

# ---- e2e tests (Docker) ---------------------------------------------------
# Run the pytest-based e2e suite inside a self-contained Docker image so the
# host doesn't need Go or Python. The build is multi-stage so the first run
# compiles synocli; subsequent runs reuse the cached layers.
#
# Usage:
#   make test-e2e ENDPOINT=https://nas:5001 CREDS=./creds [INSECURE_TLS=1]
#       [SANDBOX=1 BASE=/Data] [PYTEST_ARGS="-k bandwidth -x"]
#
# The credentials file is bind-mounted read-only; the entrypoint copies it
# into the container and enforces mode 0600.

E2E_IMAGE ?= synocli-e2e:latest
E2E_CACHE ?= $(CURDIR)/tests_e2e/.cache

test-e2e-build:
	docker build -f tests_e2e/Dockerfile -t $(E2E_IMAGE) .

test-e2e:
	@if [ -z "$(ENDPOINT)" ]; then \
		echo "ENDPOINT is required (example: make test-e2e ENDPOINT=https://nas:5001 CREDS=./creds)"; \
		exit 1; \
	fi
	@if [ -z "$(CREDS)" ]; then \
		echo "CREDS is required (path to credentials file with user=..., password=...)"; \
		exit 1; \
	fi
	@if [ ! -f "$(CREDS)" ]; then \
		echo "CREDS file not found: $(CREDS)"; \
		exit 1; \
	fi
	@case "$(INSECURE_TLS)" in ""|0|1) ;; *) echo "INSECURE_TLS must be 0 or 1"; exit 1;; esac
	@if [ "$(SANDBOX)" = 1 ] && [ -z "$(BASE)" ]; then echo "BASE required with SANDBOX=1"; exit 1; fi
	@$(MAKE) --no-print-directory test-e2e-build
	@mkdir -p "$(E2E_CACHE)"
	docker run --rm \
		--user $$(id -u):$$(id -g) \
		-v "$(if $(filter /%,$(CREDS)),$(CREDS),$(CURDIR)/$(CREDS)):/creds:ro" \
		-v "$(E2E_CACHE):/work/tests_e2e/.cache" \
		$(E2E_IMAGE) \
		--endpoint "$(ENDPOINT)" \
		$(if $(filter 1,$(INSECURE_TLS)),--insecure-tls,) \
		$(if $(BASE),--base "$(BASE)",) \
		$(if $(DS_DESTINATION),--ds-destination "$(DS_DESTINATION)",) \
		$(if $(filter 1,$(SANDBOX)),--sandbox,) $(if $(filter 1,$(EXTERNAL)),--external,) $(if $(filter 1,$(GLOBAL_SETTINGS)),--global-settings,) \
		-v \
		$(PYTEST_ARGS)
