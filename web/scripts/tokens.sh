#!/usr/bin/env bash
# 依 design-tokens.version 複製 tokens.css 到 src/styles/。產物 commit 進 repo，不手改。
# 來源：monorepo 的 tag design-tokens/<版本>（例如 design-tokens/v0.2.0）。
set -euo pipefail
cd "$(dirname "$0")/.."

version="$(tr -d '[:space:]' < design-tokens.version)"
tag="design-tokens/$version"

if ! git rev-parse -q --verify "refs/tags/$tag" >/dev/null 2>&1; then
  echo "找不到 tag $tag（請先 git fetch --tags）" >&2
  exit 1
fi

git show "$tag:design-tokens/dist/web/tokens.css" > src/styles/tokens.css
echo "已依 design-tokens $version 更新 src/styles/tokens.css"
