# Marcatempo

Gestione presenze con backend Go, SQLite, terminali Anviz e portali dipendente,
HR e System Admin. L'obiettivo è un'unica istanza per Napoli e Ferrara,
collegata al gestionale e al realm Keycloak aziendale.

## Documentazione

| Argomento | Riferimento |
|---|---|
| Stato del codice, obiettivi e prossime implementazioni | [Architettura e roadmap](doc/ARCHITETTURA_E_ROADMAP.md) |
| Installazione, aggiornamento, backup e ripristino | [Deploy](doc/DEPLOYMENT_GUIDE.md) |
| Acquisizione hardware, stati raw e resolver | [Sincronizzazione Anviz](doc/DETTAGLI_SINCRONIZZAZIONE.md) |
| Identità stabile, nuovi profili, sostituzione e riuso badge | [Persone e badge](doc/GESTIONE_PERSONE_BADGE.md) |
| Login aziendale e collegamenti ERP | [Autenticazione SSO](doc/AUTENTICAZIONE_SSO.md) |
| Export di sola lettura e relativa migrazione | [API di integrazione](doc/API_INTEGRAZIONE.md) |
| Calcolo visualizzato dal portale | [Conteggio ore](doc/LOGICA_CONTEGGIO_ORE.md) |
| Futuro confronto nel gestionale | [Confronto timesheet](doc/CONFRONTO_TIMESHEET.md) |
| Protezioni presenti e interventi residui | [Sicurezza](doc/SICUREZZA.md) |
| Comandi di manutenzione e migrazione | [Script operativi](scripts/README.md) |

I contratti API versionati sono in [api/openapi](api/openapi) e vengono
incorporati nel backend. Nelle guide, **implementato** significa presente
nel codice locale: non implica che lo schema sia già migrato o la funzione
attiva sui server. La tabella nella roadmap distingue questi stati.

## Struttura

- `*.go`: applicazione, autenticazione, acquisizione e test del backend.
- `*.html`, `*.css`, `people_admin.js`: portali serviti dall'applicazione.
- `internal/`: integrazione API, collegamenti identità e gestione persone.
- `cmd/`: comandi espliciti per schemi, collegamenti e verifica OIDC.
- `scripts/`: strumenti autonomi di manutenzione, con modulo Go separato.
- `deploy/`: esempi pubblici di configurazione; nessun secret.
- `runtime/`: dati, import, certificati, copie di verifica e release locali;
  escluso da Git e dal contesto Docker.

## Sviluppo

Il modulo principale richiede Go 1.26.11 o successivo. Dalla root del repository, compilare
senza avviare il servizio ed eseguire i test dei moduli indipendenti:

```sh
go build -o runtime/build/marcatempo .
go test ./internal/... ./cmd/...
```

Per verificare la release in Linux con dati sintetici e provare gli export PDF:

```sh
docker build --target checks -t marcatempo:checks .
node --test scripts/pdf_export_test.cjs
```

Le librerie browser sono incorporate nel binario da `web/vendor`, con
versioni fissate, licenze e hash in `web/vendor/manifest.json`.

Su Windows aggiungere `.exe` al nome del binario. I test del pacchetto
principale `TestResolverValidationCopy*` richiedono una copia storica in
`runtime/validation/resolver-db-copy/attendance.db`: la suite principale
completa non è autonoma senza quel dataset. Per i test dei singoli script e
del pannello persone vedere gli [script operativi](scripts/README.md).

Le prove non devono puntare al database o ai terminali di produzione.
L'avvio del backend può creare o normalizzare dati e tentare acquisizioni;
per l'ambiente usare [`.env.example`](.env.example) e la guida deploy.

## Storico delle revisioni

[Revisione dei file del 12 novembre 2026](doc/PULIZIA_PROGETTO.md).
