#!/bin/sh
set -eu

printf '\nHost\n'
hostname
if [ -r /etc/os-release ]; then cat /etc/os-release; fi
if [ -r /etc/alpine-release ]; then printf 'Alpine: '; cat /etc/alpine-release; fi
printf 'Architecture: '; uname -m
printf 'Kernel: '; uname -r
printf '\nDisk space\n'
df -h /

if command -v apk >/dev/null 2>&1; then
    printf '\nHost packages\n'
    apk info -v docker containerd runc linux-lts linux-virt 2>/dev/null || true
fi

printf '\nDocker versions\n'
docker version --format 'Client={{.Client.Version}} Server={{.Server.Version}}'
printf '\nAll containers\n'
docker ps -a --format 'table {{.Names}}\t{{.Image}}\t{{.Status}}'

for name in marcatempo_app marcatempo_proxy; do
    printf '\n%s\n' "$name"
    if ! docker inspect "$name" >/dev/null 2>&1; then
        printf 'Container not found\n'
        continue
    fi
    docker inspect --format 'id={{.Id}} image={{.Image}} ref={{.Config.Image}} state={{.State.Status}} network={{.HostConfig.NetworkMode}}' "$name"
    printf 'Persistent mounts (type | host source | container destination)\n'
    docker inspect --format '{{range .Mounts}}{{printf "%s | %s | %s\n" .Type .Source .Destination}}{{end}}' "$name"
done

if [ "$(docker inspect --format '{{.State.Running}}' marcatempo_proxy 2>/dev/null || true)" = true ]; then
    printf '\nNGINX version\n'
    docker exec marcatempo_proxy nginx -v
fi

printf '\nNo services were stopped or changed.\n'
printf 'Before upgrading: record console access and the external backup destination.\n'
