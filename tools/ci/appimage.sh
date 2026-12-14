#!/usr/bin/env bash
# Package the same payload as the portable Linux archive, on a native runner.
set -euo pipefail

target=${1:?expected linux-amd64 or linux-arm64}
version=${2:?expected the ArcMD version}
case "$target" in
  linux-amd64)
    arch=x86_64
    tool_sha=ed4ce84f0d9caff66f50bcca6ff6f35aae54ce8135408b3fa33abfc3cb384eb0
    runtime_sha=2fca8b443c92510f1483a883f60061ad09b46b978b2631c807cd873a47ec260d
    ;;
  linux-arm64)
    arch=aarch64
    tool_sha=f0837e7448a0c1e4e650a93bb3e85802546e60654ef287576f46c71c126a9158
    runtime_sha=00cbdfcf917cc6c0ff6d3347d59e0ca1f7f45a6df1a428a0d6d8a78664d87444
    ;;
  *) echo "Unsupported AppImage target: $target" >&2; exit 1 ;;
esac
if [[ $(uname -sm) != "Linux $arch" ]]; then
  echo "Build and test $target on a Linux $arch host." >&2
  exit 1
fi

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export TMPDIR="$work"
release="$PWD/dist/release"
base="arcmd-$version-$target"
appdir="$work/ArcMD.AppDir"
mkdir -p "$appdir/usr/bin" "$appdir/usr/share/mime/packages"
tar -xzf "$release/$base.tar.gz" -C "$appdir/usr/bin"
mv "$appdir/usr/bin"/arcmd.{desktop,png} "$appdir/"
mv "$appdir/usr/bin/arcmd.xml" "$appdir/usr/share/mime/packages/"
rm "$appdir/usr/bin/.mygo-files"
install -Dm644 tools/ci/appimage-runtime.LICENSE "$appdir/usr/share/doc/appimage-runtime/LICENSE"
ln -s usr/bin/arcmd "$appdir/AppRun"
ln -s arcmd.png "$appdir/.DirIcon"

# Pin both downloads. By default appimagetool fetches a rolling runtime.
fetch() {
  local url=$1 hash=$2 path=$3
  if [[ -n ${APPIMAGE_TOOLS_DIR:-} ]]; then
    cp "$APPIMAGE_TOOLS_DIR/${url##*/}" "$path"
  else
    curl --fail --location --silent --show-error --retry 3 --connect-timeout 20 --max-time 240 "$url" -o "$path"
  fi
  printf '%s  %s\n' "$hash" "$path" | sha256sum --check
}
fetch "https://github.com/AppImage/appimagetool/releases/download/1.9.1/appimagetool-$arch.AppImage" "$tool_sha" "$work/appimagetool"
fetch "https://github.com/AppImage/type2-runtime/releases/download/20251108/runtime-$arch" "$runtime_sha" "$work/runtime"
chmod +x "$work/appimagetool"
image="$work/$base.AppImage"
ARCH="$arch" VERSION="$version" "$work/appimagetool" --appimage-extract-and-run \
  --runtime-file "$work/runtime" "$appdir" "$image"

# Exercise the actual entry point without FUSE, a display or user data.
export HOME="$work/home" ARCMD_HOME="$work/home/arcmd"
output=$("$image" --appimage-extract-and-run version)
if [[ $output != "ArcMD $version (linux/${target#linux-},"* ]]; then
  echo "Unexpected AppImage version: $output" >&2
  exit 1
fi
echo "$output"
# The CLI must still work once the temporary AppDir has disappeared.
mkdir -p "$HOME/bin"
PATH="$HOME/bin:$PATH" "$image" --appimage-extract-and-run cli:install "dir=$HOME/bin"
if [[ ! "$HOME/bin/arcmd" -ef "$image" ]]; then
  echo "CLI link does not point to the AppImage" >&2
  exit 1
fi

install -m755 "$image" "$release/"
cd "$release"
manifest="SHA256SUMS-$target.txt"
awk -v image="$base.AppImage" '$2 != image' "$manifest" > "$work/checksums"
sha256sum "$base.AppImage" >> "$work/checksums"
sort -k2 "$work/checksums" > "$manifest"
