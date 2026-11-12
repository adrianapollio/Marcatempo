# Architettura e roadmap

Aggiornato al **12 novembre 2026**. Riferimento unico per le implementazioni
future, consolidato dal piano del 29 ottobre e dalla revisione del 4 novembre.
Lo stato riguarda il codice locale; non certifica configurazioni o dati dei server.

## Obiettivo e vincoli

Una sola applicazione Marcatempo, un database e un indirizzo web acquisiscono
tutti i terminali di Napoli e Ferrara. Il gestionale conserva il proprio
timesheet e consulta presenze e richieste tramite API. L'accesso ordinario
finale usa il realm Keycloak aziendale.

Riutilizzare applicazione e modello persone esistenti. Preparare un terzo
database candidato su copie delle sedi; una nuova istanza e la fusione dei
dati sono parti dello stesso passaggio. Riscrittura e cambio di motore DB
non sono prerequisiti: SQLite resta su disco locale persistente con un solo
backend, previa verifica di volumi, lock e concorrenza.

Vincoli da preservare:

- Le presenze conservano ID Anviz, timestamp e provenienza originali;
  `device_raw_records` mantiene la barriera di deduplica.
- La persona è distinta dal badge. Il resolver usa ID Anviz e istante
  nell'intervallo semiaperto `[inizio, fine)` dello storico badge.
- `people.id` e `person_key` identificano la persona nel singolo archivio:
  l'uguaglianza di chiavi fra DB indipendenti non prova la stessa identità.
- La catena aziendale è `(issuer, sub) → appUserUuid ERP → person_key →
  assegnazioni Anviz`. Il nome non è una chiave di collegamento.
- La raccolta hardware deve continuare anche quando SSO e gestionale non
  sono disponibili; questo vincolo include il riavvio del servizio.
- Un solo acquisitore per terminale; nessun confronto definitivo con
  attribuzione ambigua, copertura ignota o dati parziali.

Le precedenti conferme dell'utente sono requisiti di progetto: persone
diverse non condividono contemporaneamente gli ID Anviz tra sedi; chi si
sposta tende a mantenere il badge; Ferrara è raggiungibile da Napoli.
Le copie aggiornate e la rete del container definitivo devono verificarli.

## Stato verificabile nel repository

| Funzione | Codice presente | Lavoro residuo |
|---|---|---|
| Presenze e acquisizione | Worker Anviz multi-device, raw/finali, richieste web, portali e backup | Collaudo del candidato centrale; telemetria persistente; avvio dei worker anche con provider dell'API di integrazione indisponibile |
| Persona e badge | Migrazione iniziale, modalità `off/shadow/active`, riassegnazione con backup/audit | Riconciliare le due fonti e verificare copertura/intervalli reali |
| Nuovi profili | Pannello System Admin persone/badge, anteprima, conferma atomica e ricevute | Migrazione `people_schema`, attivazione e collaudo; disabilitato per default |
| API di consultazione | Persone, timbrature, calendario, stato fonte, JWT e cursori coerenti | Migrazione `integration_schema`, client tecnico e collaudo; disabilitate per default |
| SSO web | OIDC, proiezione identità e manifest versionati | CA/realm/ingresso ERP verificati, client centrale, ruoli e ambiti; disabilitato per default |
| Portale centrale | Identità temporale e dati provenienti da più terminali | Colonna/selettore device e filtro delle query legacy |
| Richieste condivise | Richiesta e approvazione locali | UUID/versioni, transazione unica, idempotenza, outbox e consegna ERP |
| Fusione e confronto | Requisiti definiti | Strumento di fusione ripetibile e confronto nel backend timesheet |

Riferimenti di implementazione: [database](../db.go),
[worker](../anviz_sync.go), [resolver](../badge_history_active.go),
[OIDC](../oidc.go), [integrazione](../internal/integration),
[identità](../internal/identitylink), [persone](../internal/onboarding).
Le guide operative descrivono parametri e comandi senza replicarli qui.

**Limite dell'avvio attuale:** i worker Anviz non chiamano SSO o ERP durante
lo scarico, ma `main` inizializza prima i moduli opzionali. Configurazione
o schema non validi di un modulo abilitato fanno terminare l'intero processo.
Inoltre l'API di integrazione esegue la discovery del provider all'avvio:
se il provider non risponde o TLS non è attendibile, i worker non partono.
Il solo login web OIDC rinvia invece la discovery al tentativo di accesso,
quindi un guasto remoto non ne blocca l'avvio. Estendere questa separazione
all'API senza consentire accessi non autenticati resta da implementare.

## Fusione dei database

Preparare backup consistenti e ripristinabili, identificati per sede,
versione, data e hash. Conservare copie esterne con configurazioni e immagini.
Una copia di Napoli può essere la base del candidato, con import di Ferrara.
Lo strumento di fusione, ancora da implementare, deve:

1. Censire tutte le tabelle, inclusi schemi versionati, audit, ricevute,
   osservazioni persone e metadati. Allineare le copie esplicitamente.
