# 部署说明

## 环境要求

- Linux 服务器
- Docker Engine 和 Docker Compose v2
- 已解析到服务器的域名
- 可用的 HTTPS 证书

## 部署步骤

1. 克隆仓库并复制 `deploy/.env.example` 为 `deploy/.env`。
2. 修改数据库密码、JWT 密钥、域名和 CORS 配置。
3. 确认 `data/` 和日志目录位于服务器持久化磁盘。
4. 执行 `docker compose --env-file deploy/.env -f deploy/docker-compose.yml up -d --build`。
5. 执行 `deploy/scripts/health-check.sh` 检查服务状态。
6. 配置 HTTPS 和反向代理后，再将站点公开访问。

## 更新

```bash
git pull --ff-only
docker compose --env-file deploy/.env -f deploy/docker-compose.yml up -d --build
```

## 备份与恢复

使用 `deploy/scripts/backup.sh` 生成数据库备份。恢复前停止写入并确认备份文件来源。生产环境应将备份保存到独立磁盘或受控的远程存储。
