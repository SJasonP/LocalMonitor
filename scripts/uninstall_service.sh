#!/usr/bin/env bash
set -euo pipefail

LABEL="com.SJasonP.LocalMonitor"
PLIST_PATH="${HOME}/Library/LaunchAgents/${LABEL}.plist"
DOMAIN="gui/$(id -u)"

launchctl bootout "${DOMAIN}/${LABEL}" >/dev/null 2>&1 || true
if [[ -f "${PLIST_PATH}" ]]; then
  rm -f "${PLIST_PATH}"
  echo "已卸载并删除: ${PLIST_PATH}"
else
  echo "未发现 plist 文件: ${PLIST_PATH}"
fi
