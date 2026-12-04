#!/bin/sh
# Builds Machiot-<version>.pkg: a universal machiotd and machiotsim in /usr/local/bin, and Machiot.app,
# which opens Terminal running "machiotd --desktop serve" (the dashboard opens in the browser; closing the
# window stops Machiot). Usage: build.sh <version> <amd64 dir> <arm64 dir> <out dir>
# Optional signing, when the variables are set (installers.yml fills them from secrets):
#   MAC_APP_IDENTITY        "Developer ID Application: …"  codesigns the binaries (hardened runtime)
#   MAC_INSTALLER_IDENTITY  "Developer ID Installer: …"    signs the .pkg
#   then notarize the .pkg with notarytool and staple it (see the workflow).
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
