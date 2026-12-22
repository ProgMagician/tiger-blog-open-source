#!/usr/bin/env bash
# 从备份恢复数据库
# 用法: restore.sh /opt/poemon-blog/backup/mysql-YYYYmmdd-HHMMSS.sql.gz
set -euo pipefail

if [[ $# -ne 1 ]]; then
  echo "用法: $0 <mysql-备份文件.sql.gz>"
  exit 1
fi
FILE="$1"
[[ -f "$FILE" ]] || { echo "备份文件不存在: $FILE"; exit 1; }

echo "即将导入 $FILE 到 poemon-mysql（会覆盖现有 myblog 数据）"
read -r -p "确认继续? [y/N] " ans
[[ "$ans" == "y" || "$ans" == "Y" ]] || { echo "已取消"; exit 1; }

gunzip -c "$FILE" | docker exec -i poemon-mysql sh -c 'exec mysql -uroot -p"$MYSQL_ROOT_PASSWORD"'
echo "恢复完成"
