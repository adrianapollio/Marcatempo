# Strumenti operativi

Ogni file Go operativo è un comando autonomo. Eseguire `go run` e `go test`
indicando i file del singolo comando, perché la cartella contiene più `main`
e helper omonimi. Il modulo separato conserva le dipendenze degli strumenti,
incluso Excelize per il riallineamento da Excel.

Gli esempi seguenti partono dalla **root del repository**, salvo indicazione;
i comandi Docker usano shell Linux e percorsi runtime di esempio. Indicare
sempre il DB effettivo, senza affidarsi ai fallback legacy degli script.
Per scritture: prova su copia, applicazione e altri scrittori fermi, backup
consistente verificato e confronto prima/dopo. Non eseguire su produzione
una correzione ricavata soltanto da un vecchio esempio.

## Inventario

| Tool | Funzione e disponibilità |
|---|---|
| `make_admin.go`, `make_system_admin.go` | Privilegi HR legacy e recovery tecnico; inclusi nell'immagine principale, usano `DB_PATH` |
| `insert_device_record.go` | Strumento legacy incluso nell'immagine. Scrive direttamente il solo record finale con origine `device`, senza dry-run |
| `import_anviz_extract.go` | Import estratti xlsx/csv/txt/tsv con metadati device; incluso, richiede `-dry-run` per non scrivere |
| `fix_anviz_extract_dst.go` | Rettifica timestamp/ora legale guidata da estratto; incluso, richiede `-dry-run` per non scrivere |
| `audit_badge_migration.go` | Inventario read-only e CSV storico; immagine separata `Dockerfile.audit` |
| `migrate_badge_history.go` | Schema/manifest storico badge con preflight e backup; `Dockerfile.badge-migration` |
| `reassign_badge.go` | Inventario, sostituzione/riuso temporale con audit e backup; `Dockerfile.badge-admin` |
| `replace_device_from_extract.go` | Sostituisce raw e finali di un device nel range Excel; modulo `scripts`, dry-run salvo `-apply` |
| `shift_device_records.go` | Correzione mirata timestamp e metadati; manuale, usare `-dry-run` |
| `generate_self_signed_certs.sh` | Certificati locali di prova; specificare `runtime/certs` come output |
| `backup_docker.sh` | Backup di progetto, immagini, rootfs e tutti i bind mount/volumi dei container indicati; fermo temporaneo e ripristino dello stato di avvio precedente |
| `maintenance_inventory.sh` | Inventario dell'host Docker prima della manutenzione. Procedura nella [guida deploy](../doc/DEPLOYMENT_GUIDE.md#manutenzione-di-sicurezza-e-host-alpine) |

Gli strumenti inclusi si compilano nel [Dockerfile principale](../Dockerfile).
I comandi `identity_links`, `oidc_check`, `integration_schema` e
`people_schema` provengono invece da [cmd/](../cmd): vedere le guide
[SSO](../doc/AUTENTICAZIONE_SSO.md), [API](../doc/API_INTEGRAZIONE.md) e
[persone/badge](../doc/GESTIONE_PERSONE_BADGE.md).

## Backup Docker

Per un backup Docker eseguire come root dalla directory del progetto, con
una destinazione nuova esterna al progetto e ai mount (il parent deve esistere):

```sh
sh scripts/backup_docker.sh "/root/backup-marcatempo-$(date +%Y%m%d-%H%M%S)"
```

I container predefiniti sono `marcatempo_app` e `marcatempo_proxy`; eventuali
nomi diversi si aggiungono dopo la destinazione. Lo script salva prima le
immagini in uso per ID, poi ferma i container attivi e copia progetto,
filesystem e contenuti di tutti i mount persistenti. Non eseguire altri
scrittori del DB o deployment durante la copia. Ripristina soltanto i
container che erano attivi e crea `.tar.gz` e relativo `.sha256`.
Un lock in `/run` impedisce due backup contemporanei sullo stesso host.

