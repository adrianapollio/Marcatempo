# Deploy, backup e ripristino

Aggiornato al **12 novembre 2026**. Procedura comune alle istanze esistenti
e al candidato centrale. Fusione e passaggio definitivo seguono la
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
