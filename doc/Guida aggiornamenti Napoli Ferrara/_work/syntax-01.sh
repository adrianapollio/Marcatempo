umask 077
MT_CHANGE=$(mktemp -d "/root/aggiornamento-${MT_SITE}-XXXXXX") || exit 1
MT_ID=$(basename "$MT_CHANGE")
printf '%s\n' "$MT_CHANGE"
MT_START_UTC=$(date -u '+%Y-%m-%dT%H:%M:%SZ')
docker inspect marcatempo_app marcatempo_proxy > "$MT_CHANGE/container-prima.json" || exit 1
mt_dc config > "$MT_CHANGE/compose-risolto-prima.yml" || exit 1
cp -p "$MT_COMPOSE" "$MT_CHANGE/$MT_BASE" || exit 1
cp -p "$MT_ENV" "$MT_CHANGE/env-prima" || exit 1
if [ -n "$MT_ACTIVE_OVERRIDE" ]; then
  cp -p "$MT_ACTIVE_OVERRIDE" "$MT_CHANGE/compose.attivo-prima.yml" || exit 1
fi
for MT_FILE in nginx.conf nginx.host.conf; do
  if [ -f "$MT_ROOT/$MT_FILE" ]; then
    cp -p "$MT_ROOT/$MT_FILE" "$MT_CHANGE/$MT_FILE" || exit 1
  fi
done
MT_OLD_APP=$(docker inspect -f '{{.Image}}' marcatempo_app) || exit 1
MT_OLD_PROXY=$(docker inspect -f '{{.Image}}' marcatempo_proxy) || exit 1
MT_ROLLBACK_APP="local/marcatempo:rollback-$MT_ID"
MT_ROLLBACK_PROXY="local/marcatempo-nginx:rollback-$MT_ID"
docker image tag "$MT_OLD_APP" "$MT_ROLLBACK_APP" || exit 1
docker image tag "$MT_OLD_PROXY" "$MT_ROLLBACK_PROXY" || exit 1
docker image save -o "$MT_CHANGE/immagini-prima.tar" \
  "$MT_ROLLBACK_APP" "$MT_ROLLBACK_PROXY" || exit 1
sha256sum "$MT_CHANGE/immagini-prima.tar" > "$MT_CHANGE/immagini-prima.sha256" || exit 1
cat > "$MT_CHANGE/compose.rollback.yml" <<EOF
services:
  marcatempo:
    image: '$MT_ROLLBACK_APP'
  nginx:
    image: '$MT_ROLLBACK_PROXY'
EOF
printf '%s\n' "sede=$MT_SITE" "root=$MT_ROOT" "project=$MT_PROJECT" \
  "compose=$MT_COMPOSE" "env=$MT_ENV" "data=$MT_DATA" \
  "override_precedente=$MT_ACTIVE_OVERRIDE" \
  "old_app=$MT_OLD_APP" "old_proxy=$MT_OLD_PROXY" \
  "inizio_utc=$MT_START_UTC" > "$MT_CHANGE/registro.txt" || exit 1
