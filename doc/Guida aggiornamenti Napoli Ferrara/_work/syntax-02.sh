MT_RELEASE_DIR=/root/DA_CONFERMARE
MT_ARCHIVE=DA_CONFERMARE-install.tar.gz
MT_APP_MEMBER=DA_CONFERMARE-app.tar
MT_PROXY_MEMBER=DA_CONFERMARE-proxy.tar
MT_NEW_APP=DA_CONFERMARE
MT_NEW_PROXY=DA_CONFERMARE
case "$MT_RELEASE_DIR:$MT_ARCHIVE:$MT_APP_MEMBER:$MT_PROXY_MEMBER:$MT_NEW_APP:$MT_NEW_PROXY" in
  *DA_CONFERMARE*) echo 'Compilare i parametri del rilascio'; exit 1 ;;
esac
(cd "$MT_RELEASE_DIR" && sha256sum -c SHA256SUMS) || exit 1
tar -tzf "$MT_RELEASE_DIR/$MT_ARCHIVE" || exit 1
tar -xOzf "$MT_RELEASE_DIR/$MT_ARCHIVE" "$MT_APP_MEMBER" \
  > "$MT_CHANGE/candidato-app.tar" || exit 1
tar -xOzf "$MT_RELEASE_DIR/$MT_ARCHIVE" "$MT_PROXY_MEMBER" \
  > "$MT_CHANGE/candidato-proxy.tar" || exit 1
docker image load -i "$MT_CHANGE/candidato-app.tar" || exit 1
docker image load -i "$MT_CHANGE/candidato-proxy.tar" || exit 1
docker image inspect "$MT_NEW_APP" "$MT_NEW_PROXY" \
  --format '{{.RepoTags}} {{.Id}} {{.Os}}/{{.Architecture}}' || exit 1
cat > "$MT_CHANGE/compose.release.yml" <<EOF
services:
  marcatempo:
    image: '$MT_NEW_APP'
  nginx:
    image: '$MT_NEW_PROXY'
EOF
mt_dc -f "$MT_CHANGE/compose.release.yml" config -q || exit 1
mt_dc -f "$MT_CHANGE/compose.release.yml" config --images || exit 1
mt_dc -f "$MT_CHANGE/compose.release.yml" config \
  > "$MT_CHANGE/compose-risolto-candidato.yml" || exit 1
