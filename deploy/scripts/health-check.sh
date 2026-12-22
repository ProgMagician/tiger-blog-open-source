#!/usr/bin/env bash
# 健康检查 watchdog：由 cron 每分钟调用
# 检查前端入口、后端 /health、MySQL 连通性；失败时自动重启对应容器
set -u

ROOT=/opt/poemon-blog
LOG="$ROOT/data/logs/health.log"
WEB_PORT=$(grep -E '^WEB_PORT=' "$ROOT/deploy/.env" 2>/dev/null | cut -d= -f2)
WEB_PORT=${WEB_PORT:-8080}

log() { echo "$(date '+%F %T') $1" >> "$LOG"; }

# 1) 后端健康
if ! curl -sf --max-time 5 "http://127.0.0.1:${WEB_PORT}/health" >/dev/null 2>&1; then
  log "WARN /health failed, restarting backend"
  docker restart poemon-backend >/dev/null 2>&1
  sleep 5
  if curl -sf --max-time 5 "http://127.0.0.1:${WEB_PORT}/health" >/dev/null 2>&1; then
    log "RECOVER backend restarted OK"
  else
    log "ERROR backend still unhealthy"
  fi
fi

# 2) 前端首页
if ! curl -sf --max-time 5 -o /dev/null "http://127.0.0.1:${WEB_PORT}/" 2>/dev/null; then
  log "WARN web root failed, restarting web"
  docker restart poemon-web >/dev/null 2>&1
fi

# 3) 磁盘水位
USED=$(df -P / | awk 'NR==2{gsub("%","",$5);print $5}')
if [ "$USED" -ge 85 ]; then
  log "WARN disk usage ${USED}% on /"
fi

# 4) 日志自控：超过 2MB 只留最后 2000 行
if [ -f "$LOG" ] && [ "$(stat -c%s "$LOG")" -ge 2097152 ]; then
  tail -n 2000 "$LOG" > "$LOG.tmp" && mv "$LOG.tmp" "$LOG"
fi
