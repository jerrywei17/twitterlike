#!/usr/bin/env bash
# 對每個已 clone 的子 repo 執行 git 指令。
# 用法：./scripts/each.sh status -sb
#       ./scripts/each.sh pull --ff-only
set -uo pipefail

if [[ $# -eq 0 ]]; then
  echo "用法：$0 <git 子指令> [參數...]" >&2
  exit 1
fi

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

status=0
while read -r dir _; do
  [[ -z "$dir" || "$dir" == \#* ]] && continue
  [[ -d "$dir/.git" ]] || continue
  echo "== $dir =="
  git -C "$dir" "$@" || status=1
  echo
done < repos.txt
exit $status
