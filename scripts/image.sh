#!/bin/sh
set -eu
cd "$(dirname "$0")/.."

case "${1:-$(uname -m)}" in
    amd64|x86_64) arch=amd64 ;;
    arm64|aarch64) arch=arm64 ;;
    *) echo 'Usage: sh scripts/image.sh [amd64|arm64]' >&2; exit 2 ;;
esac

context="dist/lanvia-server-linux-$arch"
if [ ! -x "$context/lanvia-server" ]; then
    echo 'Run sh scripts/release.sh to prepare the server and client packages.' >&2
    exit 1
fi
tag=$(awk '$1 == "image:" { print $2; exit }' "$context/compose.yml")
stage=$(mktemp -d dist/.image.XXXXXX)
trap 'rm -rf "$stage"' EXIT

docker build --platform "linux/$arch" -t "$tag" "$context"
docker image save -o "$stage/image.tar" "$tag"
archive="dist/lanvia-image-linux-$arch.tar.gz"
gzip -c "$stage/image.tar" > "$stage/image.tar.gz"
mv -f "$stage/image.tar.gz" "$archive"
printf '%s\n' "$archive"
