# Bark

<img src="https://wx3.sinaimg.cn/mw690/0060lm7Tly1g0nfnjjxbbj30sg0sg757.jpg" width=200px height=200px />

[Bark](https://github.com/Finb/Bark) is an iOS App which allows you to push customed notifications to your iPhone.

## MiPush 版说明

本分支服务端底层推送通道已从 APNS 改为 Xiaomi MiPush，但接口仍保留 Bark 风格的 `/register`、`/push`、`/mcp`。

注册时上传的 `device_token` 在本分支中表示 Xiaomi MiPush `registration_id`。

## Installation

### For Docker User

![Docker Automated build](https://img.shields.io/docker/automated/finab/bark-server.svg) ![Image Size](https://img.shields.io/docker/image-size/finab/bark-server?sort=date) ![License](https://img.shields.io/github/license/finb/bark-server)

The docker image is already available, you can use the following command to run the bark server:

``` sh
docker run -dt --name bark -p 8080:8080 -v `pwd`/bark-data:/data finab/bark-server
```

You can also use the GitHub Container Registry image:

``` sh
docker run -dt --name bark -p 8080:8080 -v `pwd`/bark-data:/data ghcr.io/finb/bark-server
```

If you use the docker-compose tool, you can copy docker-copose.yaml under this project to any directory and run it:

``` sh
mkdir bark-server && cd bark-server
curl -sL https://github.com/Finb/bark-server/raw/master/deploy/docker-compose.yaml > docker-compose.yaml
docker compose up -d
```

### For General User 

- 1、Download precompiled binaries from the [releases](https://github.com/Finb/bark-server/releases) page
- 2、Add executable permissions to the bark-server binary: `chmod +x bark-server`
- 3、Start bark-server: `./bark-server --addr 0.0.0.0:8080 --data ./bark-data`
- 4、Test the server: `curl localhost:8080/ping`

**Note: Bark-server uses the `/data` directory to store data by default. Make sure that bark-server has permission to write to the `/data` directory, otherwise use the `-d` option to change the directory.**

### For Developer

Developers can compile this project by themselves, and the dependencies required for compilation:

- Golang 1.18+
- Go Mod Enabled(env `GO111MODULE=on`)
- Go Mod Proxy Enabled(env `GOPROXY=https://goproxy.cn`)
- [go-task](https://taskfile.dev/installation/) Installed

Run the following command to compile this project:

```sh
# Cross compile all platforms
task

# Compile the specified platform (please refer to Taskfile.yaml)
task linux_amd64
task linux_amd64_v3
```

**Note: The linux amd64 v3 architecture was added in go 1.18, see [https://github.com/golang/go/wiki/MinimumRequirements#amd64](https://github.com/golang/go/wiki/MinimumRequirements#amd64)**

### Use MySQL instead of Bbolt

Just run the server with `-dsn=user:pass@tcp(mysql_host)/bark`, it will use MySQL instead of file database Bbolt

### MiPush 环境变量

运行本分支时需要：

- `BARK_SERVER_MIPUSH_APP_SECRET`
- `BARK_SERVER_MIPUSH_PACKAGE_NAME`

可选：

- `BARK_SERVER_MIPUSH_BASE_URL`，默认 `https://api.xmpush.xiaomi.com`

`BARK_SERVER_MAX_APNS_CLIENT_COUNT` 仍沿用，但在本分支中表示 MiPush HTTP client pool size。

MiPush HTTP 请求会同步携带 `regid` 和 `registration_id`，以兼容不同版本的服务端参数名。

启动示例：

```sh
./bark-server --addr 0.0.0.0:8080 --data ./bark-data --mipush-app-secret YOUR_APP_SECRET --mipush-package-name com.example.app
```

## Others

* [API_V2.md](docs/API_V2.md).
* [MCP.md](docs/MCP.md).

