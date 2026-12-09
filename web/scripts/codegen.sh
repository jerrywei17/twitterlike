#!/usr/bin/env bash
# 依 contracts.version 產生 src/gen/（protobuf-es）。產物 commit 進 repo，不手改。
# 來源：monorepo 的 tag（例如 contracts/v0.38.0）底下的 backend/contracts。
set -euo pipefail
cd "$(dirname "$0")/.."

version="$(tr -d '[:space:]' < contracts.version)"
root="$(git rev-parse --show-toplevel)"

if ! git -C "$root" rev-parse -q --verify "refs/tags/$version" >/dev/null 2>&1; then
  echo "找不到 tag $version（請先 git fetch --tags）" >&2
  exit 1
fi

# Kafka 事件只給後端服務之間使用，不產生。
buf generate "$root/.git#tag=$version,subdir=backend/contracts" --exclude-path twitterlike/events
echo "已依 $version 產生 src/gen/"
