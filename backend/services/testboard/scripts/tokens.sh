#!/usr/bin/env bash
# 依 design-tokens.version 從 design-tokens 的 web 產物產生 internal/web/static/tokens.css。產物 commit 進 repo，不手改。
# 來源：monorepo 的 tag design-tokens/<版本>。testboard 不用 Tailwind，因此把 @theme 的值改成一般的
# CSS 變數（:root），並略過只對 Tailwind 有意義的指令。
set -euo pipefail
cd "$(dirname "$0")/.."

version="$(tr -d '[:space:]' < design-tokens.version)"
tag="design-tokens/$version"

if ! git rev-parse -q --verify "refs/tags/$tag" >/dev/null 2>&1; then
  echo "找不到 tag $tag（請先 git fetch --tags）" >&2
  exit 1
fi

{
  echo "/* 由 services/testboard/scripts/tokens.sh 依 design-tokens $version 產生，請勿手動修改。 */"
  git show "$tag:design-tokens/dist/web/tokens.css" | awk '
    /^@custom-variant/ { next }
    /^@theme inline \{/ { skip = 1; next }
    skip && /^\}/ { skip = 0; next }
    skip { next }
    /^@theme \{/ { print ":root {"; next }
    /--[a-z]+-\*: initial;/ { next }
    /^\/\*.*(Tailwind|globals\.css|請勿手動修改)/ { next }
    { print }
  '
} > internal/web/static/tokens.css
echo "已依 design-tokens $version 更新 internal/web/static/tokens.css"
