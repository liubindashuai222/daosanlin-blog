# 道三林随笔后端

服务监听 `:8080`。准备一个 MySQL 8 数据库后，在 `backend` 目录执行 `go run ./cmd/server`。`go` 是 Go 工具，`run` 会编译并启动指定包，`./` 从当前目录出发，`cmd/server` 是后端入口包。

| 环境变量 | 用法 |
| --- | --- |
| `MYSQL_DSN` | 必填。示例 `blog:示例密码@tcp(127.0.0.1:3306)/daosanlin_blog?charset=utf8mb4`，依次写数据库用户、密码、TCP 地址和已创建的库名。首次启动需要建表及读写权限。 |
| `UPLOAD_DIR` | 图片存储目录，默认 `bin/uploads`。容器或线上运行时将目录挂载到持久卷。 |
| `ADMIN_EMAIL`、`ADMIN_PASSWORD` | 两项一起设置以创建首位管理员，也可同时留空。管理员凭据在首次创建账户时写入数据库，已有邮箱必须属于管理员。密码长度为 8 至 72 字节。 |
| `COOKIE_SECURE` | 使用本地 HTTP 时设为 `false`，线上 HTTPS 时设为 `true`。默认 `false`。 |

把真实凭据放在已忽略的 `.env` 中，避免提交到 Git。Compose 会读取这些配置。直接启动 Go 进程时，通过 shell 或 IDE 的运行配置传入环境变量。

浏览器从同一站点访问 `/api` 与 `/uploads`。Vite 和 Web 反向代理保留浏览器请求的 `Host`，HTTPS 终止代理传递 `X-Forwarded-Proto: https`。本地通过 Compose 访问 Web 时使用 `http://127.0.0.1:18080`。

首次初始化会一次性植入 ID 为 1、2 的已发布示例。健康接口返回服务状态、站点名称与时间。公开列表可按 `q` 搜索标题、摘要或正文，也可按 `category` 筛选。公开列表与工作台列表中的 `body` 都为空字符串，公开详情与 `GET /api/studio/posts/{id}` 返回完整 Markdown。工作台详情支持管理员和文章作者读取各状态的稿件。

注册用户是普通作者，可以保存和提交自己的草稿。管理员可以发布、撤回、更新和删除文章。会话有效期为 7 天，退出后立即失效。登录后可通过 `multipart/form-data` 的 `file` 字段上传 JPEG、PNG、GIF 或可解码的 WebP 图片，单张上限 8 MiB 和 1600 万像素。单个 Go 实例独占上传目录时，目录上限为 512 MiB 和 4096 个文件。超限时上传接口返回 409。

在 `backend` 下运行 `go test ./...`。这里的 `test` 执行 Go 测试，`./...` 指当前目录和其所有子包。设置 `TEST_MYSQL_DSN` 后，同一命令还会运行 MySQL 集成测试，测试账号需要创建和删除临时测试数据库的权限。
