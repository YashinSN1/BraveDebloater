#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT_PATH="${1:-${ROOT_DIR}/artifacts/brave-setup-gui-linux-amd64.AppImage}"
WORK_DIR="$(mktemp -d)"
trap 'rm -rf "$WORK_DIR"' EXIT

APPDIR="$WORK_DIR/AppDir"
TOOLS_DIR="${TOOLS_DIR:-$WORK_DIR/tools}"
mkdir -p "$APPDIR/usr/bin" "$APPDIR/usr/lib/webkit2gtk-4.1" "$APPDIR/apprun-hooks" \
         "$APPDIR/usr/share/applications" "$APPDIR/usr/share/icons/hicolor/scalable/apps" \
         "$TOOLS_DIR" "$(dirname "$OUT_PATH")"

echo "Building brave-setup GUI binary..."
cd "$ROOT_DIR"
CGO_ENABLED=1 go build -tags "gui,desktop,production,webkit2_41" -trimpath -ldflags="-s -w" \
  -o "$APPDIR/usr/bin/brave-setup" .

cat > "$APPDIR/usr/share/applications/brave-setup.desktop" <<'EOF'
[Desktop Entry]
Type=Application
Name=Brave Debloater
Comment=Debloat and configure Brave Browser policies and preferences
Exec=brave-setup
Icon=brave-setup
Categories=Utility;Network;
Terminal=false
EOF
cp "$APPDIR/usr/share/applications/brave-setup.desktop" "$APPDIR/brave-setup.desktop"

cat > "$APPDIR/usr/share/icons/hicolor/scalable/apps/brave-setup.svg" <<'EOF'
<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64">
  <rect width="64" height="64" rx="14" fill="#1b1f2a"/>
  <path d="M32 10 L50 18 V33 C50 44 41.5 52 32 56 C22.5 52 14 44 14 33 V18 Z" fill="#fb542b"/>
  <path d="M26 32 L30.5 36.5 L39 27" fill="none" stroke="#ffffff" stroke-width="4" stroke-linecap="round" stroke-linejoin="round"/>
</svg>
EOF
cp "$APPDIR/usr/share/icons/hicolor/scalable/apps/brave-setup.svg" "$APPDIR/brave-setup.svg"

# Bundle WebKit2GTK 4.1 helper processes (WebKitWebProcess, WebKitNetworkProcess, etc.)
WEBKIT_DIR="$(pkg-config --variable=libdir webkit2gtk-4.1 2>/dev/null || true)/webkit2gtk-4.1"
if [ ! -d "$WEBKIT_DIR" ]; then
  for cand in /usr/lib/x86_64-linux-gnu/webkit2gtk-4.1 /usr/lib/webkit2gtk-4.1 /usr/libexec/webkit2gtk-4.1; do
    if [ -d "$cand" ]; then
      WEBKIT_DIR="$cand"
      break
    fi
  done
fi
if [ -d "$WEBKIT_DIR" ]; then
  echo "Copying WebKit2GTK helpers from $WEBKIT_DIR..."
  cp -a "$WEBKIT_DIR/." "$APPDIR/usr/lib/webkit2gtk-4.1/"
fi

echo "Compiling WebKitGTK path shim..."
gcc -shared -fPIC -O2 "$ROOT_DIR/scripts/webkit_shim.c" -o "$APPDIR/usr/lib/libwebkit_shim.so" -ldl

cat > "$APPDIR/apprun-hooks/00-webkit-env.sh" <<'EOF'
export LD_LIBRARY_PATH="$this_dir/usr/lib${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
export WEBKIT_EXEC_PATH="$this_dir/usr/lib/webkit2gtk-4.1"
export WEBKIT_DISABLE_DMABUF_RENDERER="${WEBKIT_DISABLE_DMABUF_RENDERER:-1}"
export LD_PRELOAD="$this_dir/usr/lib/libwebkit_shim.so${LD_PRELOAD:+:$LD_PRELOAD}"
EOF
chmod +x "$APPDIR/apprun-hooks/00-webkit-env.sh"

# Download linuxdeploy + gtk plugin if not already present
LINUXDEPLOY="$TOOLS_DIR/linuxdeploy-x86_64.AppImage"
GTK_PLUGIN="$TOOLS_DIR/linuxdeploy-plugin-gtk.sh"
if [ ! -x "$LINUXDEPLOY" ]; then
  curl -fsSL -o "$LINUXDEPLOY" \
    "https://github.com/linuxdeploy/linuxdeploy/releases/download/continuous/linuxdeploy-x86_64.AppImage"
  chmod +x "$LINUXDEPLOY"
fi
if [ ! -x "$GTK_PLUGIN" ]; then
  curl -fsSL -o "$GTK_PLUGIN" \
    "https://raw.githubusercontent.com/linuxdeploy/linuxdeploy-plugin-gtk/master/linuxdeploy-plugin-gtk.sh"
  chmod +x "$GTK_PLUGIN"
fi

export APPIMAGE_EXTRACT_AND_RUN=1
export ARCH=x86_64
export DEPLOY_GTK_VERSION=3
export OUTPUT="$OUT_PATH"

"$LINUXDEPLOY" \
  --appdir "$APPDIR" \
  --executable "$APPDIR/usr/bin/brave-setup" \
  --desktop-file "$APPDIR/brave-setup.desktop" \
  --icon-file "$APPDIR/brave-setup.svg" \
  --plugin gtk \
  --output appimage

chmod +x "$OUT_PATH"
echo "Created AppImage: $OUT_PATH"
