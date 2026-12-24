# V2bX (Xboard Dual-Core Fork)

A V2board / Xboard node server based on dual cores (`sing-box` + `xray-core`), forked from V2bX.  
一个基于 `sing-box` 与 `xray-core` 双内核的 Xboard 节点服务端，支持 VMess / VLESS (REALITY / XHTTP) / Trojan / Shadowsocks (2022) / TUIC / AnyTLS / Hysteria1 & 2 等协议（已移除独立 `hysteria2` 内核，统一由 `sing` 内核承载）。

## 特点

* 永久开源且免费，专注兼容 **Xboard**。
* 双内核架构：
  * **`xray`**（上游 `xtls/xray-core v1.260327.0` / `26.3.27`）：适合 VLESS + REALITY / XHTTP / VMess / Trojan / SS2022。
  * **`sing`**（含 `sing-anytls v0.0.13`）：适合 AnyTLS / Hysteria2 / TUIC 以及现代 `sing-box` 分流。
* 支持单实例对接多节点，无需重复启动。
* 支持自动申请 / 自动续签 ACME TLS 证书。
* 支持在线人数统计、审计规则、自定义 DNS、在线 IP 数限制、用户/节点限速（含 UDP）。
* 修改 `config.json` 或 `sing_origin.json` 自动热重载（解析失败自动保留原配置）。

## 软件安装

> 注意：一键安装脚本与 Docker 镜像均拉取自本仓库的 GitHub Releases / GHCR，首次部署前请先在本仓库发布一个 Release（如 `v0.4.0`）。

### 一键安装（Linux amd64 / arm64）

```bash
wget -N https://raw.githubusercontent.com/misakaok/V2bX/dev_new/script/install.sh && bash install.sh
```

指定版本安装：

```bash
wget -N https://raw.githubusercontent.com/misakaok/V2bX/dev_new/script/install.sh && bash install.sh v0.4.0
```

### Docker Compose 部署

```yaml
services:
  v2bx:
    image: ghcr.io/misakaok/v2bx:latest
    container_name: v2bx
    restart: always
    network_mode: host
    volumes:
      - /etc/V2bX:/etc/V2bX
```

## 手动构建

```bash
# 通过 -tags 选项指定要编译的内核，可选 sing、xray
go build -v -o build_assets/V2bX -tags "sing xray with_quic with_grpc with_utls with_wireguard with_acme with_gvisor" -trimpath -ldflags "-X 'github.com/InazumaV/V2bX/cmd.version=$version' -s -w -buildid="
```

## 分流说明

* **`xray` 内核**：在 `/etc/V2bX/route.json` 与 `/etc/V2bX/custom_outbound.json` 中配置分流和出站。
* **`sing` 内核（如 AnyTLS / Hysteria2 / TUIC）**：在 `/etc/V2bX/sing_origin.json` 中按 `sing-box` 1.13+ 语法配置 `outbounds` 与 `route`（支持保存后自动热重载，参考 `example/sing_origin.json`）。

## Thanks

* [Project X](https://github.com/XTLS/)
* [sing-box](https://github.com/SagerNet/sing-box)
* [anytls](https://github.com/anytls/sing-anytls)
* [wyx2685/V2bX](https://github.com/wyx2685/V2bX)
* [InazumaV/V2bX](https://github.com/InazumaV/V2bX)
* [XrayR](https://github.com/XrayR/XrayR)
