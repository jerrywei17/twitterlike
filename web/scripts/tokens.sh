#!/usr/bin/env bash
# 依 design-tokens.version 複製 tokens.css 到 src/styles/。產物 commit 進 repo，不手改。
# 來源：本機 design-tokens repo 的同名 tag（預設 ../design-tokens，可用 DESIGN_TOKENS_REPO 覆寫）。
# TODO: design-tokens 推上 GitHub 後，本機沒有 repo 時改從 Release 下載。
set -euo pipefail
cd "$(dirname "$0")/.."

version="$(tr -d '[:space:]' < design-tokens.version)"
repo="${DESIGN_TOKENS_REPO:-../design-tokens}"

if ! git -C "$repo" rev-parse -q --verify "refs/tags/$version" >/dev/null 2>&1; then
  echo "找不到 $repo 的 tag $version（請先 clone design-tokens 並 git fetch --tags）" >&2
  exit 1
fi

git -C "$repo" show "$version:dist/web/tokens.css" > src/styles/tokens.css
echo "已依 design-tokens $version 更新 src/styles/tokens.css"
