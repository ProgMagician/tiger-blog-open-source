#!/usr/bin/env bash
# 在开发机（本地/CI）构建前端并上传 dist 到服务器
# 用法: build-frontend.sh            # 只构建，产物在 src/My-Blog-Vue3/dist
# 环境变量: PUBLIC_URL 默认 https://example.com
# 说明: 服务器仅 1.8G 内存，不在服务器上跑 Vite 构建，避免内存抖动卡死
set -euo pipefail

PUBLIC_URL=${PUBLIC_URL:-https://example.com}
FRONTEND_DIR=${FRONTEND_DIR:-$(cd "$(dirname "$0")/../../frontend" && pwd)}

cd "$FRONTEND_DIR"
# lockfile 中部分 resolved 指向内网私有源 registry.npm.wps.cn，构建前统一替换为 npmmirror
sed -i 's#https://registry.npm.wps.cn#https://registry.npmmirror.com#g' package-lock.json
npm ci --registry=https://registry.npmmirror.com --no-audit --no-fund
VITE_API_BASE_URL=/api VITE_WEB_URL="$PUBLIC_URL" VITE_SITE_URL="$PUBLIC_URL" npm run build
echo "构建完成: $FRONTEND_DIR/dist"
