# Deploy, backup e ripristino

Procedura comune alle istanze esistenti e al candidato centrale.
Fusione e passaggio definitivo seguono la
[roadmap](ARCHITETTURA_E_ROADMAP.md); creare un DB vuoto non unifica le sedi.
I comandi di questa guida sono per la shell Linux del server.

## Layout e configurazione

Codice e configurazioni pubbliche restano nel repository. Dati, certificati
e secret sono artefatti di istanza, esclusi da Git:

```text
Marcatempo/
  .env
  docker-compose*.yml
  runtime/
    data/attendance.db
    data/backups/
    certs/server.crt
    certs/server.key
    imports/
    validation/
    releases/
```

`MARCATEMPO_RUNTIME_DIR=./runtime` è il default; può essere un percorso
assoluto esterno al checkout. Il DB nel container è
`/app/data/attendance.db`, i certificati nginx sono in `/etc/nginx/certs`.
I vecchi `data/` e `certs/` alla radice non sono la destinazione standard:
verificare il mount effettivo prima di spostare o modificare dati.

Ogni server usa un `.env` attivo, derivato da [`.env.example`](../.env.example).
I file locali `.env.napoli`/`.env.ferrara` sono configurazioni riservate da
selezionare esplicitamente, non esempi versionati. Usare soltanto i terminali
effettivi della fonte: ID 1/2 Napoli, ID 3 Ferrara; confermare gli IP dalla
configurazione operativa, senza ricopiarli da vecchie procedure.

| Stack | File base |
|---|---|
| Rete Docker ordinaria | [docker-compose.yml](../docker-compose.yml) e [nginx.conf](../nginx.conf) |
| Rete host sul server Linux | [docker-compose.host.yml](../docker-compose.host.yml) e [nginx.host.conf](../nginx.host.conf) |

Scegliere uno stack base e usare gli stessi `-f` anche per stop,
ricreazione e rollback. I proxy puntano oggi a 8080: cambiare `PORT`
richiede l'adeguamento degli upstream nginx. Per il collaudo parallelo
cambiare anche porte e nomi container, oggi fissi nei Compose.

## Nuova installazione o candidato isolato

1. Preparare Git, Docker e Compose; scegliere la revisione applicativa
   concordata, senza assumere che l'ultimo commit di sviluppo sia una release.
2. Creare le directory del layout predefinito:

   ```sh
   mkdir -p runtime/data/backups runtime/certs runtime/imports runtime/validation
   ```

   Se `MARCATEMPO_RUNTIME_DIR` è esterno, crearle sotto quel percorso.
   Copiare `server.crt`/`server.key` nel percorso montato, con certificati
   attendibili per il nome/IP del portale.
3. Preparare `.env` con `ANVIZ_SYNC_ENABLED=false`, `ANVIZ_DEVICES=` vuoto
   per il collaudo isolato, e password bootstrap riservata. Lasciare moduli
   OIDC/API/persone disabilitati finché i rispettivi schemi non sono pronti.
4. Dalla root, validare e avviare lo stack scelto. Esempio ordinario:

   ```sh
   docker compose config --quiet
   docker compose up -d --build
   docker compose ps
   docker logs --tail 100 marcatempo_app
   docker logs --tail 50 marcatempo_proxy
   ```

5. Verificare HTTPS, mount dati, archivio atteso, login System Admin e
   diagnostica device. Per una nuova installazione il backend crea lo schema
   base; persone/badge, proiezione ERP e API richiedono migrazioni esplicite.
6. Configurare i device verificati e abilitare l'acquisizione soltanto quando
   questa istanza è l'unico lettore dei terminali. Il worker tenta uno
   scarico immediato all'avvio. Vedere la [sincronizzazione](DETTAGLI_SINCRONIZZAZIONE.md).

`ANVIZ_SYNC_ENABLED=false` ferma il polling, non il comando manuale: una
copia di collaudo deve anche avere device vuoti o isolamento di rete.
Un errore nginx `cannot load certificate` richiede verifica dei file nella
directory runtime effettivamente montata.

## System Admin e recovery

Il bootstrap usa username fisso `admin` e `DEFAULT_SYSTEM_ADMIN_PASSWORD`:
crea l'account se non esiste, senza sovrascriverne la password. Non usare il
valore segnaposto dell'esempio come credenziale operativa. Il pannello è
`/system-admin`; la diagnostica bootstrap non espone la password.

Per recovery il tool incluso accetta username e nuova password:

```sh
docker exec -it marcatempo_app ./make_system_admin admin '<nuova_password>'
```

Il tool usa argomenti di processo: eseguirlo in una sessione amministrativa
riservata, evitando di conservare la password nella cronologia o nei log.
Il login tecnico locale esiste ancora nel codice; la sua rimozione dal
flusso ordinario fa parte del passaggio finale a SSO.

## Aggiornamento e migrazioni

Prima del rilascio identificare immagine/revisione precedente, salvare
configurazione e backup consistente, e provare l'aggiornamento su copia.
Preferire tag immutabili tramite `MARCATEMPO_IMAGE`. Aggiornare alla revisione
concordata, applicare solo le migrazioni richieste e ricreare lo stack.
Verificare log, HTTPS, login, campioni di storico e ciclo acquisizione.
Il primo avvio può normalizzare/backfillare dati: confrontare prima/dopo.

