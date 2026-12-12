# kwgn-ledger. kwgn-cli comes in as the version go.mod pins; with the workspace's ../go.work, from ../kwgn-cli instead.
DB ?= $(HOME)/kwgn-data/kwgn-ledger.db
STATEMENTS ?= $(HOME)/Library/Mobile Documents/com~apple~CloudDocs/Documents/Consolidated Statements

.PHONY: all ui build test check serve dev parity linux-arm64 docker clean

all: ui build

ui:
	cd web && pnpm install --frozen-lockfile && pnpm build

build:
	go build -o kwgn-ledger ./cmd/kwgn-ledger

test:
	go vet ./... && go test ./...
	cd web && pnpm typecheck && pnpm test

# The accounting gate against your database.
check: build
	./kwgn-ledger check --db "$(DB)"

serve: build
	./kwgn-ledger serve --db "$(DB)"

# UI with hot reload against a running `make serve`.
dev:
	cd web && pnpm dev

# Compare with a classify.py export (see README, "Proving the port").
parity: build
	./kwgn-ledger parity --db "$(DB)" .local/parity/layer12.csv

linux-arm64: ui
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -o dist/kwgn-ledger-linux-arm64 ./cmd/kwgn-ledger

docker:
	docker build -t kwgn-ledger .

clean:
	rm -rf kwgn-ledger dist
