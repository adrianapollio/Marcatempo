# API di integrazione Marcatempo

**Aggiornato:** 12 novembre 2026  
**Stato:** API di consultazione implementate localmente, disabilitate per default. Migrazione e attivazione sui server non sono attestate da questa guida.

Lo sviluppo delle API prosegue indipendentemente dal login web SSO. I test usano database temporanei e un provider HTTPS sintetico con una propria CA attendibile soltanto nel test. Non occorre il certificato aziendale per compilare o eseguire questi test. L'attivazione verso il realm aziendale richiede invece issuer, audience, client tecnico e catena TLS verificati: non esistono modalità senza autenticazione o con TLS non verificato.

## Funzioni implementate

Il [contratto OpenAPI 3.1.2](../api/openapi/marcatempo-integration-v1.yaml) è incorporato nell'applicazione. Il documento usa sintassi JSON, valida anche come YAML 1.2; la rotta pubblica la stessa versione incorporata, senza dipendere da servizi esterni di documentazione.

Base path: **/api/integration/v1**.

| GET | Scope richiesto |
|---|---|
| /people | marcatempo.people.read |
| /people/{personKey} | marcatempo.people.read |
| /punches | marcatempo.punches.read |
| /punches/{punchId} | marcatempo.punches.read |
| /calendar/closures | marcatempo.calendar.read |
| /source-status | marcatempo.status.read |
| /openapi.yaml | marcatempo.status.read |

Tutte richiedono un access token Bearer valido: firma RS256, issuer e audience esatti, scadenza/nbf, subject presente, client azp nell'elenco autorizzato e scope dell'operazione. Cookie amministrativi, login PIN e token di altri client non autorizzano l'export. Discovery e JWKS richiedono HTTPS verificato; JWKS deve appartenere all'host dell'issuer. Non sono richiesti secret Keycloak al resource server: le credenziali per ottenere i token tecnici appartengono al backend ERP.

Le risposte omettono PIN, seriali card, credenziali, privilegi e coordinate geografiche. Persone inattive e persone senza badge corrente restano consultabili. Le timbrature sono attribuite al titolare storico valido al momento dell'evento, preservando l'ID Anviz originale; attribuzioni mancanti/ambigue e collegamenti ERP revocati sono espliciti. Le letture non modificano presenze o anagrafiche.

## Filtri, pagine e provenienza

Esempio di percorso per le timbrature del terminale 3:

~~~text
/api/integration/v1/punches?from=2026-11-01T00:00:00Z&to=2026-11-02T00:00:00Z&deviceIds=3
~~~

- from incluso e to escluso, UTC con Z e secondi interi, massimo 34 giorni. Gli istanti dei record legacy con offset vengono confrontati correttamente e normalizzati in UTC nell'export; localDate usa Europe/Rome.
- personKeys e deviceIds si ripetono per più valori: deviceIds=1&deviceIds=2. Fino a 100 valori per filtro; valori sconosciuti non allargano la query. deviceIds=unknown seleziona soltanto record hardware senza dispositivo identificato.
- source accetta device/web/manual_web. Un filtro dispositivo è incompatibile con source web/manual_web. Il filtro device riguarda questa API; colonna e selettore nel portale restano da realizzare.
- /people accetta active=true oppure active=false; omesso include anche gli inattivi. /calendar/closures richiede fromDate e toDate inclusi, massimo 366 giorni.
- pageSize predefinito 200, massimo 500. Le liste restituiscono items, hasMore, nextCursor e metadati della fonte. Parametri sconosciuti, duplicati dove non ammessi o vuoti producono 400.

Ripetere tutti i filtri e il pageSize con il cursore successivo. Il cursore è cifrato e autenticato, scade dopo 10 minuti ed è legato a client, filtri, risorsa, revisione e dataset. Una modifica tra pagine produce 409 SNAPSHOT_CHANGED: scartare le pagine parziali e ripartire. Un nuovo datasetEpoch o la scadenza producono 410. La chiave del cursore è un secret distinto dai client Keycloak.

Il confronto del timesheet dovrà unire i terminali pertinenti: questa API restituisce eventi e non totali giornalieri. Un'azione non riconosciuta viene esportata come unknown insieme all'azione originale.

## Preparazione esplicita dello schema

Il tool [integration-schema](../cmd/integration-schema/main.go) lavora esclusivamente su un database già esistente. Non contatta Keycloak e non richiede CA. Prima di usarlo sui dati reali servono backup e prova su copia, persone/storico badge già preparati e configurazione coerente con l'eventuale proiezione ERP esistente.

Esempio da eseguire nella shell del contenitore della nuova immagine, per il
futuro dataset centrale e con il DB candidato montato. Adattare l'ambito alla
fonte effettiva; per l'esecuzione da host vedere la [guida deploy](DEPLOYMENT_GUIDE.md).

