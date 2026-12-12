#!/bin/sh
set -eu
version=$1 amd=$2 arm=$3 out=$4
here=$(cd "$(dirname "$0")" && pwd)
root=$(mktemp -d)
mkdir -p "$root/usr/local/bin" "$root/Applications/Machiot.app/Contents/MacOS" "$out"
for b in machiotd machiotsim; do
  lipo -create -output "$root/usr/local/bin/$b" "$amd/$b" "$arm/$b"
  chmod 755 "$root/usr/local/bin/$b"
done
app="$root/Applications/Machiot.app/Contents"
sed "s/@VERSION@/$version/" "$here/Info.plist" > "$app/Info.plist"
cp "$here/launch.sh" "$app/MacOS/Machiot"
chmod 755 "$app/MacOS/Machiot"
if [ -n "${MAC_APP_IDENTITY:-}" ]; then
  for b in machiotd machiotsim; do
    codesign --force --timestamp --options runtime --sign "$MAC_APP_IDENTITY" "$root/usr/local/bin/$b"
  done
  codesign --force --timestamp --options runtime --sign "$MAC_APP_IDENTITY" "$root/Applications/Machiot.app"
fi
pkg="$out/machiot-$version-macos.pkg"
pkgbuild --root "$root" --identifier io.github.machiot.pkg --version "$version" --install-location / \
  ${MAC_INSTALLER_IDENTITY:+--sign "$MAC_INSTALLER_IDENTITY"} "$pkg"
echo "$pkg"
