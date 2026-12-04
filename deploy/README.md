# 道三林随笔部署手册

公网启用前请核对两个入口。Compose 的 Web 端口仅绑定本机回环地址，公网流量应先经过下文配置了 HTTPS 与限流的宿主机 Nginx。上线时从浏览器确认登录后的会话 Cookie 带有 Secure 属性。

图片达到 512 MiB 或 4096 个文件的总限额后，服务会保留原有图片并拒绝新增。处理时先按本手册同时备份数据库与图片，再由博主核对公开稿、草稿、待审稿和可能保留的直接链接。停下 API 后只移走已确认可清理的文件，保留恢复副本，重新启动 API 以重新统计用量。删除文章不会连带删除可能被其他稿件引用的图片。

Compose 启动 `db`（MySQL 8.4）、`api`（Go，容器内监听 `:8080`）和 `web`（Nginx 和 Vue 的构建产物）。本机入口是 `http://127.0.0.1:18080`。前端在同一个站点发起 `/api/...` 和 `/uploads/...` 请求，Nginx 将原始路径和查询参数转给 API，浏览器可以按同源规则携带会话 Cookie。直接访问前端子路由时，Nginx 会返回 `index.html`，再由 Vue 处理路由。

## 1. 配置并在本机启动

启动本机 Docker 引擎，以下命令在仓库根目录执行。初次配置时复制环境变量模板，并生成三份随机密码。

```sh
cp .env.example .env
chmod 600 .env
openssl rand -hex 24
```

- `cp` 复制文件。`.env.example` 是源文件，`.env` 是目标文件，开头的点让它们默认隐藏。已有 `.env` 时直接编辑原文件。
- `chmod` 设置文件权限。`600` 让文件所有者可读写，其他用户无权限。`.env` 已被 Git 忽略。
- `openssl` 调用 OpenSSL 工具，`rand` 生成随机字节，`-hex` 用十六进制显示，`24` 指生成 24 字节。执行三次，把三个不同的值分别填入 `.env` 的 `MYSQL_ROOT_PASSWORD`、`MYSQL_PASSWORD` 和 `ADMIN_PASSWORD`。十六进制字符可直接用于 MySQL DSN。

填入 `ADMIN_EMAIL`，作为初始管理员邮箱。`MYSQL_DATABASE` 和 `MYSQL_USER` 分别是库名和普通应用账号，保留示例值即可。Compose 用这两个值与 `MYSQL_PASSWORD` 拼成 `MYSQL_DSN`，并设置 `UPLOAD_DIR=/data/uploads`。只在本机通过 HTTP 验证登录时，将 `COOKIE_SECURE` 改成 `false`。公网 HTTPS 使用 `true`。MySQL 在空数据卷初始化时创建库和用户，已有数据卷中的 MySQL 密码需通过数据库操作修改。

```sh
docker compose config --quiet
docker compose build api web
docker compose up -d --no-build --wait
docker compose ps
curl -v http://127.0.0.1:18080/api/health
```

- `docker` 是 Docker 命令行工具，`compose` 操作当前目录的多容器项目，默认读取 `compose.yaml` 和 `.env`。下文同样如此。
- `config` 解析 Compose 文件和变量。`--quiet` 只报告错误，避免在终端展开数据库 DSN 与密码。
- `build` 构建镜像，`api web` 指定要构建的两个服务。Go 从 `backend/cmd/server` 编译，前端先按锁文件安装 npm 依赖，再将生产文件输出到 `dist`。
- `up` 创建并启动服务。`-d` 让容器在后台运行，`--no-build` 使用已经构建的镜像，`--wait` 等待服务运行并通过健康检查。
- `ps` 列出当前项目容器、健康状态及宿主机端口映射。
- `curl` 发起 HTTP 请求。`-v` 显示连接过程、请求头和响应头。这里请求 Nginx 的回环入口及 `/api/health` 路径，看到 HTTP `200` 和健康 JSON 后可访问站点首页。

如果服务启动失败，先根据 `ps` 的状态判断哪一层出错，再读这三层的日志。入口出现 `502` 时，检查 `api` 是否在线，以及它能否连接 `db`。如果页面能打开但登录后会话没有保留，在浏览器 Network 中查看登录响应的 `Set-Cookie` 及后续 `/api/auth/me` 请求是否带有 `Cookie`。

```sh
docker compose logs --tail 80 db api web
```

`logs` 读取服务日志，`--tail 80` 显示每个服务最近的 80 行，`db api web` 指定服务范围。容器退出时由 `unless-stopped` 策略重启。每个容器的 JSON 日志按 `10m` 轮转，最多保留三份。Nginx 访问日志记录方法、路径、状态、响应大小和耗时，省略查询字符串与 Referer。

