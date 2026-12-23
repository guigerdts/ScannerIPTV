CGO_ENABLED ?= 0
GO ?= go
BIN := bin/iptvscan

# Versión numérica efectiva: si HEAD tiene un tag exacto vX.Y.Z, se inyecta
# X.Y.Z mediante -ldflags -X; sin tag exacto, el binario conserva el fallback
# de desarrollo (0.4.2-dev en internal/cli/version.go). No depende de -buildvcs
# (-trimpath permanece activo) y admite BUILD_VERSION=... para pruebas locales.
EXACT_TAG := $(shell git tag --points-at HEAD 2>/dev/null | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$$' | sort | tail -n 1)
BUILD_VERSION ?= $(patsubst v%,%,$(EXACT_TAG))
BUILD_FLAGS := -trimpath
ifneq ($(strip $(BUILD_VERSION)),)
BUILD_FLAGS += -ldflags "-X scanneriptv/internal/cli.buildVersion=$(BUILD_VERSION)"
endif

.PHONY: all build test cover vet fmt race lint clean run

all: fmt vet test build

build:
	CGO_ENABLED=$(CGO_ENABLED) $(GO) build $(BUILD_FLAGS) -o $(BIN) ./cmd/iptvscan

test:
	CGO_ENABLED=$(CGO_ENABLED) $(GO) test ./...

# El detector de carreras exige CGO. En android/arm64 (Termux/PRoot) no hay
# soporte de -race: el objetivo falla con un mensaje explícito en vez de simular
# una corrida. Ejecutarlo en linux/amd64 con gcc cuando esté disponible.
race:
	@CGO_ENABLED=1 $(GO) test -race ./... || \
	  { echo "BLOQUEADA POR ENTORNO: -race no está disponible en $$($(GO) env GOOS)/$$($(GO) env GOARCH)"; exit 2; }

cover:
	CGO_ENABLED=$(CGO_ENABLED) $(GO) test -cover ./...

vet:
	CGO_ENABLED=$(CGO_ENABLED) $(GO) vet ./...

fmt:
	$(GO) fmt ./...

lint: vet
	gofmt -l . | (! grep .)

clean:
	rm -rf bin
