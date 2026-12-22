#!/usr/bin/env bash
# 备份：MySQL 逻辑导出 + 部署配置/源码打包，保留 14 天
# 由 cron 每天 03:20 调用，也可手动执行
set -euo pipefail

ROOT=/opt/poemon-blog
BACKUP_DIR="$ROOT/backup"
TS=$(date +%Y%m%d-%H%M%S)
mkdir -p "$BACKUP_DIR"

# 1) 数据库逻辑备份（一致性快照，无需停服务）
docker exec poemon-mysql sh -c 'exec mysqldump -uroot -p"$MYSQL_ROOT_PASSWORD" --single-transaction --routines --triggers --databases "$MYSQL_DATABASE"' \
  | gzip > "$BACKUP_DIR/mysql-$TS.sql.gz"

# 2) 配置 + 源码打包（不含 data/、.git、node_modules，数据库数据已在上一步导出）
tar czf "$BACKUP_DIR/config-$TS.tar.gz" -C "$ROOT" --exclude='src/.git' --exclude='src/My-Blog-Vue3/node_modules' deploy src

# 3) 清理 14 天前的备份
find "$BACKUP_DIR" -maxdepth 1 -name '*.gz' -mtime +14 -delete

echo "[$(date '+%F %T')] backup done: mysql-$TS.sql.gz config-$TS.tar.gz"
