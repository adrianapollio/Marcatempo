docker stop --time 60 marcatempo_proxy marcatempo_app || exit 1
sha256sum -c "$MT_CHANGE/immagini-prima.sha256" || exit 1
docker image load -i "$MT_CHANGE/immagini-prima.tar" || exit 1
cp -p "$MT_CHANGE/$MT_BASE" "$MT_COMPOSE" || exit 1
cp -p "$MT_CHANGE/env-prima" "$MT_ENV" || exit 1
for MT_FILE in nginx.conf nginx.host.conf; do
  if [ -f "$MT_CHANGE/$MT_FILE" ]; then
    cp -p "$MT_CHANGE/$MT_FILE" "$MT_ROOT/$MT_FILE" || exit 1
  fi
done
mt_dc -f "$MT_CHANGE/compose.rollback.yml" config -q || exit 1