2. Produrre una matrice origine/persona/destinazione con decisione, versione,
   validatore, data e motivo; riconciliare persone presenti in entrambe le
   fonti e rimappare tutte le chiavi interne e i riferimenti in conflitto.
3. Deduplicare assegnazioni soltanto se provate identiche. Risolvere
   sovrapposizioni, conservare vuoti temporali, rettifiche e annullamenti.
4. Conservare record finali e raw, richieste in ogni stato, autori/revisori,
   alias e calendari. Una richiesta approvata non genera un secondo record.
5. Distinguere copie dello stesso evento da eventi diversi, riconciliare i
   vincoli di unicità e registrare ogni esclusione/conflitto. Uguaglianza
   di persona, minuto e azione non basta a eliminare una timbratura.
6. Verificare integrità, riferimenti e contenuti per persona/periodo/device,
   ripetibilità dell'import, primo avvio e prima sync senza duplicazioni.

`InitDB` esegue anche normalizzazioni, backfill e bootstrap: confrontare il
candidato prima/dopo il primo avvio. Lo staff Anviz aggiorna nome e PIN in
`employees`: tenerlo disabilitato fino alla riconciliazione anagrafiche.
Le chiusure `custom_holidays` sono oggi globali e uniche per data: calendari
diversi richiedono un ambito esplicito prima della fusione.

Le sequenze della stessa giornata provenienti da più terminali richiedono
verifica del resolver e delle azioni finali. Qualsiasi riclassificazione
dello storico deve essere esplicita, tracciata e verificata anche sul cambio
ora; evitare conversioni o correzioni DST applicate due volte.

## Identità, nuove persone e accessi

La persona locale può precedere l'account ERP. Il modulo persone rileva
profili Anviz ma richiede un operatore per distinguere nuova persona,
sostituzione e riuso e per confermare la decorrenza. Genera una chiave
stabile indipendente dal badge e conserva audit/ricevute nella transazione.
Il collegamento ERP può restare in attesa; il confronto interessato rimane
sospeso. Vedere [persone e badge](GESTIONE_PERSONE_BADGE.md).

Il servizio o responsabile ERP autorevole per l'identità (owner) governa il
registro aziendale. Marcatempo ne conserva una proiezione: una copia locale
dei collegamenti confermati, oggi aggiornata con manifest. Per la fonte centrale
(nome proposto `marcatempo-prod`) rigenerare metadati e proiezione autoritativa
conservando le evidenze precedenti. Non concatenare le proiezioni
`napoli-prod` e `ferrara-prod`. Un nuovo `datasetEpoch` invalida cache/cursori.
Le persone inattive devono restare consultabili.

Usare un client web centrale dedicato nello stesso realm del gestionale,
Authorization Code con PKCE e token nel backend. Separare client tecnici,
audience e permessi del servizio dalla sessione browser. Il supporto attuale
deriva i privilegi da `employees.is_admin` e richiede un badge corrente:
queste condizioni vanno superate per gli account autorizzati senza badge.

| Ruolo proposto | Ambito da definire e applicare nei backend |
|---|---|
| Dipendente | Dati e richieste propri |
| Responsabile presenze | Consultazione/decisione su persone e sedi assegnate |
| Lettore presenze | Consultazione e confronto nell'ambito assegnato |
| Amministratore tecnico | Configurazione e diagnostica; accesso presenze assegnato separatamente |

I permessi di consultazione dipendono dai ruoli e dalle persone assegnate;
il terminale usato per marcare non determina i permessi. Audit e revisioni
devono riferirsi all'account canonico, mantenendo leggibili i revisori storici.
Prima del passaggio a SSO esclusivo disabilitare sul backend tutti gli ingressi
locali (login, bootstrap, header/PIN delle letture e richieste web) e adeguare
la UI. Completare CA, issuer, DNS/HTTPS, callback e backchannel logout.
L'ingresso bearer ERP `/me/canonical-context` resta da verificare: la rotta
browser protetta da `auth_request` non è automaticamente un ingresso API.
Vedere [SSO](AUTENTICAZIONE_SSO.md) e [sicurezza](SICUREZZA.md).

## Richieste web condivise

Proposta da confermare: Marcatempo è autorevole per richiesta e decisione;
il gestionale ne conserva una vista sincronizzata. Entrambe le interfacce
operano sul medesimo flusso autorizzato. Un token tecnico di lettura non
consente invii o approvazioni per conto di una persona.

Ogni richiesta dovrà avere UUID, versione, persona, autore/revisore,
istante evento/invio e stato `pending/approved/rejected`. Conservare origine
delle richieste storiche senza ricostruire collegamenti incerti; l'eventuale
sede dichiarata per il web è distinta dal device fisico.

Persistire in una transazione decisione, eventuale record finale e messaggio
nell'outbox, la coda persistente delle consegne ERP. Oggi inserimento e
aggiornamento sono distinti. Aggiungere controllo
di versione, idempotenza e attore derivato dall'autenticazione. Consegnare
fuori dalla transazione con retry limitati, ripresa persistente, deduplica,
gestione delle versioni fuori ordine e riconciliazione periodica. Mostrare
consegne pendenti/fallite. Richieste pendenti o rifiutate non diventano ore
confermate; rettifiche e decisioni invalidano il confronto.