Controllare lo spazio disponibile per staging e archivio finale. Il backup
contiene anche `.env`, certificati e configurazioni riservate: proteggerlo
e copiarlo su PC/NAS prima dell'upgrade. `docker export` da solo non include
i volumi. Questo backup applicativo non sostituisce quello della VM/host;
un ripristino completo va provato separatamente. Gli ID e la configurazione
salvati servono a ricreare tag, rete e mount, non soltanto a importare un rootfs.

## Audit e prima migrazione badge

L'audit apre con `mode=ro` e `query_only`, senza PIN/password o migrazioni:

```sh
go run scripts/audit_badge_migration.go -db runtime/data/attendance.db -label candidato
```

Per lavorare in Docker, costruire un'immagine locale separata:

```sh
docker build -f Dockerfile.audit -t marcatempo-audit:local .
mkdir -p runtime/validation
docker run --rm --read-only --network none \
  -v "$PWD/runtime/data:/data:ro" \
  marcatempo-audit:local \
  -db /data/attendance.db -export-csv > runtime/validation/badge-inventory.csv
```

Il CSV esportato è un **inventario**, non il manifest approvato. Il manifest
di migrazione deve contenere tutte queste colonne:

```csv
person_key,display_name,is_active,anviz_employee_id,card_serial,valid_from,valid_to,boundary_quality,reason
```

Persona e intervalli devono essere verificati. `card_serial` deve essere un
intero positivo a 32 bit; `valid_from`/`valid_to` sono RFC3339, con fine
facoltativa e intervallo `[inizio,fine)`: la decorrenza iniziale appartiene
al titolare, quella finale è esclusa. `boundary_quality` accetta `exact`,
`inferred`, `unknown`; `reason` accetta `initial`, `replacement`, `found`,
`reassigned`, `legacy_import`, `correction`. Documentare l'evidenza delle
date, senza inventarle per far passare il preflight. Il controllo completo
è in [migrate_badge_history.go](migrate_badge_history.go).

```sh
docker build -f Dockerfile.badge-migration -t marcatempo-badge-migration:local .
docker run --rm --network none \
  -v "$PWD/runtime/data:/data" \
  -v "$PWD/runtime/imports:/imports:ro" \
  marcatempo-badge-migration:local \
  -db /data/attendance.db -file /imports/badge-history-approved.csv
```

Senza `-apply` è solo preflight. ID mancanti, intervalli scoperti o conflitti
bloccano l'apply. Dopo prova e stop degli scrittori, aggiungere `-apply`,
`-actor <operatore>` e un percorso backup nuovo, ad esempio
`-backup /data/backups/manual/prima-migrazione.db`. Il file non deve esistere;
il tool crea la directory se mancante e richiede permessi di scrittura. Usa
`VACUUM INTO` prima della migrazione e verifica integrità/riferimenti e
invarianza dei conteggi finali/raw. Schema storico versione 1, poi verifica
shadow/active come descritto nella guida persone/badge.

## Assegnazione e riuso badge

Il pannello persone è il flusso ordinario quando attivo. Il tool separato
resta disponibile per manutenzione e installazioni senza quel pannello:

```sh
docker build -f Dockerfile.badge-admin -t marcatempo-badge-admin:local .
docker run --rm --read-only --network none \
  --tmpfs /tmp:rw,size=128m -e TMPDIR=/tmp \
  -v "$PWD/runtime/data:/data:ro" \
  marcatempo-badge-admin:local -db /data/attendance.db -list-current
```

Esempio sintetico di dry-run, da sostituire con dati e decorrenza verificati:

```sh
docker run --rm --read-only --network none \
  --tmpfs /tmp:rw,size=128m -e TMPDIR=/tmp \
  -v "$PWD/runtime/data:/data:ro" \
  marcatempo-badge-admin:local \
  -db /data/attendance.db -person-key P-000001 \
  -anviz-id 126 -card-serial 1234567 \
  -effective-at 2026-11-12T09:00:00+01:00 \
  -reason reassigned -actor operatore
```

