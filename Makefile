.PHONY: all clean ui sql-lint yaml-lint md-lint lint test build deb publish
SQLFLUFF ?= sqlfluff
YAMLLINT ?= yamllint
MDLINT ?= markdownlint-cli2
VERSION := $(shell cat version.txt)
LDFLAGS := -s -w -X github.com/anton-dev-telecom/sim-registry/internal/version.Version=$(VERSION)
DEB_REVISION ?= 1
DEB_VERSION := $(VERSION)-$(DEB_REVISION)
DEB_STAGE := build/deb-root
DEB_FILE := build/sim-register_$(DEB_VERSION)_amd64.deb

all: build

clean:
	rm -rf build
	find ui/dist -mindepth 1 ! -name .gitkeep -delete

ui:
	cd ui && { [ -d node_modules ] || npm ci; } && npm run build

sql-lint:
	$(SQLFLUFF) lint migrations deploy/Create.sql

yaml-lint:
	$(YAMLLINT) .

md-lint:
	$(MDLINT) '**/*.md'

lint:
	cd ui && { [ -d node_modules ] || npm ci; } && npm run lint
	go vet ./...
	$(MAKE) sql-lint
	$(MAKE) yaml-lint
	$(MAKE) md-lint

test:
	go test ./...

build: ui
	mkdir -p build
	CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o build/sim-register .

deb: build
	@set -e; \
	rm -rf $(DEB_STAGE); \
	mkdir -p $(DEB_STAGE)/DEBIAN \
		$(DEB_STAGE)/etc/sim-register \
		$(DEB_STAGE)/lib/systemd/system \
		$(DEB_STAGE)/usr/bin \
		$(DEB_STAGE)/usr/share/sim-register \
		$(DEB_STAGE)/usr/share/doc/sim-register; \
	install -m 0755 build/sim-register $(DEB_STAGE)/usr/bin/sim-register; \
	install -m 0644 deploy/sim-register.service $(DEB_STAGE)/lib/systemd/system/sim-register.service; \
	install -m 0640 deploy/sim.conf.example $(DEB_STAGE)/etc/sim-register/sim.conf; \
	install -m 0644 deploy/Create.sql deploy/Template.xlsx deploy/sim.conf.example $(DEB_STAGE)/usr/share/sim-register/; \
	install -m 0644 deploy/deb/copyright LICENSE NOTICE README.md $(DEB_STAGE)/usr/share/doc/sim-register/; \
	cp -R docs $(DEB_STAGE)/usr/share/doc/sim-register/docs; \
	find $(DEB_STAGE) -type d -exec chmod 0755 {} +; \
	find $(DEB_STAGE)/usr/share/doc/sim-register -type f -exec chmod 0644 {} +; \
	sed 's|@DEB_VERSION@|$(DEB_VERSION)|g' deploy/deb/changelog | gzip -9 -n -c > $(DEB_STAGE)/usr/share/doc/sim-register/changelog.gz; \
	chmod 0644 $(DEB_STAGE)/usr/share/doc/sim-register/changelog.gz; \
	install -m 0644 deploy/deb/conffiles $(DEB_STAGE)/DEBIAN/conffiles; \
	install -m 0755 deploy/deb/postinst deploy/deb/prerm deploy/deb/postrm $(DEB_STAGE)/DEBIAN/; \
	size=$$(du -sk $(DEB_STAGE)/etc $(DEB_STAGE)/lib $(DEB_STAGE)/usr | awk '{s += $$1} END {print s}'); \
	sed -e 's|@DEB_VERSION@|$(DEB_VERSION)|g' -e "s|@INSTALLED_SIZE@|$$size|g" deploy/deb/control > $(DEB_STAGE)/DEBIAN/control; \
	chmod 0644 $(DEB_STAGE)/DEBIAN/control; \
	(cd $(DEB_STAGE) && find etc lib usr -type f -exec md5sum {} + > DEBIAN/md5sums); \
	chmod 0644 $(DEB_STAGE)/DEBIAN/md5sums; \
	dpkg-deb --root-owner-group -Zxz --build $(DEB_STAGE) $(DEB_FILE); \
	rm -rf $(DEB_STAGE)

publish: deb
	@set -e; \
	rm -rf build/publish; \
	mkdir -p build/publish/Linux; \
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="$(LDFLAGS)" -o build/publish/Linux/sim-register .; \
	cp deploy/Create.sql deploy/sim.conf.example deploy/sim-register.service build/publish/Linux/; \
	chmod 755 build/publish/Linux/sim-register; \
	cp LICENSE NOTICE README.md build/publish/; \
	cp deploy/Template.xlsx build/publish/; \
	cp $(DEB_FILE) build/publish/; \
	cp -R docs licenses build/publish/