## API, provenienza e confronto

Il [contratto di integrazione](../api/openapi/marcatempo-integration-v1.yaml)
è la fonte per le API già implementate. Il filtro `deviceIds` opera prima
della paginazione; colonna e selettore multiplo nel portale restano da
realizzare per i terminali 1/2 Napoli e 3 Ferrara. Separare `sourceId`
applicativo, tipo `device/web/manual_web` e `device_id` fisico. Un filtro
device produce una vista parziale, senza attestare il totale giornaliero.

L'API tiene conto di epoch, revisioni e collegamenti; una scrittura tra pagine
impone il riavvio della lettura. Cache ERP e confronto devono essere
invalidati anche da rettifiche timesheet, richieste e identità. Le modifiche
esterne al processo web devono aggiornare la revisione nella transazione.

Persistire per device ultimo tentativo, ultimo scarico riuscito, errore e
copertura nota. Il solo TCP o l'ultima timbratura non provano la freschezza.
Attualmente `source-status` espone copertura `unknown` e tentativo/successo
`null`: la telemetria dei worker resta da implementare.

Il confronto appartiene al backend timesheet ERP, usa `appUserUuid` e somma
le commesse giornaliere prima del riepilogo mensile. I riscontri ERP del
4 novembre indicavano ancora `employeeUuid` nel DTO: ricontrollare il
contratto nel gestionale prima di implementare l'adapter. Regole e criteri
sono in [confronto timesheet](CONFRONTO_TIMESHEET.md); stime e bilancio del
portale non equivalgono a durate osservate.

## Ordine di lavoro e criteri di uscita

| Fase | Risultato richiesto |
|---|---|
| 1. Ricognizione | Due backup recenti ripristinati in isolamento; schemi/configurazioni censiti; server e rete identificati |
| 2. Fusione isolata | Matrice persone e terzo DB ripetibile; conflitti classificati; contenuti e primo avvio riconciliati |
| 3. Portale centrale | Provenienza filtrabile, storico corretto, persone/badge e calendario collaudati sulle copie |
| 4. Identità e integrazione | Client centrale, SSO/ruoli/ambiti, proiezione e API; richieste atomiche e consegna verificate |
| 5. Confronto e recupero | Casi reali/anomali, revisioni/cache/copertura e ripristino verificati; rollback dopo nuove scritture provato |
| 6. Passaggio | Snapshot conclusivi, stessa fusione verificata, un solo acquisitore per terminale, vecchie istanze senza scritture |

La preparazione dei dati precede ed è indipendente dal collegamento SSO/API.
Un rilascio anticipato della sola istanza unificata richiede criteri propri.
Usare rete già verificata, anche Compose host; il passaggio a bridge può
avvenire dopo prove senza diventare un prerequisito della fusione.

L'istanza di collaudo deve avere dati, porte, nomi container e certificati
separati. I Compose attuali fissano nomi e porte: cambiare solo progetto
Compose non basta. `ANVIZ_SYNC_ENABLED=false` ferma il polling ma non la sync
manuale; lasciare i device non configurati o bloccare l'accesso hardware,
oltre a disabilitare consegne ERP. Il worker abilitato scarica già all'avvio.

Verificare dal container definitivo TCP 5010, rotte e ritorno traffico,
scarico esclusivo, riavvio e recupero rete per tutti i device. L'IP Ferrara
è da confermare: le vecchie note e la configurazione locale riportavano
indirizzi diversi. Il recupero dopo guasto dipende da memoria e modalità
del terminale: misurarlo prima della migrazione.

Nella finestra finale fermare scritture e acquisizioni delle vecchie istanze,
ottenere snapshot conclusivi, rifare fusione/controlli e attivare il centrale.
Stimare il fermo dalla prova. Il rollback al codice precedente su DB centrale
compatibile è distinto dal ritorno ai due archivi: quest'ultimo deve
recuperare anche nuove richieste/decisioni web, che i device non ricreano.
Un vecchio snapshot non va ripristinato sopra nuove scritture.

Dismettere Ferrara solo dopo verifica delle due sedi, continuità hardware,
SSO/ruoli, consegna richieste, confronto e ripristino centrale, con backup
esterni e monitoraggio attivi.

## Decisioni ancora aperte

Confermare server/DNS/IP e rete container effettivi; titolari e ambiti dei
ruoli; owner delle approvazioni e divieto di autoapprovazione; calendari di
sede; policy pause/trasferte/notturni e tolleranza del confronto. Queste
decisioni aziendali e i dati operativi non si deducono dalla lettura del codice.

Il checkout contiene test isolati su identità, OIDC, API e persone. Le guide
conservano i limiti delle verifiche precedenti; questa revisione documentale
non esegue migrazioni, autenticazioni live, fusioni o deploy.
