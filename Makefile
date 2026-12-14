TAGS=with_quic with_utls netgo osusergo sqlite_omit_load_extension
.PHONY: build web
web:
	npm ci
	npm run build
build: web
	go build -trimpath -tags "$(TAGS)" -ldflags="-s -w -linkmode external -extldflags -static" -o singui .

.PHONY: release
release: build
	./scripts/package.sh
