docker inspect --format '{{.Name}} {{.State.Running}}' \
  marcatempo_app marcatempo_proxy > "$MT_CHANGE/stato-prima-stop.txt" || exit 1
docker stop --time 60 marcatempo_proxy marcatempo_app || exit 1
test "$(docker inspect -f '{{.State.Running}}' marcatempo_app)" = false || exit 1
test "$(docker inspect -f '{{.State.Running}}' marcatempo_proxy)" = false || exit 1
test ! -e "$MT_CHANGE/dati" || exit 1
cp -a "$MT_DATA" "$MT_CHANGE/dati" || exit 1
test -s "$MT_CHANGE/dati/attendance.db" || exit 1
docker cp -a marcatempo_proxy:/etc/nginx/certs \
  "$MT_CHANGE/certificati" || exit 1
docker cp -a marcatempo_proxy:/etc/nginx/nginx.conf \
  "$MT_CHANGE/nginx-effettivo-prima.conf" || exit 1
tar -czf "$MT_CHANGE/dati-prima.tar.gz" -C "$MT_CHANGE" dati || exit 1
tar -tzf "$MT_CHANGE/dati-prima.tar.gz" >/dev/null || exit 1
sha256sum "$MT_CHANGE/dati-prima.tar.gz" > "$MT_CHANGE/dati-prima.sha256" || exit 1
sha256sum -c "$MT_CHANGE/dati-prima.sha256" || exit 1
