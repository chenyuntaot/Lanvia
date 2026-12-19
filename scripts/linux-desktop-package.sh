#!/bin/sh
set -eu
cd "$(dirname "$0")/.."

test "$#" -eq 7
arch=$1
version=$2
agent=$3
desktop=$4
stage=$5
output=$6

install -d "$stage/usr/bin" \
    "$stage/usr/lib/systemd/system/lanvia-agent.service.d" \
    "$stage/usr/share/applications" "$stage/usr/share/polkit-1/actions" \
    "$stage/usr/share/icons/hicolor/256x256/apps"
install -m 0755 "$agent" "$stage/usr/bin/lanvia"
install -m 0755 "$desktop" "$stage/usr/bin/lanvia-desktop"
install -m 0644 packaging/lanvia-agent.service "$stage/usr/lib/systemd/system/"
install -m 0644 packaging/linux/desktop.conf "$stage/usr/lib/systemd/system/lanvia-agent.service.d/"
install -m 0644 packaging/linux/app.abilo.desktop.desktop "$stage/usr/share/applications/"
install -m 0644 packaging/linux/app.abilo.desktop.policy "$stage/usr/share/polkit-1/actions/"
install -m 0644 cmd/lanvia/ui/lanvia-icon.png "$stage/usr/share/icons/hicolor/256x256/apps/app.abilo.desktop.png"

case "$7" in
deb)
    install -d "$stage/DEBIAN"
    cat >"$stage/DEBIAN/control" <<CONTROL
Package: lanvia-desktop
Version: $version
Architecture: $arch
Section: net
Priority: optional
Maintainer: Lanvia
Depends: adduser, init-system-helpers, systemd, iproute2, ca-certificates, pkexec, libgtk-4-1, libwebkitgtk-6.0-4
Description: Lanvia desktop client and network service
 A graphical client and a background service for the Lanvia private network.
CONTROL
    for script in postinst prerm postrm; do
        install -m 0755 "packaging/linux/$script" "$stage/DEBIAN/"
    done
    if command -v dpkg-deb >/dev/null 2>&1; then
        dpkg-deb --root-owner-group --build "$stage" "$output"
    else
        workdir=$(pwd -P)
        docker run --rm --network none -v "$workdir:/workspace" -w /workspace ubuntu:24.04 \
            dpkg-deb --root-owner-group --build "$stage" "$output"
    fi
    ;;
rpm)
    case "$arch" in amd64) rpm_arch=x86_64 ;; arm64) rpm_arch=aarch64 ;; esac
    install -d "$stage/usr/lib/sysusers.d"
    install -m 0644 packaging/linux/lanvia.sysusers.conf "$stage/usr/lib/sysusers.d/lanvia.conf"
    workdir=$(pwd -P)
    stage_abs=$(cd "$stage" && pwd -P)
    if command -v rpmbuild >/dev/null 2>&1; then
        rpmbuild -bb --target "$rpm_arch" \
            --define "_topdir $stage_abs/rpmbuild" \
            --define "_build_id_links none" --define "__strip /bin/true" \
            --define "lanvia_version $version" \
            --define "lanvia_payload $stage_abs" \
            --define "lanvia_hooks $workdir/packaging/linux" \
            "$workdir/packaging/linux/rpm/lanvia-desktop.spec"
    else
        docker run --rm --network none -v "$workdir:/workspace" -w /workspace lanvia-rpm-builder:fedora44 \
            rpmbuild -bb --target "$rpm_arch" \
            --define "_topdir /workspace/$stage/rpmbuild" \
            --define "_build_id_links none" --define "__strip /bin/true" \
            --define "lanvia_version $version" \
            --define "lanvia_payload /workspace/$stage" \
            --define "lanvia_hooks /workspace/packaging/linux" \
            packaging/linux/rpm/lanvia-desktop.spec
    fi
    install -m 0644 "$stage/rpmbuild/RPMS/$rpm_arch/lanvia-desktop-$version-1.$rpm_arch.rpm" "$output"
    ;;
arch)
    test "$arch" = amd64
    install -d "$stage/usr/lib/sysusers.d"
    install -m 0644 packaging/linux/lanvia.sysusers.conf "$stage/usr/lib/sysusers.d/lanvia.conf"
    cat >"$stage/.PKGINFO" <<CONTROL
pkgname = lanvia-desktop
pkgbase = lanvia-desktop
pkgver = $version-1
pkgdesc = Lanvia desktop client and network service
builddate = $(date +%s)
size = $(du -sk "$stage/usr" | awk '{print $1 * 1024}')
arch = x86_64
depend = systemd
depend = iproute2
depend = ca-certificates
depend = polkit
depend = gtk4
depend = webkitgtk-6.0
CONTROL
    {
        printf 'enable_agent() {\n'
        cat packaging/linux/enable-agent.sh
        printf '}\n\n'
        cat packaging/linux/arch/install.sh
    } > "$stage/.INSTALL"
    case "$(tar --version)" in
        *bsdtar*) set -- --uid 0 --gid 0 ;;
        *) set -- --owner=0 --group=0 ;;
    esac
    COPYFILE_DISABLE=1 tar --no-xattrs "$@" -cf "$stage/package.tar" -C "$stage" .PKGINFO .INSTALL usr
    zstd -q -f "$stage/package.tar" -o "$output"
    ;;
*)
    printf 'Unknown Linux desktop package format: %s\n' "$7" >&2
    exit 2
    ;;
esac
