# 雾港密令

《雾港密令》是一款 5–10 人的原创网页阵营推理游戏。房主发送邀请，玩家在各自的浏览器查看私密身份、参加组队表决并执行任务。

## 开一局

1. 输入昵称，创建房间，将邀请链接或房间码发给朋友。
2. 凑齐 5–10 人后由房主开局。每轮船长从全员中挑选队伍并选择航线。
3. 全员表决通过后，只有获选队员提交秘密任务票。直航遇到一次干扰即失败。护航需要多一名队员，获批时花费一个共享信标，可抵消一次干扰。
4. 同一任务连续三次否决视为失败。守航方先完成三次任务则获胜，潜伏方先造成三次失败则获胜。结算后公开身份和对局记录。

同桌游玩或使用语音通话讨论提案。刷新页面后可恢复当前标签页的席位。请保留正在游戏的标签页，邀请链接仅用于加入房间。房主可以中止卡住的对局，返回大厅后移除弃用的席位。

## 本地运行与检查

需要 Go 1.25 或更新版本。项目仅使用标准库，HTML、CSS 和 JavaScript 随二进制打包。

```sh
CGO_ENABLED=0 go run . -addr 127.0.0.1:8080
CGO_ENABLED=0 go test -timeout 60s ./...
CGO_ENABLED=0 go vet ./...
```

浏览器打开 `http://127.0.0.1:8080/`，健康检查路径为 `/healthz`。

## Ubuntu 部署

```sh
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o /tmp/fog-harbor .
sudo install -d -m 0755 /opt/fog-harbor
sudo install -m 0755 /tmp/fog-harbor /opt/fog-harbor/fog-harbor
sudo install -m 0644 deploy/fog-harbor.service /etc/systemd/system/fog-harbor.service
sudo systemctl daemon-reload
sudo systemctl enable --now fog-harbor
curl -fsS http://127.0.0.1:8080/healthz
```

反向代理与服务在同一主机时，默认只监听回环地址。当前服务器使用容器内 Caddy，可在 `/etc/default/fog-harbor` 写入 `FOG_HARBOR_ADDR=172.19.0.1:8080`，重启游戏服务，将 `deploy/fog-harbor.caddy` 的路由加入现有 HTTPS 站点块，再验证和热加载 Caddy。数学站点切换版本时，将游戏路由保留到新配置中。游戏入口与健康检查分别是 `/fog-harbor/` 和 `/fog-harbor/healthz`。

房间保存在单实例内存中，最多 256 个。无人访问的大厅在 30 分钟后过期，其余阶段在 12 小时后过期。服务重启会清除现有对局。规则和接口见 [设计与实施](docs/设计与实施.md)。
