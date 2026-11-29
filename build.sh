#!/bin/sh
set -e
cd "$(dirname "$0")"
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o build/dawnlab .
mkdir -p AppDir/usr/bin
cp build/dawnlab AppDir/usr/bin/dawnlab
appimagetool AppDir build/DawnLab-x86_64.AppImage
