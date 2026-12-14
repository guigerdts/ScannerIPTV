CGO_ENABLED ?= 0
GO ?= go
BIN := bin/iptvscan

.PHONY: all build test cover vet fmt race lint clean run

all: fmt vet test build

build:
	CGO_ENABLED=$(CGO_ENABLED) $(GO) build -trimpath -o $(BIN) ./cmd/iptvscan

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
