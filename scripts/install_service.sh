#!/usr/bin/env bash
set -euo pipefail

LABEL="com.SJasonP.LocalMonitor"
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
LOG_DIR="${PROJECT_DIR}/logs"
BIN_PATH="${PROJECT_DIR}/bin/localmonitor"
PLIST_PATH="${HOME}/Library/LaunchAgents/${LABEL}.plist"

mkdir -p "${LOG_DIR}" "${PROJECT_DIR}/bin" "${HOME}/Library/LaunchAgents"

if [[ ! -d "${PROJECT_DIR}/web/dist" || "${1:-}" == "--rebuild-web" ]]; then
  echo "正在构建前端 (pnpm)..."
  (cd "${PROJECT_DIR}/web" && pnpm install --frozen-lockfile && pnpm build)
fi

echo "正在编译 Go 二进制 (${BIN_PATH})..."
(cd "${PROJECT_DIR}" && go build -o "${BIN_PATH}" ./cmd/localmonitor)

cat > "${PLIST_PATH}" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>${LABEL}</string>
  <key>ProgramArguments</key>
  <array>
    <string>${BIN_PATH}</string>
    <string>-dir</string>
    <string>${PROJECT_DIR}</string>
  </array>
  <key>WorkingDirectory</key>
  <string>${PROJECT_DIR}</string>
  <key>EnvironmentVariables</key>
  <dict>
    <key>PATH</key>
    <string>${PATH}:/opt/homebrew/bin:/usr/local/bin:/usr/local/go/bin</string>
    <key>LOCALMONITOR_MANAGED_SERVICE</key>
    <string>launchd</string>
  </dict>
  <key>RunAtLoad</key>
  <true/>
  <key>KeepAlive</key>
  <true/>
  <key>StandardOutPath</key>
  <string>${LOG_DIR}/stdout.log</string>
  <key>StandardErrorPath</key>
  <string>${LOG_DIR}/stderr.log</string>
</dict>
</plist>
EOF

DOMAIN="gui/$(id -u)"
launchctl bootout "${DOMAIN}/${LABEL}" >/dev/null 2>&1 || true
sleep 1
launchctl bootstrap "${DOMAIN}" "${PLIST_PATH}"
launchctl kickstart -k "${DOMAIN}/${LABEL}" >/dev/null 2>&1 || true

echo "已安装并启动后台服务: ${LABEL}"
echo "Binary: ${BIN_PATH}"
echo "Plist:  ${PLIST_PATH}"
echo "Web UI: http://127.0.0.1:19097"
launchctl list | grep "${LABEL}" || true
