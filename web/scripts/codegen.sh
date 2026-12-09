#!/usr/bin/env bash
# 依 contracts.version 產生 src/gen/（protobuf-es）。產物 commit 進 repo，不手改。
# 來源：本機 backend repo 的同名 tag（預設 ../backend，可用 BACKEND_REPO 覆寫）。
# TODO: backend 開始發布 GitHub Release 後，本機沒有 repo 時改從 Release 下載 spec。
set -euo pipefail
cd "$(dirname "$0")/.."

version="$(tr -d '[:space:]' < contracts.version)"
backend="${BACKEND_REPO:-../backend}"

if ! git -C "$backend" rev-parse -q --verify "refs/tags/$version" >/dev/null 2>&1; then
  echo "找不到 $backend 的 tag $version（請先 clone backend 並 git fetch --tags）" >&2
  exit 1
fi

# Kafka 事件只給後端服務之間使用，不產生。
buf generate "$backend/.git#tag=$version,subdir=contracts" --exclude-path twitterlike/events
echo "已依 $version 產生 src/gen/"