## 2. 为 2 GiB ECS 准备镜像和 HTTPS

MySQL 配置了 128 MiB InnoDB 缓冲池、16 MiB InnoDB 日志缓冲、30 个连接、32 MiB TempTable RAM 上限和 768 MiB 容器内存上限，并关闭 Performance Schema。数据库数据保存在 `mysql_data`，图片保存在 `uploads`。在本机或 CI 构建镜像，ECS 负责运行镜像和持久化数据。容器 Nginx 用 4 级 gzip 压缩符合条件的 HTML、JavaScript、CSS、JSON 和 SVG 响应，并返回 `Vary: Accept-Encoding`，让缓存区别压缩与未压缩的版本。 [Nginx gzip 文档](https://nginx.org/en/docs/http/ngx_http_gzip_module.html)

在目标机器用 `uname -m` 检查架构。`uname` 查询系统信息，`-m` 输出硬件架构。`x86_64` 对应 `linux/amd64`，`aarch64` 对应 `linux/arm64`。以下构建命令以 `linux/amd64` 为例。

```sh
mkdir -p backups
DOCKER_DEFAULT_PLATFORM=linux/amd64 BLOG_IMAGE_TAG=release-001 docker compose build api web
docker image save -o backups/daosanlin-blog-images.tar daosanlin-blog-api:release-001 daosanlin-blog-web:release-001
```

- `mkdir` 创建目录。`-p` 按需创建父目录，目录已存在时也可执行。`backups` 用来收纳归档文件，已被 Git 忽略。
- 命令前的两个 `变量=值` 只影响本次 `docker compose build`。`DOCKER_DEFAULT_PLATFORM` 指定构建平台，`BLOG_IMAGE_TAG` 给两个项目镜像设置相同版本标签。`api web` 仍是构建的服务名。 [Docker Compose 构建文档](https://docs.docker.com/reference/cli/docker/compose/build/)
- `docker image` 管理镜像，`save` 将镜像打包，`-o` 后是输出文件。最后两个参数是要归档的镜像，冒号后的 `release-001` 是版本标签。

将镜像归档和本版本的 `compose.yaml` 传到目标机。以下命令假设归档放在 `backups/` 下，且已按第 1 节在目标机配好独立的 `.env`，其中 `BLOG_IMAGE_TAG=release-001`、`COOKIE_SECURE=true`。数据库和管理员密码留在目标机的 `.env` 中。

```sh
docker image load -i backups/daosanlin-blog-images.tar
docker compose pull db
docker compose up -d --no-build --wait
```

- `docker image load` 导入镜像。`-i` 后是要读取的镜像归档路径。
- `pull` 下载镜像。`db` 只选择数据库服务所用的 `mysql:8.4`。
- `up` 启动服务，`-d` 后台运行，`--no-build` 使用已导入或已拉取的镜像，`--wait` 等待服务就绪。

域名指向目标机后，由宿主机 Nginx 在 443 终止 TLS。将下列站点配置装入宿主机 Nginx 的 `http` 块下，例如通过该块包含的站点文件，替换证书与私钥路径，并配置证书续期。公网入站对网站只开放 80 和 443。Compose 的 `18080` 绑定到 `127.0.0.1`，MySQL 和 Go 端口留在容器网络。两层的请求体上限均为 16 MiB，API 会验证图片最多 8 MiB。

宿主机 Nginx 直接接收公网连接，用该连接的客户端地址计数，并用这个地址覆盖转发的 `X-Forwarded-For`。直接面向公网时，请让 `$remote_addr` 保持为连接来源。若日后加装 CDN 或负载均衡，仅允许该代理的可信网段提供客户端地址，并限制外部绕过代理直连宿主机。内层 Nginx 保留传给应用的 HTTPS 协议信息。 [Nginx 客户端地址文档](https://nginx.org/en/docs/http/ngx_http_realip_module.html)

每个客户端 IP 的注册 POST 为每分钟 4 次，允许额外突发 4 次。登录与退出 POST 合计每分钟 12 次，允许突发 10 次。图片上传 POST 每分钟 20 次，允许突发 8 次。突发额度内立即转发，超限返回 `429` 和 JSON 错误。检查会话、编辑文章和读取图片走常规转发。两层 Nginx 的访问日志都省略查询字符串与 Referer。 [Nginx 请求限流文档](https://nginx.org/en/docs/http/ngx_http_limit_req_module.html)

```nginx
log_format daosanlin '$remote_addr [$time_local] "$request_method $uri $server_protocol" '
                     '$status $body_bytes_sent $request_time';

map "$request_method:$uri" $blog_registration_client {
    default "";
    "POST:/api/auth/register" $binary_remote_addr;
}

map "$request_method:$uri" $blog_session_client {
    default "";
    "POST:/api/auth/login" $binary_remote_addr;
    "POST:/api/auth/logout" $binary_remote_addr;
}

map "$request_method:$uri" $blog_upload_client {
    default "";
    "POST:/api/uploads" $binary_remote_addr;
}

limit_req_zone $blog_registration_client zone=blog_registration:1m rate=4r/m;
limit_req_zone $blog_session_client zone=blog_session:1m rate=12r/m;
limit_req_zone $blog_upload_client zone=blog_upload:1m rate=20r/m;

server {
    listen 80;
    server_name daosanlin.top;
    access_log /var/log/nginx/daosanlin.access.log daosanlin;
    return 301 https://daosanlin.top$request_uri;
}

server {
    listen 443 ssl;
    server_name daosanlin.top;
    access_log /var/log/nginx/daosanlin.access.log daosanlin;

    ssl_certificate /path/to/fullchain.pem;
    ssl_certificate_key /path/to/privkey.pem;
    ssl_protocols TLSv1.2 TLSv1.3;
    client_max_body_size 16m;

    limit_req_status 429;
    error_page 429 = @blog_rate_limited;

    location / {
        limit_req zone=blog_registration burst=4 nodelay;
        limit_req zone=blog_session burst=10 nodelay;
        limit_req zone=blog_upload burst=8 nodelay;

        proxy_pass http://127.0.0.1:18080;
        proxy_http_version 1.1;
        proxy_set_header Host $http_host;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header X-Forwarded-For $remote_addr;
    }

    location @blog_rate_limited {
        default_type application/json;
        return 429 '{"error":"请求过于频繁，请稍后再试"}';
    }
}
```

```sh
sudo nginx -t
sudo systemctl reload nginx
curl -v https://daosanlin.top/api/health
```

- `sudo` 用管理员权限运行后面的命令。`nginx -t` 检查站点配置和证书文件能否加载。通过后再重载。
- `systemctl` 管理 systemd 服务，`reload` 让 `nginx` 服务重读配置。
- `curl -v` 请求公网 HTTPS 健康接口并输出连接和响应头，便于核对证书和 HTTP `200`。

## 3. 备份数据库和图片

备份时暂停 API，避免数据库记录和图片卷对应到不同时间点。站点的动态请求会暂时失败。先确认运行了要备份的 Compose 项目，待两个导出完成后恢复 API 服务。以下命令用一个新目录存放同一批次的 SQL 和图片归档。

```sh
umask 077
BACKUP_DIR="backups/$(date +%Y%m%d-%H%M%S)"
mkdir -p "$BACKUP_DIR"
docker compose stop api
docker compose exec -T db sh -c 'MYSQL_PWD="$MYSQL_PASSWORD" mysqldump --user="$MYSQL_USER" --single-transaction --no-tablespaces --set-gtid-purged=OFF "$MYSQL_DATABASE"' > "$BACKUP_DIR/database.sql"
docker compose run --rm --no-deps -T --entrypoint tar api -C /data/uploads -czf - . > "$BACKUP_DIR/uploads.tar.gz"
test -s "$BACKUP_DIR/database.sql"
tar -tzf "$BACKUP_DIR/uploads.tar.gz"
docker compose up -d --no-build --wait api
```

- `umask 077` 让当前终端后续新建的文件和目录默认禁止组用户及其他用户访问。`BACKUP_DIR=` 保存目录名，`$(...)` 取括号内命令的输出。`date` 输出日期时间，`+` 开始指定格式，`%Y%m%d-%H%M%S` 依次是年、月、日、时、分、秒。`$BACKUP_DIR` 取出变量值，双引号让它作为一个完整路径。`mkdir -p` 建立目录及缺失的父目录。
- `stop api` 停止 API 容器，数据库和卷继续保留。
- `exec` 在已运行的容器里执行命令。`-T` 关闭终端模拟，`db` 是容器所属服务。`sh -c` 让容器内的 shell 执行接下来的字符串，外侧单引号使 `$MYSQL_PASSWORD` 等变量在容器内展开。`MYSQL_PWD=` 把已有的数据库密码传给这一条导出命令，避免把密码填写在命令参数和终端历史里。
- `mysqldump` 导出 SQL。`--user` 指定数据库账号，`--single-transaction` 为 InnoDB 表使用同一事务快照，`--no-tablespaces` 跳过表空间信息，`--set-gtid-purged=OFF` 跳过全局 GTID 设置，最后的 `"$MYSQL_DATABASE"` 选定博客数据库。`>` 让宿主机把标准输出写入指定文件，会覆盖同名文件。 [MySQL 导出文档](https://dev.mysql.com/doc/refman/8.4/en/mysqldump.html)
- `run` 从 `api` 服务启动挂载同一图片卷的临时容器。`--rm` 在任务结束后移除它，`--no-deps` 避免启动依赖，`-T` 关闭终端模拟以传输二进制数据，`--entrypoint tar` 用归档程序代替博客进程。在 `tar` 参数中，`-C` 切换到 `/data/uploads`，`-czf` 分别表示创建归档、gzip 压缩、指定输出目标，`-` 表示输出到标准输出，`.` 表示打包当前目录内容。`>` 将归档写入宿主机文件。
- `test -s` 检查 SQL 文件存在且有内容。`tar -tzf` 分别表示列出成员、按 gzip 格式读取、打开后面的归档文件。先检查两个导出命令都成功，再保存两份文件到受限的备份位置。
- `up -d --no-build --wait api` 用已有镜像在后台恢复 `api` 服务，并等健康检查通过。即使某项导出失败，也可以用这个命令结束维护窗口。

## 4. 恢复数据库和图片

在同一台机器演练时，使用一个全新的 Compose 项目名（下面用 `daosanlin-restore`），让 Compose 创建独立的空卷。把 `BACKUP_DIR` 改为要恢复的实际目录，使用与备份匹配的 SQL 和图片归档。恢复项目使用当前目录的 `.env`，MySQL 会根据其中的库名和账号建立空库。

在 2 GiB ECS 上恢复时，先进入维护窗口并执行 `docker compose stop api db`。`stop` 停止指定的 `api` 和 `db`，保留原有卷，并为恢复项目留出内存。

```sh
BACKUP_DIR="backups/20261204-230000"
docker compose -p daosanlin-restore up -d --no-build --wait db
docker compose -p daosanlin-restore exec -T db sh -c 'MYSQL_PWD="$MYSQL_PASSWORD" mysql --user="$MYSQL_USER" "$MYSQL_DATABASE"' < "$BACKUP_DIR/database.sql"
docker compose -p daosanlin-restore run --rm --no-deps -T --entrypoint tar api -C /data/uploads -xzf - < "$BACKUP_DIR/uploads.tar.gz"
docker compose -p daosanlin-restore up -d --no-build --wait api
```

- `BACKUP_DIR=` 指定本次恢复的目录。`docker compose -p daosanlin-restore` 中的 `-p` 为后续子命令指定独立的项目名，卷和容器名会相应加上项目前缀。
- `up -d --no-build --wait db` 先在后台启动数据库，等待初始化和健康检查完成。`--no-build` 使用本机已有镜像。
- `exec -T db sh -c '…'` 在数据库容器内使用 shell 执行导入，`-T` 关闭终端模拟，单引号使变量在容器内展开。`MYSQL_PWD=` 把数据库密码传给 `mysql` 客户端，`--user` 选择应用账号，最后一个参数选择数据库。`<` 用宿主机 SQL 文件作为命令的标准输入。
- `run --rm --no-deps -T --entrypoint tar api` 运行带图片卷的临时容器，退出时移除容器，同时跳过依赖服务和终端模拟。`tar -C /data/uploads` 在图片目录里执行，`-xzf` 分别表示解包、gzip 解压、指定输入，`-` 表示从标准输入读归档。`<` 将宿主机的图片归档送进去。
- `up -d --no-build --wait api` 在后台启动恢复项目的 API，使用已有镜像并等待健康检查。

确认导入成功后，在维护窗口切换 Web 入口。两个项目共用宿主机 `18080`，先拆下原项目的容器，再启动恢复项目的完整服务。通过站点检查文章和其中的图片是否都能读取，并验证登录。后续管理恢复后的项目时，继续使用相同项目名。

```sh
docker compose down
docker compose -p daosanlin-restore up -d --no-build --wait
```

- `down` 移除原项目的容器和网络，保留它的数据库卷和图片卷。
- `-p daosanlin-restore` 选择恢复项目，`up` 启动全部服务，`-d` 在后台运行，`--no-build` 使用已有镜像，`--wait` 等待健康检查。
- 若要切回原项目，先以 `-p daosanlin-restore` 执行 `down` 释放入口，然后用原项目的 `docker compose up -d --no-build --wait` 启动服务并挂载原有数据卷。
