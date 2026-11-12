# Confronto presenze e timesheet

Specifica futura, aggiornata al **12 novembre 2026**. Il confronto non è
implementato in Marcatempo: appartiene al backend timesheet del gestionale.
La [roadmap](ARCHITETTURA_E_ROADMAP.md) ne definisce dipendenze e rilascio.

## Identità e grandezze

Collegare tramite `appUserUuid` canonico, proiettato sulla persona Marcatempo;
non tramite ID badge, nome o il campo legacy `employeeUuid` del DTO ERP.
Per persona e data business in `Europe/Rome`:

```text
timesheetWorkSeconds = somma esatta delle ore di lavoro di tutte le commesse × 3600
presenceSeconds = durata ricostruita confrontabile dalle timbrature
deltaSeconds = timesheetWorkSeconds − presenceSeconds
```

Il delta positivo indica più ore imputate rispetto alla durata ricostruita.
Assenze/ferie/permessi sono contesto separato, classificato dal backend HR.
`costEligibleHours`, teorico di 8 ore e bilancio/stime della UI Marcatempo
non sostituiscono `presenceSeconds`. Conservare la precisione decimale ERP
fino alla presentazione, senza arrotondare prima del confronto.

## Policy proposta `observed-v1`

Queste regole richiedono validazione aziendale; non costituiscono la policy
già attiva del portale, descritta nel [conteggio ore](LOGICA_CONTEGGIO_ORE.md).

1. Riunire tutti gli eventi pertinenti prima del conteggio, conservando
   provenienza. Ordinare per istante UTC e spareggio stabile; azioni diverse
   allo stesso istante sono un conflitto.
2. Ricostruire sessioni entrata/uscita e pause complete con una macchina a
   stati. Consentire più sessioni e unire intervalli sovrapposti.
3. Sottrarre solo le pause complete misurate, senza una seconda deduzione.
   Giornate di almeno 8 ore senza pausa esplicita restano sospese fino alla
   regola aziendale; quelle brevi complete seguono la policy concordata.
4. Sessioni aperte, pause parziali, azioni sconosciute e sequenze incompatibili
   impediscono un totale confrontabile. Trasferte e sessioni oltre mezzanotte
   richiedono policy proprie; non chiudere artificialmente alle 23:59.
5. Calcolare durate tra istanti, inclusa l'ora legale. `isNightShift` da solo
   non decide fra giorno di inizio e ripartizione per giorno civile;
   leggere anche il contesto prima/dopo il giorno richiesto.
6. Durate inferite, pause automatiche e fallback di 480 minuti non diventano
   presenze osservate. Per giornate incomplete mostrare eventualmente
   `observedPartialSeconds`, lasciando `presenceSeconds` e delta a `null`.

La tolleranza proposta è 5 minuti, applicata prima dell'arrotondamento e
versionata insieme alla policy. Qualsiasi cambio delle inferenze richiede
una nuova versione e test: non alterare silenziosamente `observed-v1`.
Nel mese confrontare le stesse giornate valide su entrambi i lati e mostrare
quante sono escluse.

## Esiti e completezza

| Stato proposto | Significato |
|---|---|
| `MATCH` | Confrontabile ed entro tolleranza |
| `DIFFERENCE` | Confrontabile e oltre tolleranza |
| `NOT_COMPARABLE` | Regola o anomalia impedisce il confronto |
| `INCOMPLETE_SOURCES` | Fonte assente, stale o lettura incompleta |
| `UNMAPPED_IDENTITY` | Collegamento mancante, revocato o ambiguo |
| `NO_DATA` | Nessuna entry/evento nelle fonti correttamente consultate |

Affiancare motivi espliciti: sessione aperta, pausa parziale, policy trasferta
o notturna mancante, azione sconosciuta, ambito parziale, conflitto identità,
duplicato sospetto o `ACQUISITION_COVERAGE_UNKNOWN`. `NO_DATA` non dimostra
assenza ingiustificata. Richieste web pendenti/rifiutate non sono eventi
finali confermati; il confronto non rettifica automaticamente gli archivi.

Lettura completa delle pagine e acquisizione completa dai terminali sono
condizioni distinte. L'API attuale dichiara copertura `unknown`; non può
certificare un esito globale completo. Un filtro device è una vista parziale.
Non sommare riepiloghi di sede, né deduplicare soltanto per persona/minuto:
eliminare una copia solo con prova dell'origine comune dell'evento.

## Consumer ERP e interfaccia

Prevedere adapter HTTP/token tecnico, proiezione dei collegamenti, letture
batch timesheet/HR, calcolatore deterministico e servizio di riconciliazione
con autorizzazione per persona/ambito. Non tenere transazioni DB aperte
durante chiamate di rete. Un token tecnico ampio non amplia i diritti
dell'utente ERP, neppure con cache già popolata.

Riutilizzare l'ispettore dipendente della griglia timesheet per totale
giornaliero, timeline, delta, motivi e freschezza. Il mensile riporta giornate
escluse; caricamento, errore fonte e mapping assente hanno stati propri.
Esportazioni includono filtri, istante, policy e parzialità. Salvataggio
timesheet e rettifica mapping invalidano le query interessate.

Budget iniziali da misurare: cache 60 secondi, deadline interattiva 15
secondi, al più due retry complessivi con jitter e un riavvio snapshot;
limiti espliciti su persone, date, pagine ed eventi. Non pubblicare un
risultato troncato o pagine di revisioni diverse. Dati oltre TTL possono
essere mostrati come storici, con confronto sospeso.

Verificare contratto/Content-Type, fonte attesa, epoch, revisioni e cursori;
rifiutare loop di paginazione e redirect che inoltrino credenziali altrove.
URL e provider provengono dalla configurazione autorizzata. La cache include
ambiente, fonte, epoch, filtri, contratto, policy e revisioni di dati/mapping;
invalidarla anche dopo modifiche timesheet/richieste.

## Criteri di accettazione

Provare almeno: giornata completa e più commesse; scostamento; pausa/uscita
mancante; trasferte e notte; ora legale; cambio/riuso badge; revoca mapping;
richieste pending; calendario; fonte offline o stale; 409 fra pagine e nuovo
epoch dopo restore. Chi non ha permesso non riceve dati. Le condizioni
incomplete non producono falsi `MATCH`; presenze e timesheet restano invariati.

## Eventuale replica successiva

Introdurre un archivio replicato solo se disponibilità e volumi lo richiedono.
Serve un change feed persistente ordinato al commit, inclusi rettifiche,
annullamenti, identità e calendario: scrittura/outbox atomiche, bootstrap con
checkpoint, consumer idempotente con batch/cursore atomici, tombstone,
retention e ricostruzione dopo 410/nuovo epoch. Il polling per ultima data o
ultimo ID non recupera tutte le correzioni. L'ERP resta consumer delle presenze.