| Funzione opzionale | Preparazione e attivazione |
|---|---|
| Storico badge | Manifest/migrazione, verifica shadow, poi active; [persone e badge](GESTIONE_PERSONE_BADGE.md) |
| Nuovi profili | Migrazione e validazione con `people_schema`; `BADGE_HISTORY_MODE=active` e `PEOPLE_ONBOARDING_ENABLED=true` |
| SSO | Proiezione identità, client/CA/ERP, overlay OIDC; [guida SSO](AUTENTICAZIONE_SSO.md) |
| Export ERP | Migrazione e validazione con `integration_schema`; `BADGE_HISTORY_MODE=active`, client/CA/chiave e overlay integration; [guida API](API_INTEGRAZIONE.md) |

I comandi per gli schemi sono inclusi nell'immagine principale; i tool badge
hanno immagini separate. Gli overlay si aggiungono al file base scelto e
devono essere presenti anche nella successiva ricreazione dei container.
Una variabile aggiunta al `.env` deve essere trasmessa dal Compose per
raggiungere il processo: controllare solo i valori non segreti necessari.

Gli esempi che iniziano con `/app/...` o `./people_schema` nelle guide dei
moduli sono comandi **dentro il container**, con il DB candidato montato.
Dal server si può eseguire il solo tool senza avviare il backend; esempio
di validazione, dalla root e con il Compose ordinario:

```sh
docker compose -f docker-compose.yml run --rm --no-deps marcatempo \
  ./people_schema -db /app/data/attendance.db -operation validate
```

Usare l'immagine appena costruita e i file Compose del candidato. Sostituire
tool e argomenti con quelli della migrazione richiesta; questo comando non
ferma un backend già avviato. Una migrazione che richiede gli scrittori fermi
va eseguita nella finestra di manutenzione prevista. I binari eseguiti
direttamente sul server usano invece percorsi host, non `/app/data`.

## Backup e ripristino

L'applicazione esegue backup SQLite tramite `VACUUM INTO`, anche dal pannello
amministrativo; il default è 23:59, con conservazione di 7 file. Il Compose
espone orario e backup all'avvio; eventuali ulteriori opzioni del backend
richiedono un override esplicito. I tool badge creano un backup nuovo prima
dell'apply. Verificare integrità, hash e ripristino su un'istanza isolata e
conservare copie esterne: la rotazione locale non protegge dal guasto server.

Non copiare il solo `.db` mentre è in uso: il WAL può contenere scritture
non ancora nel file principale. Per trasferire un layout legacy, identificare
prima mount e file attivi, fermare tutti gli scrittori e copiare un insieme
coerente DB/WAL/SHM, backup e certificati nella nuova directory vuota;
aggiornare `MARCATEMPO_RUNTIME_DIR`, ricreare e verificare mount/contenuti.
Archiviare il vecchio layout solo dopo collaudo, senza mescolare i due insiemi.

Per restore fermare gli scrittori, conservare il dataset corrente, preparare
una directory dati nuova con il backup verificato e puntarvi lo stack.
Non associare un backup `.db` al WAL/SHM residuo di un altro dataset.
Per le API già migrate usare `integration_schema -operation rotate-epoch`
con l'ambito corretto prima di riaprire l'export; vedere la guida API.
Riconciliare nuove scritture web e decisioni prima di tornare a uno snapshot
precedente. Il rollback del solo binario compatibile non richiede di
eliminare schemi additivi, ricevute o audit.

## Manutenzione di sicurezza e host Alpine

Operare su una sede alla volta: inventario, backup verificato con copia
esterna, sostituzione delle immagini e collaudo; successivamente aggiornare
l'host e verificare nuovamente dopo il riavvio. Wazuh è un intervento separato
e rimandato. Il preflight di sola lettura è disponibile con:

```sh
sh scripts/maintenance_inventory.sh
```

Raccoglie release, architettura, kernel, spazio, versione Docker, container
e mount, senza stampare le variabili d'ambiente. Aggiungere conferma
dell'accesso alla console dell'hypervisor/server e la destinazione esterna
del backup. Verificare anche se Alpine è su disco o diskless.

Il backup completo deve includere progetto, Compose/overlay, `.env`,
certificati, dati effettivamente montati (anche fuori dal checkout o in
volumi Docker), DB/WAL/SHM, backup, import e altri file di runtime. Conservare
gli ID delle immagini precedenti ed esportarle prima del fermo, per ridurre
la durata della manutenzione. Registrare nomi, mount e rete dei container.
Salvare configurazioni e segreti con permessi riservati.

Fermare proxy e tutti gli scrittori durante la copia del dataset coerente,
oppure usare il backup SQLite descritto sopra. Verificare hash, estrazione
e DB su copia isolata. Per l'host serve un backup completo e ripristinabile
della VM/disco, oltre a configurazioni e pacchetti: una cartella sullo stesso
disco o uno snapshot temporaneo senza copia esterna non lo sostituisce.
Riavviare soltanto i servizi che erano attivi prima del backup.

La release applicativa deve usare tag nuovi, mantenendo i file base/overlay
e il runtime effettivi. Entrambi i Compose accettano `MARCATEMPO_IMAGE` e
`MARCATEMPO_NGINX_IMAGE`; non sovrascrivere il tag di una vecchia release.
Il proxy host usa `nginx.host.conf`, quello ordinario `nginx.conf`. Verificare
anche l'avvio di `marcatempo_app`: `up --no-deps nginx` agisce solo sul proxy.
Collaudare login, presenze, storico badge, PDF, backup e acquisizione.

Scegliere la sequenza di upgrade Alpine dopo aver letto la release iniziale
e le note di ciascun passaggio. Verificare tutti i container dell'host e la
compatibilità di Docker, containerd/runc e kernel; preparare il recupero da
console prima del reboot. Il downgrade dei repository non è un rollback:
usare il backup verificato. Dopo nuove scritture, un ripristino dello snapshot
richiede di riconciliare le presenze e gli altri dati.
