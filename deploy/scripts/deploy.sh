#!/usr/bin/env bash
# 一键构建并启动/更新博客服务
# 用法: deploy.sh             # 增量构建并启动
#       deploy.sh --pull      # 先拉取最新源码再构建（需要服务器能访问 GitHub）
set -euo pipefail

ROOT=/opt/poemon-blog
cd "$ROOT/deploy"

if [[ "${1:-}" == "--pull" ]]; then
  git -C "$ROOT/src" pull --ff-only || { echo "源码拉取失败，继续用本地源码构建"; }
fi

docker compose up -d --build
docker compose ps
