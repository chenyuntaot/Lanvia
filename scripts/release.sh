#!/bin/sh
set -eu
cd "$(dirname "$0")/.."

version=$(awk '$1 == "Version" { gsub(/"/, "", $3); print $3; exit }' internal/protocol/types.go)
test -n "$version"
# Produce portable archives on macOS as well as Linux.
export COPYFILE_DISABLE=1
out=dist
mkdir -p "$out/bin"
resources=$(mktemp -d "$out/.release.XXXXXX")
trap 'rm -rf "$resources"' EXIT
curl --connect-timeout 15 --max-time 180 --retry 2 -fsSL https://www.wintun.net/builds/wintun-0.14.1.zip -o "$resources/wintun.zip"
expected=07c256185d6ee3652e09fa55c0b673e2624b565e02c4b9091c79ca7d2f24ef51
printf '%s  %s\n' "$expected" "$resources/wintun.zip" | shasum -a 256 -c -
unzip -q "$resources/wintun.zip" -d "$resources"
command -v zstd >/dev/null
if ! command -v makensis >/dev/null 2>&1; then
    echo 'Install NSIS (makensis) to build Windows installers.' >&2
    exit 1
fi
if ! command -v rpmbuild >/dev/null 2>&1; then
    if ! docker image inspect lanvia-rpm-builder:fedora44 >/dev/null 2>&1; then
        docker build -t lanvia-rpm-builder:fedora44 packaging/linux/rpm
    fi
fi
for arch in amd64 arm64; do
    CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -ldflags "-s -w" -o "$out/bin/lanvia-linux-$arch" ./cmd/lanvia
    windows="$resources/windows-$arch"
    mkdir -p "$windows"
    CGO_ENABLED=0 GOOS=windows GOARCH="$arch" go build -tags desktop,production -trimpath -ldflags "-s -w -H=windowsgui" -o "$windows/Lanvia.exe" ./cmd/lanvia
    cp "$resources/wintun/bin/$arch/wintun.dll" "$windows/"
    cp "$resources/wintun/LICENSE.txt" "$windows/Wintun-LICENSE.txt"
    case "$arch" in
        amd64) arch_label=x64; arch_machine=34404 ;;
        arm64) arch_label=ARM64; arch_machine=43620 ;;
    esac
    installer="Lanvia-windows-$arch-setup.exe"
    makensis -WX -V2 "-DVERSION=$version" "-DARCH_LABEL=$arch_label" "-DARCH_MACHINE=$arch_machine" \
        "-DPAYLOAD=$PWD/$windows" "-DOUTPUT=$PWD/$resources/$installer" packaging/windows/lanvia.nsi
    mv -f "$resources/$installer" "$out/"

    CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -tags desktop,production,purego -trimpath \
        -ldflags "-s -w" -o "$resources/lanvia-desktop-$arch" ./cmd/lanvia
    for format in deb rpm; do
        sh scripts/linux-desktop-package.sh "$arch" "$version" "$out/bin/lanvia-linux-$arch" \
            "$resources/lanvia-desktop-$arch" "$resources/$format-$arch" \
            "$resources/lanvia-desktop-linux-$arch.$format" "$format"
        mv -f "$resources/lanvia-desktop-linux-$arch.$format" "$out/"
    done
    if [ "$arch" = amd64 ]; then
        sh scripts/linux-desktop-package.sh "$arch" "$version" "$out/bin/lanvia-linux-$arch" \
            "$resources/lanvia-desktop-$arch" "$resources/arch-$arch" \
            "$resources/lanvia-desktop-linux-amd64.pkg.tar.zst" arch
        mv -f "$resources/lanvia-desktop-linux-amd64.pkg.tar.zst" "$out/"
    fi

    linux="$resources/lanvia-linux-$arch"
    mkdir -p "$linux"
    cp "$out/bin/lanvia-linux-$arch" "$linux/lanvia"
    cp packaging/lanvia-agent.service README.md "$linux/"
    cp internal/dashboard/ui/guide.md "$linux/Lanvia-Guide.md"
    tar --no-xattrs -czf "$out/lanvia-linux-$arch.tar.gz" -C "$resources" "lanvia-linux-$arch"

    rm -rf "$out/lanvia-linux-$arch"
    mv "$linux" "$out/"
done

if [ "$(uname -s)" = Darwin ]; then
    stage="$resources/macos"
    app="$stage/Lanvia.app"
    mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
    for arch in amd64 arm64; do
        CGO_ENABLED=1 MACOSX_DEPLOYMENT_TARGET=13.0 GOOS=darwin GOARCH="$arch" \
            go build -tags desktop,production -trimpath \
            -ldflags "-s -w -extldflags=-mmacosx-version-min=13.0" \
            -o "$stage/Lanvia-$arch" ./cmd/lanvia
    done
    lipo -create "$stage/Lanvia-arm64" "$stage/Lanvia-amd64" -output "$app/Contents/MacOS/Lanvia"
    cat > "$app/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleDisplayName</key><string>Lanvia</string>
  <key>CFBundleName</key><string>Lanvia</string>
  <key>CFBundleExecutable</key><string>Lanvia</string>
  <key>CFBundleIdentifier</key><string>app.abilo.desktop</string>
  <key>CFBundleVersion</key><string>$version</string>
  <key>CFBundleShortVersionString</key><string>$version</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>LSMinimumSystemVersion</key><string>13.0</string>
  <key>LSUIElement</key><true/>
  <key>NSLocalNetworkUsageDescription</key><string>Lanvia 使用局域网发现已配对的设备并建立直连。</string>
  <key>NSHighResolutionCapable</key><true/>
</dict>
</plist>
PLIST
    xcrun actool --compile "$app/Contents/Resources" --platform macosx \
        --minimum-deployment-target 13.0 --app-icon AppIcon \
        --output-partial-info-plist "$stage/icon.plist" packaging/macos/AppIcon.icon
    /usr/libexec/PlistBuddy -c "Merge $stage/icon.plist" "$app/Contents/Info.plist"
    signing_identity=${LANVIA_MAC_SIGN_IDENTITY:-${ABILO_MAC_SIGN_IDENTITY:--}}
    if [ "$signing_identity" = "-" ]; then
        codesign --force --sign - "$app"
    else
        codesign --force --options runtime --timestamp --sign "$signing_identity" "$app"
    fi
    codesign --verify --deep --strict "$app"
    ditto -c -k --keepParent "$app" "$stage/Lanvia-macOS.zip"
    rm -rf "$out/Lanvia.app"
    mv "$app" "$out/Lanvia.app"
    mv -f "$stage/Lanvia-macOS.zip" "$out/Lanvia-macOS.zip"
fi

for arch in amd64 arm64; do
    name="lanvia-server-linux-$arch"
    server="$resources/$name"
    mkdir -p "$server"
    CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -ldflags "-s -w" -o "$server/lanvia-server" ./cmd/lanvia-server
    cp deploy/compose.yml deploy/compose.port80.yml deploy/Caddyfile deploy/Caddy-LICENSE \
        deploy/Dockerfile deploy/.env.example deploy/.dockerignore README.md "$server/"
    cp internal/dashboard/ui/guide.md "$server/Lanvia-Guide.md"
    tar --no-xattrs -czf "$out/$name.tar.gz" -C "$resources" "$name"
    rm -rf "$out/$name"
    mv "$server" "$out/"
done
