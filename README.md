# Tiger Blog

一个基于 Vue 3、Go API、MySQL 和 Nginx 的个人博客项目整理版。

本仓库包含前端源码、Docker Compose 部署模板、Nginx 配置、数据库配置示例和运维脚本。生产环境的密码、Token、数据库数据、服务器备份、对象存储配置、音乐文件和日志均不包含在仓库中。

## 快速开始

```bash
cp deploy/.env.example deploy/.env
# 编辑 deploy/.env，填写自己的域名和随机密码
docker compose --env-file deploy/.env -f deploy/docker-compose.yml up -d --build
```

生成随机 JWT 密钥可以使用 `openssl rand -base64 48`。部署前请修改数据库密码、JWT 密钥、域名和 CORS 白名单。

## 目录

- `frontend/` Vue 3 前端源码
- `deploy/` Docker、Nginx、MySQL 和维护脚本
- `docs/` 部署与运维说明

## 注意

`backend/` 包含 Go API 源码和数据库结构。部署文件中的构建上下文可直接指向 `backend/`。生产部署还需要自行准备 HTTPS 证书、域名解析、备份策略和邮件服务。

## 安全

请勿把 `.env`、真实数据库、Token、SSH 私钥、音乐文件或服务器备份提交到 Git。若凭据曾经出现在聊天、日志或仓库中，应立即轮换。