~~~text
/app/integration_schema -operation migrate -db /app/data/attendance.db -environment prod -source-id marcatempo-prod -issuer https://auth.brtnet.local/realms/BRT
/app/integration_schema -operation validate -db /app/data/attendance.db -environment prod -source-id marcatempo-prod -issuer https://auth.brtnet.local/realms/BRT
~~~

Non applicare l'identità marcatempo-prod a una proiezione ancora qualificata napoli-prod o ferrara-prod: la fusione e la consegna delle identità centrali sono attività distinte del piano. Le copie non vengono fuse da questo comando.

La migrazione preserva record e identificativi e aggiunge integration_metadata, indici e trigger di revisione/validazione. Rifiuta timestamp o tipi di record incompatibili invece di escluderli silenziosamente. Rileva anche modifiche effettuate dagli strumenti badge fuori dal processo web. Se lo schema della proiezione ERP viene aggiunto in seguito, rieseguire migrate e riavviare l'applicazione per aggiungere i trigger e invalidare i cursori precedenti. La migrazione ripetuta senza cambiamenti è idempotente.

L'operazione rotate-epoch, con gli stessi argomenti di ambito, invalida cursori/cache dopo un ripristino; non cambia presenze o persone. L'avvio applicativo verifica lo schema e non esegue questa migrazione. Le normalizzazioni già esistenti di InitDB restano quelle analizzate nel piano e richiedono il controllo del primo avvio sul candidato.

## Attivazione futura

Usare [central.env.example](../deploy/integration/central.env.example) e l'overlay [docker-compose.integration.yml](../docker-compose.integration.yml) insieme al Compose ordinario oppure host. Le variabili sono indipendenti dal login OIDC web:

| Variabile | Significato |
|---|---|
| `INTEGRATION_ENABLED` | false per default; l'API disabilitata risponde 404 |
| `INTEGRATION_ENVIRONMENT`, `INTEGRATION_SOURCE_ID` | Identità stabile del dataset, coerente con schema e proiezione |
| `INTEGRATION_ISSUER_URL`, `INTEGRATION_AUDIENCE` | Issuer HTTPS esatto e audience API |
| `INTEGRATION_ALLOWED_CLIENT_IDS` | Elenco separato da virgole dei client tecnici autorizzati |
| `INTEGRATION_CURSOR_KEY_FILE` | Percorso nel container del file con 32 byte casuali codificati Base64 |
| `INTEGRATION_CA_CERT_FILE` | Percorso nel container del bundle PEM della CA; TLS resta verificato |

BADGE_HISTORY_MODE=active è richiesto dal runtime per attivare l'export. Nel realm occorre configurare il client tecnico con i grant di servizio previsti, audience API e gli scope esatti nella claim scope. I ruoli del portale non sostituiscono questi grant. L'overlay monta CA e chiave tramite secret file; i percorsi host INTEGRATION_CA_CERT_PATH e INTEGRATION_CURSOR_KEY_PATH restano esterni al repository.

Se si richiede l'attivazione con configurazione, schema, discovery o TLS non validi, si arresta l'intera applicazione prima dell'avvio dei worker Anviz, non soltanto l'API. Questo limite e il requisito di isolamento sono nella [roadmap](ARCHITETTURA_E_ROADMAP.md). Lasciare l'overlay disattivato durante lo sviluppo senza CA aziendale; i Compose ordinari continuano a non abilitare l'integrazione. `OIDC_ENABLED` può restare false indipendentemente dal nuovo modulo.

## Verifiche e limiti

I test isolati coprono conservazione dei dati, modifiche esterne/revisioni, attribuzione temporale e riuso ID, revoca dei collegamenti, filtri e precisione UTC, cursori e ripristini, rifiuto di cookie/scritture, autenticazione JWT e rifiuto di CA non attendibili. Il comando di migrazione usa file temporanei, senza rete. Sono verifiche del codice locale, distinte dal collaudo sul dataset delle sedi.

Le verifiche dell'11 novembre riportavano superati i test integration, identitylink, integration-schema e quelli mirati del backend, la compilazione Linux amd64 e la validazione dei Compose. Il daemon Docker allora non era disponibile: build dell'immagine e prova nginx/container restavano da eseguire. Queste evidenze storiche non attestano un'attivazione attuale. Restano necessari collaudo live di CA/realm, autorizzazioni, immagine e dataset delle sedi.

**Acquisizione:** source-status restituisce copertura unknown e istanti di ultimo tentativo/successo null. Non deduce la freschezza dall'ultima timbratura o dal solo TCP. La persistenza degli esiti reali dei worker resta da implementare prima di attestare un confronto completo.

**Attività successive:** [roadmap](ARCHITETTURA_E_ROADMAP.md) e [confronto timesheet](CONFRONTO_TIMESHEET.md). Il [contratto di autenticazione](../api/openapi/marcatempo-auth-v1.yaml) resta distinto. Il modulo non rimuove il login locale né attiva il provider aziendale.
