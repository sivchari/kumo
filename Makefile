.PHONY: build run test test-fuzz test-integration test-terraform test-helm-e2e clean docker lint lint-fix fmt fmt-diff readme cli-gen cli-coverage

BINARY_NAME=kumo
VERSION?=$(shell grep 'const Version' version.go | cut -d'"' -f2)
BUILD_DIR=bin
GOLANGCI_LINT=go tool -modfile tools/go.mod golangci-lint
# The toolchain of every target; to use another, pass it to make, as in
# "make test GOTOOLCHAIN=local" for the installed Go.
GOTOOLCHAIN=go1.26.12
export GOTOOLCHAIN
# Fuzzing before go1.27 intermittently reports "context deadline exceeded" as a
# failure when -fuzztime expires (golang/go#75804, fixed in go1.27 only). Drop
# this override once GOTOOLCHAIN moves to go1.27+.
FUZZ_GOTOOLCHAIN=go1.27.1

# Build
build:
	go build -ldflags "-X main.version=$(VERSION)" -o $(BUILD_DIR)/$(BINARY_NAME) ./cmd/kumo

run:
	go run ./cmd/kumo

# Test
test:
	go version
	go test -v -race ./...

test-cover:
	go test -v -race -coverprofile=coverage.out -coverpkg=./... ./...
	go tool cover -html=coverage.out -o coverage.html

test-integration:
	go test -C test -v -tags=integration ./integration

test-terraform:
	go test -C test -v -race -tags=integration -parallel 4 -timeout 45m ./integration/terraform/...

test-fuzz:
	@grep -rl '^func Fuzz' internal/ | xargs -I{} dirname {} | sort -u | while read pkg; do \
		grep -oh 'func \(Fuzz[A-Za-z]*\)' "$$pkg"/*_test.go | sed 's/func //' | while read fn; do \
			echo "=== fuzzing $$fn in $$pkg ==="; \
			GOTOOLCHAIN=$(FUZZ_GOTOOLCHAIN) go test -fuzz="$$fn" -fuzztime=60s -parallel=2 "./$$pkg/..." || exit 1; \
		done; \
	done

test-helm-e2e:
	bash test/e2e/helm-e2e.sh

# Lint
lint:
	$(GOLANGCI_LINT) run ./...

lint-fix:
	$(GOLANGCI_LINT) run --fix ./...

fmt:
	$(GOLANGCI_LINT) fmt ./...

fmt-diff:
	$(GOLANGCI_LINT) fmt ./... --diff

# Regenerate the README service catalog from each service's Meta().
readme:
	go run ./cmd/readme-gen

# Regenerate the cli/gen_*.go command files. Pass -dry-run to only print
# discovery/render diagnostics without writing any files.
cli-gen:
	go run ./cmd/cli-gen

# Print a per-service CLI coverage table (auto-generated vs hand-written vs
# uncovered), to spot gaps when adding a new service.
cli-coverage:
	go run ./cmd/cli-gen -coverage

# Docker
docker:
	docker build -t kumo:$(VERSION) -f docker/Dockerfile .

docker-run:
	docker run -p 4566:4566 kumo:$(VERSION)

compose-up:
	docker compose up -d

compose-down:
	docker compose down

# Clean
clean:
	rm -rf $(BUILD_DIR)
	rm -f coverage.out coverage.html

# Tools
tools:
	cd tools && go mod tidy

# Go mod
mod:
	go mod tidy
