TAGS=with_quic with_utls
.PHONY: build web
web:
	npm ci
	npm run build
build: web
	go build -trimpath -tags "$(TAGS)" -ldflags="-s -w" -o singui .

.PHONY: release
release: build
	./scripts/package.sh
