# Persone, storico e gestione badge

**Aggiornato:** 12 novembre 2026. **Stato del modulo nuovi profili:** implementato nel codice locale, disabilitato per default. L'attivazione sui database delle sedi non è attestata.

La funzione lavora nel solo Marcatempo. Non richiede collegamenti al gestionale, account Keycloak o certificati aziendali. Il futuro collegamento ERP potrà essere aggiunto alla stessa persona senza cambiare il suo identificativo locale.

## Modello e migrazione iniziale

`people.id` e `person_key` identificano la persona; `employees.id` è l'ID Anviz.
`person_badge_history` registra ID/card, titolare e validità temporale. Le letture
attribuiscono l'evento all'assegnazione valida al suo istante in `[inizio, fine)`.
La sede deriva da `device_id` della marcatura e non dalla storia del badge.
ID Anviz e seriale non possono avere assegnazioni contemporanee in conflitto.

Le marcature e la barriera raw conservano gli identificativi originali:
non spostare lo storico tra badge con SQL manuale. Gli alias
`EMPLOYEE_ALIAS_MAPPINGS` sono compatibilità legacy, non rappresentano il riuso
temporale da parte di una persona diversa.

Per database ancora privi dello storico: inventario con
`audit_badge_migration.go`, manifest verificato, preflight e migrazione con
`migrate_badge_history.go`. I comandi reali e le colonne CSV richieste sono
negli [script operativi](../scripts/README.md). I vecchi esempi con schema
minimo o intervalli inventati non sono una procedura di migrazione valida.

| `BADGE_HISTORY_MODE` | Effetto |
|---|---|
| `off` (default) | Letture legacy con alias |
| `shadow` | Confronta resolver temporale e alias nei log, senza cambiare risposte o record |
| `active` | Letture attribuite alla persona storica; schema assente o sovrapposizioni bloccano l'avvio |

Passare da shadow ad active dopo aver risolto differenze, intervalli mancanti,
ambiguità e timestamp invalidi su finali e raw; classificare gli ID non gestiti.
Il solo avvio riuscito non certifica la copertura. Tenere gli alias durante
il primo passaggio per consentire il ritorno alla lettura shadow, verificando
che resti corretto dopo ogni nuova assegnazione.

Per sostituzione o ritrovamento usare la persona esistente e una nuova
assegnazione dalla decorrenza reale; per riuso da parte di un nuovo titolare
usare la nuova persona. Se il badge ritrovato resta inutilizzato, lasciare
chiuso l'intervallo precedente. Il tool `reassign_badge.go` resta disponibile
con dry-run, backup e audit quando il pannello non è abilitato. Non è un
annullamento generico di intervalli già errati: le correzioni storiche
richiedono un piano specifico e verifica dei conflitti.

## Uso dal portale

Accedere come **System Admin → Persone e badge** (`/people-admin`).
Il modulo deve essere già preparato e attivato come descritto nella sezione
«Preparazione e attivazione»; il solo accesso alla pagina non lo abilita.

1. Acquisire i profili Anviz con il pulsante dedicato, oppure attendere una sincronizzazione staff abilitata. Il rilevamento conserva ID Anviz, dispositivo, nome e seriale del badge disponibile, senza registrare PIN nei log.
2. Selezionare un profilo in **Identità da completare**. Sono inclusi anche gli utenti già presenti in `employees` ma privi di assegnazione personale: non occorre reinserirli sul terminale.
3. Scegliere **Nuova persona** o cercare una **Persona esistente**. Una sostituzione del badge usa la persona esistente. Un badge riutilizzato da un nuovo dipendente richiede la nuova persona e il vero momento del cambio titolare.
4. Verificare il seriale e indicare data, ora e offset italiano dell'assegnazione. La prima acquisizione non prova quando la persona ha iniziato a usare il badge. Per lo storico usare una data documentata, senza spostare al nuovo titolare le presenze del precedente.
5. Leggere l'anteprima e confermare. Per una persona nuova vengono generati automaticamente `people.id` e un `person_key` UUID indipendente dall'ID Anviz; per una persona esistente questi identificativi restano invariati.

La conferma registra persona, eventuale riattivazione, chiusura delle precedenti assegnazioni, nuova assegnazione e audit in una sola transazione. I record delle marcature, gli orari e i dati grezzi originali non vengono riscritti. La loro attribuzione temporale riflette gli intervalli verificati; il momento del passaggio appartiene al nuovo intervallo.

