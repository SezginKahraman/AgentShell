#!/bin/bash
# Mac uygulamasını bin/AgentShell.app olarak derler. Xcode araçları yeter; imza yereldir, uygulama yalnız bu Mac içindir.
set -euo pipefail
cd "$(dirname "$0")/.."
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
app="$work/AgentShell.app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources" "$work/AgentShell.iconset"
cp mac/Info.plist "$app/Contents/Info.plist"
plutil -insert AgentShellServer -string "$PWD/bin/agentshell" "$app/Contents/Info.plist"
swiftc -O -swift-version 5 -target "$(uname -m)-apple-macos13.3" mac/*.swift -o "$app/Contents/MacOS/AgentShell"
for size in 16 32 128 256; do
  sips -z $size $size web/public/agent_shell_logo.png --out "$work/AgentShell.iconset/icon_${size}x${size}.png" >/dev/null
  sips -z $((size * 2)) $((size * 2)) web/public/agent_shell_logo.png --out "$work/AgentShell.iconset/icon_${size}x${size}@2x.png" >/dev/null
done
iconutil -c icns "$work/AgentShell.iconset" -o "$app/Contents/Resources/AgentShell.icns"
codesign --force --sign - "$app"
mkdir -p bin
rm -rf bin/AgentShell.app
mv "$app" bin/AgentShell.app
echo "bin/AgentShell.app hazır"
