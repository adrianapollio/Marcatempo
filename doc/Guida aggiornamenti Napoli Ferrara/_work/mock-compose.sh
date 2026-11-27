docker() { printf '<%s>\n' docker "$@"; }
docker-compose() { printf '<%s>\n' docker-compose "$@"; }
MT_ROOT='/root/Folder with spaces'
MT_PROJECT='progetto-esistente'
MT_COMPOSE='/root/Folder with spaces/docker-compose.yml'
MT_ENV='/root/Folder with spaces/.env'
MT_CLI='standalone'
MT_ACTIVE_OVERRIDE='C:/Users/brt/Documents/Ispezioni Siti Geo/Guida aggiornamenti Napoli Ferrara/_work/override-test.yml'
mt_dc() {
  if [ -n "$MT_ACTIVE_OVERRIDE" ]; then
    test -r "$MT_ACTIVE_OVERRIDE" || return 1
    set -- -f "$MT_ACTIVE_OVERRIDE" "$@"
  fi
  set -- --project-directory "$MT_ROOT" -p "$MT_PROJECT" \
    --env-file "$MT_ENV" -f "$MT_COMPOSE" "$@"
  if [ "$MT_CLI" = plugin ]; then
    docker compose "$@"
  else
    docker-compose "$@"
  fi
}
mt_dc -f '/root/change/compose.release.yml' config --images
