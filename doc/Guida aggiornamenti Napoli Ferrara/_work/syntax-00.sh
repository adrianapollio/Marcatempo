MT_SITE=DA_CONFERMARE
case "$MT_SITE" in
  napoli) MT_ROOT=/root/marcatempo; MT_BASE=docker-compose.yml ;;
  ferrara) MT_ROOT=/root/Marcatempo; MT_BASE=docker-compose.host.yml ;;
  *) echo 'Selezionare esplicitamente napoli oppure ferrara'; exit 1 ;;
esac
MT_COMPOSE="$MT_ROOT/$MT_BASE"
MT_ENV="$MT_ROOT/.env"
MT_ACTIVE_OVERRIDE=''
# Compilare con l override immagini gia attivo, se presente nel registro.
# La stringa vuota e valida soltanto se il file base governa gia il rilascio.
cd "$MT_ROOT" || exit 1
test -r "$MT_COMPOSE" && test -r "$MT_ENV" || exit 1
hostname
pwd
docker context show
docker info --format 'Docker host={{.Name}}'
docker version
MT_PROJECT=$(docker inspect -f '{{index .Config.Labels "com.docker.compose.project"}}' marcatempo_app) || exit 1
MT_PROXY_PROJECT=$(docker inspect -f '{{index .Config.Labels "com.docker.compose.project"}}' marcatempo_proxy) || exit 1
test -n "$MT_PROJECT" && test "$MT_PROJECT" != '<no value>' || exit 1
test "$MT_PROJECT" = "$MT_PROXY_PROJECT" || exit 1
if docker compose version >/dev/null 2>&1; then
  MT_CLI=plugin
elif docker-compose version >/dev/null 2>&1; then
  MT_CLI=standalone
else
  echo 'Compose non disponibile'; exit 1
fi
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
mt_dc version
mt_dc config -q || exit 1
mt_dc config --services || exit 1
mt_dc config --images || exit 1
mt_dc up --help | grep -q -- '--pull' || exit 1
docker inspect --format '{{.Name}} rete={{.HostConfig.NetworkMode}} {{range .Mounts}}{{.Type}}:{{.Source}} -> {{.Destination}}; {{end}}' marcatempo_app marcatempo_proxy
MT_DATA_TYPE=$(docker inspect --format '{{range .Mounts}}{{if eq .Destination "/app/data"}}{{.Type}}{{end}}{{end}}' marcatempo_app) || exit 1
MT_DATA=$(docker inspect --format '{{range .Mounts}}{{if eq .Destination "/app/data"}}{{.Source}}{{end}}{{end}}' marcatempo_app) || exit 1
test "$MT_DATA_TYPE" = bind && test -n "$MT_DATA" || exit 1
test -s "$MT_DATA/attendance.db" || exit 1
df -h "$MT_ROOT" /root
