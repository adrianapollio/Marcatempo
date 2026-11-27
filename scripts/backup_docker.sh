#!/bin/sh
set -eu
umask 077

fail() { printf 'ERRORE: %s\n' "$*" >&2; exit 1; }
[ "$#" -ge 1 ] || fail 'Indicare una nuova directory assoluta per il backup.'
mt_output=$1
shift
[ "$#" -gt 0 ] || set -- marcatempo_app marcatempo_proxy
case "$mt_output" in /*) ;; *) fail 'La destinazione deve essere un percorso assoluto.' ;; esac
mt_parent=$(cd "$(dirname "$mt_output")" && pwd -P)
mt_basename=$(basename "$mt_output")
case "$mt_basename" in ''|.|..) fail 'Nome della directory di backup non valido.' ;; esac
mt_output=$mt_parent/$mt_basename
mt_archive=$mt_output.tar.gz
[ ! -e "$mt_output" ] && [ ! -e "$mt_archive" ] && [ ! -e "$mt_archive.sha256" ] || fail 'La destinazione esiste gia: sceglierne una nuova.'
mt_project=$(pwd -P)
case "$mt_output/" in "$mt_project/"*) fail 'La destinazione deve stare fuori dalla cartella del progetto.' ;; esac
mt_has_compose=false
for mt_file in docker-compose*.yml docker-compose*.yaml compose*.yml compose*.yaml; do
    if [ -f "$mt_file" ]; then mt_has_compose=true; fi
done
[ "$mt_has_compose" = true ] || fail 'Eseguire dalla cartella del progetto contenente i file Compose.'
[ "$(id -u)" -eq 0 ] || fail 'Eseguire come root per conservare proprietari e permessi.'

for mt_program in docker tar sha256sum sort readlink; do
    command -v "$mt_program" >/dev/null 2>&1 || fail "Comando mancante: $mt_program"
done
docker version --format '{{.Server.Version}}' >/dev/null

for mt_container in "$@"; do
    case "$mt_container" in -*|''|*[!A-Za-z0-9_.-]*) fail 'Nome container non valido.' ;; esac
    case "$mt_container" in [A-Za-z0-9]*) ;; *) fail 'Nome container non valido.' ;; esac
    docker inspect --format '{{.Id}}' "$mt_container" >/dev/null
    mt_sources=$(docker inspect --format '{{range .Mounts}}{{println .Source}}{{end}}' "$mt_container")
    printf '%s\n' "$mt_sources" | while IFS= read -r mt_source; do
        [ -n "$mt_source" ] || continue
        mt_source=$(readlink -f "$mt_source" 2>/dev/null || printf '%s' "$mt_source")
        [ "$mt_source" != / ] || fail 'Un container monta la radice host: richiede un backup dedicato.'
        case "$mt_output/" in "$mt_source/"*) fail 'Il backup deve stare fuori dai mount dei container.' ;; esac
    done
done

mkdir -m 700 "$mt_output"
: > "$mt_output/restart.list"
: > "$mt_output/containers.list"
: > "$mt_output/image-ids.list"
mt_lock_dir=/run/marcatempo-docker-backup.lock
mkdir "$mt_lock_dir" 2>/dev/null || fail 'Un altro backup risulta attivo. Verificare il lock in /run/marcatempo-docker-backup.lock.'

restore_running() {
    mt_restore_error=0
    while IFS= read -r mt_restart_id; do
        [ -n "$mt_restart_id" ] || continue
        if ! docker start "$mt_restart_id" >/dev/null; then
            printf 'Riavvio fallito: %s\n' "$mt_restart_id" >&2
            mt_restore_error=1
        fi
    done < "$mt_output/restart.list"
    if [ "$mt_restore_error" -eq 0 ]; then : > "$mt_output/restart.list"; fi
    return "$mt_restore_error"
}

cleanup() {
    mt_exit_code=$?
    trap - 0 1 2 15
    if ! restore_running; then mt_exit_code=1; fi
    rmdir "$mt_lock_dir" 2>/dev/null || true
    if [ "$mt_exit_code" -ne 0 ]; then
        printf 'Backup non completato. Conservati i file parziali in %s\n' "$mt_output" >&2
    fi
    exit "$mt_exit_code"
}
trap cleanup 0
trap 'exit 129' 1
trap 'exit 130' 2
trap 'exit 143' 15

mkdir "$mt_output/config"
for mt_file in docker-compose*.yml docker-compose*.yaml compose*.yml compose*.yaml .env .env.* nginx*.conf Dockerfile*; do
    [ -f "$mt_file" ] || continue
    cp -p "$mt_file" "$mt_output/config/"
done

for mt_container in "$@"; do
    mt_id=$(docker inspect --format '{{.Id}}' "$mt_container")
    mkdir "$mt_output/$mt_container"
    docker inspect "$mt_id" > "$mt_output/$mt_container/inspect.json"
    docker inspect --format '{{.Image}}' "$mt_id" >> "$mt_output/image-ids.list"
    printf '%s %s\n' "$mt_container" "$mt_id" >> "$mt_output/containers.list"
done

sort -u "$mt_output/image-ids.list" > "$mt_output/image-ids-unique.list"
set --
while IFS= read -r mt_image_id; do set -- "$@" "$mt_image_id"; done < "$mt_output/image-ids-unique.list"
printf 'Salvataggio delle immagini in esecuzione...\n'
docker image save --output "$mt_output/images.tar" "$@"

printf 'Fermo temporaneo dei container attivi per la copia coerente...\n'
while IFS=' ' read -r mt_container mt_id; do
    if [ "$(docker inspect --format '{{.State.Running}}' "$mt_id")" = true ]; then
        printf '%s\n' "$mt_id" >> "$mt_output/restart.list"
        docker stop --time 60 "$mt_id" >/dev/null
    fi
done < "$mt_output/containers.list"

printf 'Copia completa del progetto, con dati e configurazioni...\n'
tar -czf "$mt_output/project.tar.gz" --exclude './.gocache' --exclude './.gomodcache' --exclude './.gotmp' -C "$mt_project" .

while IFS=' ' read -r mt_container mt_id; do
    mt_container_dir=$mt_output/$mt_container
    printf 'Esportazione filesystem e mount: %s\n' "$mt_container"
    docker export --output "$mt_container_dir/rootfs.tar" "$mt_id"
    docker inspect --format '{{range .Mounts}}{{if or (eq .Type "bind") (eq .Type "volume")}}{{println .Destination}}{{end}}{{end}}' "$mt_id" > "$mt_container_dir/mounts.list"
    mt_index=0
    while IFS= read -r mt_destination; do
        [ -n "$mt_destination" ] || continue
        mt_index=$((mt_index + 1))
        mt_mount_dir=$mt_container_dir/mount-$mt_index
        mkdir "$mt_mount_dir"
        printf '%s\n' "$mt_destination" > "$mt_mount_dir/destination.txt"
        docker cp -a "$mt_id:$mt_destination" "$mt_mount_dir/payload"
    done < "$mt_container_dir/mounts.list"
    docker inspect --format '{{range .Mounts}}{{if eq .Type "volume"}}{{println .Name}}{{end}}{{end}}' "$mt_id" > "$mt_container_dir/volumes.list"
    mt_index=0
    while IFS= read -r mt_volume; do
        [ -n "$mt_volume" ] || continue
        mt_index=$((mt_index + 1))
        docker volume inspect "$mt_volume" > "$mt_container_dir/volume-$mt_index.json"
    done < "$mt_container_dir/volumes.list"
done < "$mt_output/containers.list"

printf 'Ripristino dei container precedentemente attivi...\n'
restore_running

cat > "$mt_output/README.txt" <<'EOF'
Backup applicativo: immagini Docker, rootfs, configurazioni e contenuto dei bind mount/volumi.
project.tar.gz conserva l'intero progetto inclusi runtime e file riservati; esclude soltanto cache Go rigenerabili.
inspect.json contiene configurazione e variabili d'ambiente riservate: non pubblicarlo.
Per ciascun mount, destination.txt indica il percorso nel container e payload ne conserva i dati.
images.tar si carica con docker image load. Gli ID sono in image-ids.list e inspect.json;
potrebbe essere necessario ripristinare i tag originali con docker image tag.
rootfs.tar e un export aggiuntivo del filesystem del container, senza i volumi.
Il ripristino richiede di ricreare mount, rete e container/Compose con la configurazione salvata.
Non e un backup completo del sistema operativo, dei log del daemon o di tutta la VM.
EOF

printf 'Creazione e verifica archivio...\n'
tar -czf "$mt_archive" -C "$mt_parent" "$mt_basename"
tar -tzf "$mt_archive" >/dev/null
(cd "$mt_parent" && sha256sum "$mt_basename.tar.gz" > "$mt_basename.tar.gz.sha256")
printf 'Backup completato:\n%s\n%s\n' "$mt_archive" "$mt_archive.sha256"