Per persona nuova aggiungere `-create-person -display-name "Nome Cognome"`;
per riattivare una persona usare `-reactivate-person`. Motivi ammessi:
`replacement`, `found`, `reassigned`, `correction`. Il tool chiude alla
decorrenza le assegnazioni precedenti interessate; conflitti futuri bloccano
l'operazione. Audit in `badge_assignment_audit`, senza riscrivere presenze.

L'apply richiede modalità active verificata, dry-run immediatamente precedente,
scrittori fermi, mount dati scrivibile e backup nuovo. Riutilizzare gli stessi
argomenti aggiungendo `-apply -backup /data/backups/manual/prima-riassegnazione.db`,
scegliendo un nome ancora inesistente per ogni nuova operazione. Sostituire
il mount `-v "$PWD/runtime/data:/data:ro"` con
`-v "$PWD/runtime/data:/data"`, mantenendo tmpfs scrivibile. Controllare
l'esito e l'audit prima del riavvio. La ripetizione identica è idempotente.

## Import e rettifiche

Per importare un estratto Anviz con i metadati del terminale, prima validare il file:

```sh
go run scripts/import_anviz_extract.go -file runtime/imports/estratto.xlsx -device-id 3 -db runtime/data/attendance.db -dry-run
```

Il dry-run dell'importatore legge il file ma non riconcilia da solo tutti i
contenuti con il DB. Senza `-dry-run` scrive; il backup resta a carico
dell'operazione. Per correzioni DST o shift usare sempre i rispettivi filtri
espliciti e `-dry-run`: non applicare automaticamente una seconda correzione.

Il riallineamento da estratto è una procedura diversa: converte stati
legacy in raw semplificati, ricostruisce i finali e **sostituisce** il solo
device nel range del file. Richiede il modulo scripts con Excelize:

```sh
cd scripts
go run replace_device_from_extract.go -file ../runtime/imports/estratto.xlsx -device-id 3 -db ../runtime/data/attendance.db
```

Senza `-apply` mostra il piano. Prima dell'apply confrontare range,
dipendenti, raw e finali su copia, poi fermare l'applicazione e fare backup.
Ripetere il dry-run dopo la scrittura e controllare giornate campione,
trasferte legacy e prima sync. Nessun conteggio storico fisso è un criterio
universale. Per ripristino seguire la [guida deploy](../doc/DEPLOYMENT_GUIDE.md).

## Verifiche di sviluppo

Dalla root, i test dei tool si eseguono per elenco di file, senza includere
gli altri comandi omonimi:

```sh
go test ./scripts/migrate_badge_history.go ./scripts/migrate_badge_history_test.go
go test ./scripts/reassign_badge.go ./scripts/reassign_badge_test.go
node --test scripts/people_admin_test.cjs
node --test scripts/pdf_export_test.cjs
```

Il test `people_admin_test.cjs` richiede `jsdom` risolvibile dall'ambiente Node, eventualmente
tramite `NODE_PATH`; non è una dipendenza vendorizzata nel repository.
I test PDF usano le build browser locali e non richiedono npm.
Il modulo degli strumenti richiede Go 1.26.11. Il test Excel si esegue dalla
directory `scripts`, indicando i soli file del comando:

```sh
go test replace_device_from_extract.go replace_device_from_extract_test.go
```

Excelize è aggiornato a 2.11.1. L'import legge i valori memorizzati senza
calcolare formule e limita la decompressione a 256 MiB complessivi. Gli
avvisi del 12–17 novembre sulle formule e `GetShapes` restano da seguire
per la futura 2.11.2: queste API non sono usate dal comando corrente.
I test usano dati sintetici; non sostituiscono il collaudo dell'immagine
e dei dataset delle sedi. Non versionare binari, cache, CSV con dati reali
o output delle manutenzioni.
