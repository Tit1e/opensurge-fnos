# 上游 macOS 桌面应用、菜单栏和安装包入口。

desktop-build:
	./scripts/build-desktop-app.sh

desktop-production-build: web-build
	./scripts/build-desktop-app.sh production

desktop-test:
	cd apps/desktop && MACOSX_DEPLOYMENT_TARGET=13.0 CGO_CFLAGS="$(CGO_CFLAGS) -mmacosx-version-min=13.0" CGO_LDFLAGS="$(CGO_LDFLAGS) -mmacosx-version-min=13.0" go test -race -ldflags '-extldflags=-mmacosx-version-min=13.0' ./internal/...

menubar-build:
	./scripts/build-menubar-app.sh

menubar-test:
	./scripts/check-menubar.sh

gui-build: control-build desktop-production-build

gui-test: test web-test desktop-test
	./scripts/check-gui-packaging.sh

gui-installer:
	./scripts/build-gui-installer.sh

gui-notarize:
	@test -n "$(PKG)" || (echo "usage: make gui-notarize PKG=/path/to/OpenSurge.pkg" >&2; exit 1)
	./scripts/notarize-gui-installer.sh "$(PKG)"
