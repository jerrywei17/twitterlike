#!/usr/bin/env bash
# 依 repos.txt clone 所有子 repo。已存在的目錄會跳過。
# 用法：GIT_BASE=git@github.com:twitterlike ./scripts/bootstrap.sh
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

if [[ -z "${GIT_BASE:-}" ]]; then
  echo "請設定 GIT_BASE，例如：GIT_BASE=git@github.com:twitterlike $0" >&2
  exit 1
fi

os="$(uname -s)"

while read -r dir repo platform; do
  [[ -z "$dir" || "$dir" == \#* ]] && continue
  if [[ "${platform:-}" == "macos" && "$os" != "Darwin" ]]; then
    echo "skip  $dir（僅限 macOS）"
    continue
  fi
  if [[ -d "$dir/.git" ]]; then
    echo "exist $dir"
    continue
  fi
  echo "clone $dir <- $GIT_BASE/$repo.git"
  git clone "$GIT_BASE/$repo.git" "$dir"
done < repos.txt
