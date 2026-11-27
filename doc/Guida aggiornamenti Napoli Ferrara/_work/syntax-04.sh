mt_dc -f "$MT_CHANGE/compose.release.yml" up -d \
  --no-build --pull never --force-recreate marcatempo nginx || exit 1
mt_dc -f "$MT_CHANGE/compose.release.yml" ps || exit 1
docker inspect --format '{{.Name}} image={{.Image}} stato={{.State.Status}} restart={{.RestartCount}} rete={{.HostConfig.NetworkMode}}' \
  marcatempo_app marcatempo_proxy || exit 1
docker exec marcatempo_proxy nginx -t || exit 1
docker exec marcatempo_proxy nginx -v || exit 1
docker logs --since "$MT_START_UTC" --tail 150 marcatempo_app
docker logs --since "$MT_START_UTC" --tail 100 marcatempo_proxy