I profili già coerenti con un'assegnazione attuale non richiedono nuove identità. Nome e badge aiutano l'operatore, ma non provocano accorpamenti automatici. L'automazione riguarda rilevamento, identificativi e registrazione: la scelta del titolare resta esplicita, perché un nuovo ID hardware può rappresentare sia una nuova persona sia un cambio badge.

I casi arretrati si completano dalla stessa lista, uno per volta, con ricerca e paginazione. Non è previsto un pulsante che crei indiscriminatamente tutte le persone in blocco.

## Controlli e casi particolari

- Seriale discordante tra dispositivi: la conferma è bloccata; allineare i profili sui terminali e acquisirli di nuovo. Le osservazioni sono distinte per ID dispositivo. Non vengono eliminate automaticamente quando un dispositivo non risponde.
- Persona inattiva: occorre confermare la riattivazione. Assegnazioni future o date incompatibili richiedono una verifica dello storico.
- Ora legale/solare: indicare l'offset valido per la data; il backend rifiuta combinazioni inesistenti e frazioni di secondo. Il cambio d'ora autunnale può richiedere la scelta esplicita di una delle due occorrenze.
- Anteprima superata da una modifica concorrente: nessuna scrittura, occorre ricaricare il profilo e ripetere l'anteprima.
- Esito di rete incerto dopo la conferma: usare **Riprova la stessa conferma**. La ricevuta persistente restituisce lo stesso esito senza creare duplicati. Dopo una ricarica consultare anche le operazioni recenti.
- Cambio di titolare: i privilegi HR locali sugli ID trasferiti a un'altra persona sono revocati. Le sessioni interessate vengono invalidate; una sessione PIN non può seguire silenziosamente un badge passato a un'altra persona. Un badge già gestito ma chiuso, ambiguo o appartenente a persona inattiva non autorizza il login locale. I profili mai gestiti conservano il comportamento precedente fino al completamento.

La funzione non scrive sui terminali e non cambia i loro PIN. Quando un badge passa a un'altra persona, cambiare anche il PIN sul terminale e sincronizzare il profilo prima di consentire l'accesso locale: l'applicazione non può distinguere due persone che conoscono lo stesso PIN. Una correzione di intervalli già errati o l'annullamento di una registrazione non sono disponibili nel pannello: richiedono un piano di manutenzione specifico, senza presumere che il tool di riassegnazione annulli qualsiasi operazione. Non cancellare ricevute/audit per ripetere una conferma.

Se Napoli e Ferrara sono ancora istanze separate, le identità create nei due database restano locali. La fusione futura deve riconciliare le persone e conservare osservazioni e audit con la relativa origine; gli UUID non identificano automaticamente la stessa persona nei due archivi.

## Preparazione e attivazione

Prima provare su una copia coerente e ripristinabile del DB, con lo schema persone/storico badge già migrato e controllato. `people_schema` aggiunge solo metadati, osservazioni e ricevute del nuovo flusso; non inizializza lo storico badge, non crea persone e non modifica le presenze. Rifiuta file inesistenti. La migrazione di questo modulo è esplicita: l'avvio ne verifica lo schema senza crearlo. Gli aggiornamenti automatici dello schema base in `InitDB` restano separati e richiedono il controllo prima/dopo indicato nella roadmap.

Nel contenitore della nuova immagine, il comando è:

```sh
./people_schema -db /app/data/attendance.db -operation migrate
./people_schema -db /app/data/attendance.db -operation validate
```

Il percorso deve riferirsi al database candidato montato per il collaudo. Il binario è incluso nel Dockerfile principale. Per eseguire il solo tool dal server, senza avviare il backend, vedere la [guida deploy](DEPLOYMENT_GUIDE.md). Fuori da Docker, dalla root del repository si compila con `go build -o runtime/build/people_schema ./cmd/people-schema` (aggiungere `.exe` su Windows), poi si esegue il binario indicando il percorso host del DB con `-db`.

Solo dopo la verifica, configurare il Compose ordinario o host:

```dotenv
BADGE_HISTORY_MODE=active
PEOPLE_ONBOARDING_ENABLED=true
```

