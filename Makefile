BIN_DIR ?= $(HOME)/.local/bin
DATA_DIR ?= $(or $(XDG_DATA_HOME),$(HOME)/.local/share)
APP_DIR ?= $(DATA_DIR)/applications
ICON_DIR ?= $(DATA_DIR)/icons/hicolor
GUI_TAGS ?= desktop,production,webkit2_41

.PHONY: build build-frontend build-gui install-gui test vet

build:
	go build -o stm ./cmd/stm

build-frontend:
	pnpm --dir cmd/stm-gui/frontend run build

build-gui: build-frontend
	go build -tags $(GUI_TAGS) -o stm-gui ./cmd/stm-gui

install-gui: build-gui
	install -Dm755 stm-gui "$(BIN_DIR)/stm-gui"
	install -Dm644 cmd/stm-gui/assets/icon.svg "$(ICON_DIR)/scalable/apps/stm-gui.svg"
	install -Dm644 cmd/stm-gui/assets/icon.png "$(ICON_DIR)/256x256/apps/stm-gui.png"
	mkdir -p "$(APP_DIR)"
	printf '%s\n' \
		'[Desktop Entry]' \
		'Name=Steam Tool Manager' \
		'Comment=Manage AceSLS SLSsteam games, depots, metadata, and CloudRedirect saves (stm managed)' \
		'Exec=env -u LD_PRELOAD -u LD_AUDIT $(BIN_DIR)/stm-gui' \
		'Icon=stm-gui' \
		'Terminal=false' \
		'Type=Application' \
		'Categories=Utility;Game;' \
		'StartupWMClass=stm-gui' \
		'StartupNotify=true' > "$(APP_DIR)/stm-gui.desktop"
	-update-desktop-database "$(APP_DIR)" >/dev/null 2>&1
	-gtk-update-icon-cache -f -t "$(ICON_DIR)" >/dev/null 2>&1

test:
	go test -tags $(GUI_TAGS) -count=1 ./...

vet:
	go vet -tags $(GUI_TAGS) ./...
