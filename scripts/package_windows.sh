#!/usr/bin/env bash
set -euo pipefail

ROOT="/home/antigravity/jovqo-ime"
DIST="$ROOT/dist"
PKG_DIR="$DIST/JOVQO-IME-Windows-x64"
TSF_BUILD="$ROOT/tsf/build"

echo "=== [1/5] Generating JOVQO icon, manifest, and PE resources ==="
python3 "$ROOT/scripts/gen_win_assets.py"
x86_64-w64-mingw32-windres --preprocessor="cat" \
  -i "$ROOT/cmd/jovqo-ime/jovqo.rc" \
  -o "$ROOT/cmd/jovqo-ime/rsrc_windows_amd64.syso" \
  -O coff

echo "=== [2/5] Compiling Windows TSF COM Text Service DLLs (x64 + x86 WoW64) ==="
mkdir -p "$TSF_BUILD"
cd "$ROOT"

x86_64-w64-mingw32-windres --preprocessor="cat" \
  -i tsf/src/tsf_rsrc.rc -o "$TSF_BUILD/tsf_rsrc_x64.o" -O coff
x86_64-w64-mingw32-g++ -std=c++17 -O2 -Wall -Wextra -DUNICODE -D_UNICODE \
  -shared -static -static-libgcc -static-libstdc++ \
  tsf/src/guids.cpp tsf/src/ipc_client.cpp tsf/src/candidate_window.cpp \
  tsf/src/text_service.cpp tsf/src/register.cpp tsf/src/dllmain.cpp \
  "$TSF_BUILD/tsf_rsrc_x64.o" tsf/src/exports.def \
  -o "$DIST/JOVQO-TSF-x64.dll" \
  -lole32 -loleaut32 -luuid -lgdi32 -lgdiplus -luser32 -ladvapi32 \
  -Wl,--subsystem,windows -Wl,--kill-at -s

i686-w64-mingw32-windres --preprocessor="cat" \
  -i tsf/src/tsf_rsrc.rc -o "$TSF_BUILD/tsf_rsrc_x86.o" -O coff
i686-w64-mingw32-g++ -std=c++17 -O2 -Wall -Wextra -DUNICODE -D_UNICODE \
  -shared -static -static-libgcc -static-libstdc++ \
  tsf/src/guids.cpp tsf/src/ipc_client.cpp tsf/src/candidate_window.cpp \
  tsf/src/text_service.cpp tsf/src/register.cpp tsf/src/dllmain.cpp \
  "$TSF_BUILD/tsf_rsrc_x86.o" tsf/src/exports.def \
  -o "$DIST/JOVQO-TSF-x86.dll" \
  -lole32 -loleaut32 -luuid -lgdi32 -lgdiplus -luser32 -ladvapi32 \
  -Wl,--subsystem,windows -Wl,--enable-stdcall-fixup -Wl,--kill-at -s

echo "=== [3/5] Building Windows x64 Go IME Engine & Studio Daemon ==="
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w -H=windowsgui" -o "$DIST/JOVQO-IME.exe" ./cmd/jovqo-ime
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o "$DIST/JOVQO-IME-Console.exe" ./cmd/jovqo-ime

echo "=== [4/5] Assembling Windows x64 runnable TSF package ==="
rm -rf "$PKG_DIR" "$DIST/JOVQO-IME-Windows-x64.zip" "$DIST/JOVQO-IME-Source.zip"
mkdir -p "$PKG_DIR"

cp "$DIST/JOVQO-TSF-x64.dll" "$PKG_DIR/"
cp "$DIST/JOVQO-TSF-x86.dll" "$PKG_DIR/"
cp "$DIST/JOVQO-IME.exe" "$PKG_DIR/"
cp "$DIST/JOVQO-IME-Console.exe" "$PKG_DIR/"
cp "$ROOT/scripts/install.bat" "$PKG_DIR/"
cp "$ROOT/scripts/uninstall.bat" "$PKG_DIR/"
cp "$ROOT/scripts/register_tsf.bat" "$PKG_DIR/"
cp "$ROOT/scripts/unregister_tsf.bat" "$PKG_DIR/"
cp "$ROOT/assets/jovqo.ico" "$PKG_DIR/"
cp "$ROOT/LICENSE" "$PKG_DIR/"
cp "$ROOT/THIRD_PARTY_LICENSES.md" "$PKG_DIR/"
cp "$ROOT/PRIVACY.md" "$PKG_DIR/"
cp "$ROOT/SELF_TEST_REPORT.md" "$PKG_DIR/"
cp "$ROOT/README.md" "$PKG_DIR/"

# Convert .bat files to CRLF for clean Windows cmd.exe execution
python3 - <<'PY'
import glob
for path in glob.glob("/home/antigravity/jovqo-ime/dist/JOVQO-IME-Windows-x64/*.bat"):
    with open(path, "rb") as f:
        data = f.read().replace(b"\r\n", b"\n").replace(b"\n", b"\r\n")
    with open(path, "wb") as f:
        f.write(data)
PY

(cd "$DIST" && zip -r -9 "JOVQO-IME-Windows-x64.zip" "JOVQO-IME-Windows-x64" >/dev/null)

echo "=== [5/5] Assembling complete source archive ==="
(cd "$ROOT" && zip -r -9 "$DIST/JOVQO-IME-Source.zip" \
  go.mod LICENSE THIRD_PARTY_LICENSES.md PRIVACY.md SELF_TEST_REPORT.md README.md cmd internal web tsf/src scripts assets \
  -x "dist/*" "tsf/build/*" "*.swp" >/dev/null)

echo "=== Packaging Complete ==="
ls -lh "$DIST/JOVQO-TSF-x64.dll" "$DIST/JOVQO-TSF-x86.dll" "$DIST/JOVQO-IME.exe" "$DIST/JOVQO-IME-Windows-x64.zip" "$DIST/JOVQO-IME-Source.zip"
sha256sum "$DIST/JOVQO-TSF-x64.dll" "$DIST/JOVQO-TSF-x86.dll" "$DIST/JOVQO-IME.exe" "$DIST/JOVQO-IME-Windows-x64.zip" "$DIST/JOVQO-IME-Source.zip" > "$DIST/SHA256SUMS.txt"
cat "$DIST/SHA256SUMS.txt"
