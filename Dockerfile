# 不写 # syntax= 指令：那会让每次构建都去 Docker Hub 拉前端镜像（国内网络常失败），
# 而这里用到的多阶段、ARG、--platform=$BUILDPLATFORM 都是 BuildKit 内置前端就支持的。

# Web GUI 的 dist-fnos 已经在仓库里、由 go:embed 打进二进制，所以构建阶段不需要 node/pnpm。
#
# 构建阶段固定跑在 BUILDPLATFORM（构建机的原生架构）上，靠 Go 交叉编译产出
# TARGETARCH 的二进制——比在模拟器里跑整个构建快一个数量级。
FROM --platform=$BUILDPLATFORM golang:1.26-bookworm AS build

ARG TARGETARCH
WORKDIR /src
RUN apt-get update && apt-get install -y --no-install-recommends python3 patch libdigest-sha-perl && rm -rf /var/lib/apt/lists/*
COPY scripts/build-opensurge-mihomo.sh scripts/mihomo-build-cache.py ./scripts/
COPY patches/mihomo ./patches/mihomo
RUN OPENSURGE_MIHOMO_OS=linux OPENSURGE_MIHOMO_ARCH="$TARGETARCH" OPENSURGE_MIHOMO_OUTPUT=/out/mihomo bash scripts/build-opensurge-mihomo.sh
COPY go.mod go.sum ./
RUN go mod download


COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH="$TARGETARCH" go build -trimpath -ldflags="-s -w" -o /out/opensurge-control ./cmd/opensurge-control \
	&& CGO_ENABLED=0 GOOS=linux GOARCH="$TARGETARCH" go build -trimpath -ldflags="-s -w" -o /out/omg ./cmd/omg

FROM debian:12-slim

# nftables  → internal/pf 的 nft 命令
# iptables  → mihomo auto-redirect 在 DISABLE_NFTABLES=true 时走 iptables-legacy
#             （kernel 6.12+ nft 会 EEXIST；见 MetaCubeX/mihomo#3001）
# iproute2  → internal/macosnetwork 的 ip neigh / ip route / ip addr
# iputils-ping → PingRouter
# procps    → internal/sysctl 调的 sysctl 命令
# dnsmasq-base → 只要二进制，不要 Debian 那套自启服务（旁路由模式下只做 DNS 转发）
RUN apt-get update \
	&& apt-get install -y --no-install-recommends \
		nftables \
		iptables \
		iproute2 \
		iputils-ping \
		procps \
		dnsmasq-base \
		ca-certificates \
	&& rm -rf /var/lib/apt/lists/*

COPY --from=build /out/opensurge-control /out/omg /out/mihomo /usr/local/bin/
COPY docker/entrypoint.sh /usr/local/bin/entrypoint.sh
COPY examples/config.fnos.example.yaml /usr/share/opensurge/config.fnos.example.yaml

ENV OPENSURGE_AD_DIR=/var/lib/opensurge/store
EXPOSE 61767

ENTRYPOINT ["/usr/local/bin/entrypoint.sh"]
