#!/bin/bash
set +x
set -euo pipefail
cd "$(dirname "$0")/.."

tools="${ANDROID_HOME:-$HOME/Library/Android/sdk}/build-tools/${BUILD_TOOLS_VERSION:-35.0.0}"
unsigned=android/app/build/outputs/apk/release/app-release-unsigned.apk
expected=9b5d98585d0b15448f0010c10f810a780997098f6d36e81c625f4354c045beb8

verify() {
    local report
    "$tools/zipalign" -c 4 "$1"
    report=$("$tools/apksigner" verify --print-certs "$1")
    if [[ $(printf '%s\n' "$report" | awk '/^Signer #[0-9]+ certificate SHA-256 digest:/ {print $NF}') != "$expected" ]]; then
        echo "签名证书与荣耀手机上的 NinjaTap 发布证书不一致。" >&2
        return 1
    fi
    echo "发布签名和对齐验证通过。"
}

if [[ $# == 2 && $1 == --verify ]]; then
    verify "$2"
    exit
elif [[ $# != 0 ]]; then
    echo "用法：$0 [--verify APK]" >&2
    exit 2
fi

[[ -f android/.signing-name ]] || { echo "缺少本机签名配置 android/.signing-name" >&2; exit 1; }
name=$(cat android/.signing-name)
[[ $name =~ ^[a-zA-Z0-9_.-]+$ ]] || exit 1
key="$HOME/.android/$name.jks"
[[ -f $unsigned ]] || { echo "缺少未签名的 Release APK，请先执行 assembleRelease。" >&2; exit 1; }
[[ -f $key ]] || { echo "未找到发布密钥库，请检查本机签名配置。" >&2; exit 1; }
mkdir -p build/artifacts
tmp=$(mktemp -d build/artifacts/.sign.XXXXXXXX)
trap 'rm -f "$tmp/release.apk" "$tmp/release.apk.idsig"; rmdir "$tmp"' EXIT
password() {
    local secret
    if ! secret=$(/usr/bin/security find-generic-password -s com.ninjatap.player.release -a "$name" -w 2>/dev/null); then
        read -r -s -p 'NinjaTap 发布签名口令：' secret </dev/tty
        echo >&2
    fi
    [[ -n $secret ]] || return 1
    printf '%s\n%s\n' "$secret" "$secret"
}
password | "$tools/apksigner" sign --ks "$key" --ks-pass stdin --key-pass stdin \
    --v4-signing-enabled false --out "$tmp/release.apk" "$unsigned"
verify "$tmp/release.apk"
out=build/artifacts/NinjaTap-arm64-release.apk
mv "$tmp/release.apk" "$out"
shasum -a 256 "$out"
