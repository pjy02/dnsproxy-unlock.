#!/usr/bin/env bash
set -Eeuo pipefail

REPO="pjy02/dnsproxy-unlock"
INSTALL_PATH="/usr/local/bin/dnsproxy-unlock"
ALIAS_PATH="/usr/local/bin/dns"
LEGACY_PATH="/usr/local/libexec/dnsproxy-unlock/legacy.sh"
VERSION=""
NO_SETUP="false"
CHANNEL="stable"

usage() {
  cat <<'EOF'
dnsproxy-unlock 一键安装器

用法:
  install.sh [--version v2.0.0] [--channel stable|prerelease] [--no-setup]
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --version)
      VERSION="${2:-}"
      shift 2
      ;;
    --channel)
      CHANNEL="${2:-stable}"
      shift 2
      ;;
    --no-setup)
      NO_SETUP="true"
      shift
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "未知参数：$1" >&2
      usage >&2
      exit 2
      ;;
  esac
done

if [[ "${EUID}" -ne 0 ]]; then
  echo "请使用 root 权限运行：curl ... | sudo bash" >&2
  exit 1
fi

if [[ "$(uname -s)" != "Linux" ]]; then
  echo "当前只支持 Linux。" >&2
  exit 1
fi

if ! command -v systemctl >/dev/null 2>&1 || [[ ! -d /run/systemd/system ]]; then
  echo "未检测到正在运行的 systemd。" >&2
  exit 1
fi

if ! command -v curl >/dev/null 2>&1 && ! command -v wget >/dev/null 2>&1; then
  echo "缺少下载工具，请先安装 curl 或 wget。" >&2
  exit 1
fi

if ! command -v tar >/dev/null 2>&1; then
  echo "缺少 tar，请先安装。" >&2
  exit 1
fi

if ! command -v sha256sum >/dev/null 2>&1 && ! command -v shasum >/dev/null 2>&1; then
  echo "缺少 SHA256 校验工具（sha256sum 或 shasum）。" >&2
  exit 1
fi

case "$(uname -m)" in
  x86_64|amd64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  i386|i686) ARCH="386" ;;
  armv7l|armv7) ARCH="armv7" ;;
  armv6l|armv6) ARCH="armv6" ;;
  *)
    echo "不支持的架构：$(uname -m)" >&2
    exit 1
    ;;
esac

api_get() {
  if command -v curl >/dev/null 2>&1; then
    curl -fsSL --retry 3 --connect-timeout 10 \
      -H "Accept: application/vnd.github+json" \
      -H "X-GitHub-Api-Version: 2022-11-28" \
      "$1"
  else
    wget -qO- --tries=3 --timeout=15 \
      --header="Accept: application/vnd.github+json" \
      --header="X-GitHub-Api-Version: 2022-11-28" \
      "$1"
  fi
}

download() {
  local url="$1"
  local output="$2"
  if command -v curl >/dev/null 2>&1; then
    curl -fL --retry 3 --connect-timeout 15 -o "$output" "$url"
  else
    wget -q --show-progress --tries=3 --timeout=20 -O "$output" "$url"
  fi
}

extract_tag() {
  local payload="$1"
  if [[ "$payload" != *'"tag_name"'* ]]; then
    return 1
  fi
  payload="${payload#*\"tag_name\"}"
  payload="${payload#*:}"
  payload="${payload#*\"}"
  printf '%s\n' "${payload%%\"*}"
}

if [[ -z "$VERSION" ]]; then
  if [[ "$CHANNEL" != "stable" && "$CHANNEL" != "prerelease" ]]; then
    echo "不支持的发布通道：$CHANNEL（仅支持 stable 或 prerelease）" >&2
    exit 2
  fi
  if [[ "$CHANNEL" == "prerelease" ]]; then
    RELEASE_JSON="$(api_get "https://api.github.com/repos/${REPO}/releases")"
  else
    RELEASE_JSON="$(api_get "https://api.github.com/repos/${REPO}/releases/latest")"
  fi
  VERSION="$(extract_tag "$RELEASE_JSON")"
fi

if [[ ! "$VERSION" =~ ^v?[0-9]+\.[0-9]+\.[0-9]+([.-][0-9A-Za-z.-]+)?$ ]]; then
  echo "无法确定合法版本：$VERSION" >&2
  exit 1
fi