L'avvio rifiuta una funzione abilitata senza schema pronto o senza risoluzione temporale `active`. La variabile è già trasmessa da entrambi i Compose. `OIDC_ENABLED` e `INTEGRATION_ENABLED` possono restare disabilitati.

Il pulsante acquisisce soltanto lo staff tramite la sincronizzazione manuale già esistente. Per il rilevamento periodico, dopo la riconciliazione delle anagrafiche, abilitare anche `ANVIZ_SYNC_ENABLED=true` e `ANVIZ_AUTO_SYNC_STAFF=true` sui dispositivi corretti. Il worker esegue anche il suo normale scarico presenze: non abilitarlo su una copia di collaudo collegata ai terminali di produzione. Disabilitare il polling non blocca il pulsante manuale: usare dispositivi sintetici/non configurati o isolamento di rete nelle prove.

La sincronizzazione staff continua ad aggiornare nome e PIN in `employees`, come prima: coordinarla con l'unificazione dei dati. Il solo flag della nuova funzione non avvia una sincronizzazione né ricostruisce date storiche mancanti.

Per il rilascio usare backup verificati, nuova immagine e DB migrato nella stessa finestra; eseguire un'acquisizione controllata e verificare un caso nuovo e uno di sostituzione. I controlli aggiuntivi delle sessioni locali sono legati all'abilitazione del modulo: un ritorno al codice/configurazione precedenti richiede anche una verifica degli accessi, oltre alla conservazione delle nuove assegnazioni. Non ripristinare semplicemente un vecchio DB dopo nuove scritture.

## API amministrative locali

Base: `/api/system/people-onboarding/`. Tutte le operazioni richiedono la sessione **System Admin**, non un token tecnico del gestionale. Risposte non memorizzabili in cache. Le scritture richiedono JSON e `Origin` della stessa applicazione; l'operatore viene ricavato dalla sessione.

| Metodo e percorso | Scopo |
|---|---|
| `GET candidates?q=...&after=...` | Profili da completare, massimo 100 ID esaminati per pagina; seguire `nextAfter` anche se `items` è vuoto |
| `GET people?q=...` | Ricerca delle persone, incluse inattive; affinare la ricerca se `hasMore=true` |
| `GET audit?employeeId=...&before=...` | Ultime 20 operazioni, filtrabili e paginabili |
| `POST preview` | Verifica del comando, generazione dell'operazione e anteprima senza scritture |
| `POST confirm` | Conferma atomica del comando restituito dall'anteprima con `expectedPlan=fingerprint` |

Il comando contiene `employeeId`, `candidateVersion`, `mode` (`new`/`existing`), `personKey` oppure `displayName`, `cardSerial` numerico come stringa, `effectiveAt` RFC3339, `reactivate` e `note` facoltativa. La conferma deve riusare `operationId` e tutti i dati restituiti dall'anteprima. Modifiche dopo l'anteprima richiedono una nuova verifica. Conflitti restituiscono 409, input non valido 400, modulo disabilitato 503. Le API di consultazione ERP e il loro contratto OpenAPI restano separati.

L'audit persistente conserva operatore, comando, nota, stato prima/dopo e risultato. Il pannello ne mostra un riepilogo. Le scritture su persone e assegnazioni attivano anche i trigger di revisione delle API ERP, se queste sono state migrate.

## Verifiche e limiti

I test coprono rilevamento ripetibile, creazione/riuso persona, cambi badge,
conflitti, riattivazione, ora legale, rollback, conferme ripetute/concorrenti,
autorizzazioni, sessioni, parser staff, revisioni API e comportamento DOM.
Comandi e prerequisiti sono negli [script operativi](../scripts/README.md).

Le evidenze dell'11 novembre riportavano superati i test iniziali del servizio,
backend e DOM, integrazione/identità, build Linux e controlli statici/Compose.
L'esecuzione delle ultime suite, con due test aggiuntivi del servizio e due
del comando di migrazione, era stata bloccata da Windows Application Control:
non considerarle integralmente convalidate. I test `TestResolverValidationCopy*`
richiedono inoltre un dataset storico dedicato.

Restano da eseguire collaudo sulle copie delle sedi e prova immagine/container.
Le prove sintetiche e questa revisione documentale non attestano migrazioni,
acquisizioni hardware o attivazioni aziendali. Per l'unificazione seguire
la [roadmap](ARCHITETTURA_E_ROADMAP.md).