TAG="$VERSION"
[[ "$TAG" == v* ]] || TAG="v${TAG}"
PLAIN_VERSION="${TAG#v}"
ASSET="dnsproxy-unlock_${PLAIN_VERSION}_linux_${ARCH}.tar.gz"
BASE_URL="https://github.com/${REPO}/releases/download/${TAG}"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

echo "[1/5] 下载 dnsproxy-unlock ${TAG} (${ARCH})"
download "${BASE_URL}/${ASSET}" "${TMP_DIR}/${ASSET}"
download "${BASE_URL}/checksums.txt" "${TMP_DIR}/checksums.txt"

echo "[2/5] 验证 SHA256"
EXPECTED="$(awk -v file="$ASSET" '$2 == file { print $1; exit }' "${TMP_DIR}/checksums.txt")"
if [[ ! "$EXPECTED" =~ ^[0-9a-fA-F]{64}$ ]]; then
  echo "checksums.txt 中没有找到 ${ASSET}" >&2
  exit 1
fi
if command -v sha256sum >/dev/null 2>&1; then
  ACTUAL="$(sha256sum "${TMP_DIR}/${ASSET}" | awk '{print $1}')"
else
  ACTUAL="$(shasum -a 256 "${TMP_DIR}/${ASSET}" | awk '{print $1}')"
fi
if [[ "${ACTUAL,,}" != "${EXPECTED,,}" ]]; then
  echo "SHA256 校验失败。" >&2
  exit 1
fi

echo "[3/5] 解压并原子安装"
tar -xzf "${TMP_DIR}/${ASSET}" -C "$TMP_DIR"
if [[ ! -x "${TMP_DIR}/dnsproxy-unlock" ]]; then
  echo "发布包中缺少 dnsproxy-unlock。" >&2
  exit 1
fi
install -d -m 0755 "$(dirname "$INSTALL_PATH")" "$(dirname "$LEGACY_PATH")"
HAD_PREVIOUS="false"
if [[ -f "$INSTALL_PATH" ]]; then
  HAD_PREVIOUS="true"
  cp -a "$INSTALL_PATH" "${INSTALL_PATH}.previous"
fi
install -m 0755 "${TMP_DIR}/dnsproxy-unlock" "${INSTALL_PATH}.new"
mv -f "${INSTALL_PATH}.new" "$INSTALL_PATH"
if [[ -f "${TMP_DIR}/dnsproxy-unlock.sh" ]]; then
  install -m 0755 "${TMP_DIR}/dnsproxy-unlock.sh" "$LEGACY_PATH"
fi

echo "[4/5] 初始化配置并迁移旧版数据"
if ! "$INSTALL_PATH" migrate; then
  echo "配置迁移失败，正在恢复安装前版本。" >&2
  if [[ "$HAD_PREVIOUS" == "true" ]]; then
    mv -f "${INSTALL_PATH}.previous" "$INSTALL_PATH"
  else
    rm -f "$INSTALL_PATH"
  fi
  exit 1
fi

DNS_ALIAS_READY="false"
if [[ -e "$ALIAS_PATH" && ! -L "$ALIAS_PATH" ]]; then
  echo "警告：${ALIAS_PATH} 已存在且不是符号链接，没有覆盖；请继续使用 dnsproxy-unlock。" >&2
elif [[ -L "$ALIAS_PATH" && "$(readlink "$ALIAS_PATH")" != "$INSTALL_PATH" ]]; then
  echo "警告：${ALIAS_PATH} 已指向其他程序，没有覆盖；请继续使用 dnsproxy-unlock。" >&2
else
  ln -sfn "$INSTALL_PATH" "$ALIAS_PATH"
  DNS_ALIAS_READY="true"
fi

echo "[5/5] 安装完成"
"$INSTALL_PATH" version
if [[ "$DNS_ALIAS_READY" == "true" ]]; then
  echo "快捷命令已安装：sudo dns"
fi
if [[ "$NO_SETUP" == "true" ]]; then
  if [[ "$DNS_ALIAS_READY" == "true" ]]; then
    echo "运行 sudo dns 打开管理菜单（也可使用 sudo dnsproxy-unlock）。"
  else
    echo "运行 sudo dnsproxy-unlock 打开管理菜单。"
  fi
  exit 0
fi

if [[ -t 0 ]]; then
  exec "$INSTALL_PATH"
fi
if [[ -r /dev/tty && -w /dev/tty ]]; then
  exec "$INSTALL_PATH" </dev/tty
fi

echo "未检测到交互式终端，已跳过菜单启动。稍后运行 sudo dns 即可进入。"
