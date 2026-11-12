# Revisione dei file del progetto

**12 novembre 2026.** Ricognizione dei sorgenti, configurazioni, contratti,
test, script, documentazione e artefatti locali. Non sono stati modificati
database, certificati, configurazioni riservate o server. Il nuovo punto
d'ingresso è il [README](../README.md); gli obiettivi futuri hanno un solo
riferimento nella [roadmap](ARCHITETTURA_E_ROADMAP.md).

## Documentazione consolidata

| Materiale precedente | Destinazione e motivo |
|---|---|
| Stato progetto 25 marzo; piano nuova sede 1 aprile; installazione Ferrara; migrazione runtime Napoli | [Deploy](DEPLOYMENT_GUIDE.md) e roadmap: eliminate cronache, checklist duplicate, IP e istruzioni di rilascio datati |
| Analisi semplificazione stati 31 marzo; dettagli sync; sezione resolver nel conteggio ore | [Sincronizzazione](DETTAGLI_SINCRONIZZAZIONE.md): un solo riferimento, inclusi fallback diversi fra codice e Compose |
| Smarrimento badge 25 marzo; procedura Anviz/storico 8 giugno; nuove persone 11 novembre | [Persone e badge](GESTIONE_PERSONE_BADGE.md) e script: rimossi PIN di esempio, SQL specifico e comandi mai implementati |
| Riallineamento Ferrara 1 giugno | [Script operativi](../scripts/README.md): preservata la procedura generale, rimossi file/conteggi di una singola operazione |
| Progetto API 2 ottobre; piano unificazione 29 ottobre; revisione 4 novembre | Roadmap, [API](API_INTEGRAZIONE.md) e [confronto timesheet](CONFRONTO_TIMESHEET.md): mantenuti requisiti utili, eliminati architettura a due istanze, stime e OpenAPI d'esempio superati |
| Avvio Keycloak 12 ottobre; avvio API 11 novembre | [SSO](AUTENTICAZIONE_SSO.md) e API con nomi stabili; template a due sedi identificati come transitori |
| Audit sicurezza 3 marzo | [Sicurezza](SICUREZZA.md): sostituite affermazioni superate da evidenze del codice corrente, preservati interventi residui |

Le guide operative descrivono ciò che esiste; la roadmap e la specifica
timesheet distinguono ciò che va ancora implementato. Le evidenze di test
precedenti non sono presentate come collaudi eseguiti oggi.

## Altri file: decisioni

| Gruppo | Esito |
|---|---|
| Backend, portali, CSS e test | Conservati: funzioni e copertura distinte. Rimossi soltanto i due caricamenti CDN duplicati di jsPDF/AutoTable in `admin.html` |
| `api/openapi`, `auth_contract.go`, `integration_runtime.go` | Conservati: contratti incorporati nell'applicazione, non copie decorative |
| `cmd/`, `internal/` e pannello persone | Conservati: implementazioni opt-in già presenti, necessarie alla roadmap |
| Compose ordinario/host e relativi nginx | Conservati: alternative di rete con upstream differenti; la centralizzazione non rende automaticamente inutile host |
| Overlay OIDC/API e `deploy/` | Conservati: moduli e autenticazioni indipendenti. Client Napoli/Ferrara restano template della transizione, da sostituire quando il centrale sarà definito |
| Dockerfile principale/proxy/audit/migrazione/badge-admin | Conservati: producono immagini con scopi e permessi diversi |
| `scripts/check_missing.go`, `dump_user_records.go`, `debug_excel.go` | Rimossi: diagnostiche di marzo, date/ID/file/percorso DB fissi, nessun riferimento eseguibile trovato |
| `scripts/recover_from_excel.go` | Rimosso: vecchio import ridondante, senza metadati/raw e con azione sconosciuta convertita in ingresso; usare `import_anviz_extract.go` |
| Restanti script e modulo `scripts` | Conservati: manutenzioni diverse e dipendenza Excelize ancora usata; evitare accorpamenti che mescolino più `main` |
| Dipendenze del modulo `scripts` | Rimosso `ledongthuc/pdf`, privo di import; Excelize dichiarato diretto. Nessun aggiornamento di versioni. La pulizia completa tramite tidy resta da verificare con cache/dipendenze disponibili |
| `data/README.md`, regole Git/Docker | Conservati/aggiornati: segnalano il layout runtime e impediscono la reintroduzione di artefatti |
| Due `.tar` di luglio e checksum | Spostati insieme in `runtime/releases/20260720/`, circa 68 MiB; preservati per recovery, esclusi da Git/build |
| Eseguibile locale e cache Go | Artefatti generati già ignorati, non dipendenze dei sorgenti; conservati per non interrompere l'ambiente locale |
| Runtime, backup, `.env*` riservati, certificati | Dati operativi: nessuna eliminazione basata soltanto sull'età o sulla mancata presenza in Git |

## Miglioramenti successivi

Il conteggio ore duplicato nei due portali, i fallback DB legacy degli script
e le parti comuni dei due Compose richiedono interventi applicativi con
collaudo: non eliminarli come semplici file inutili. La riproducibilità dei
test DOM richiede inoltre `jsdom`; i test su copia storica richiedono il
dataset indicato nel README. La roadmap comprende anche l'isolamento
dell'avvio hardware dai guasti del provider dell'API: il login web OIDC
rinvia già la discovery al tentativo di accesso. Il completamento del
passaggio SSO è nella roadmap e nel documento sicurezza.

Prima della pulizia è stata salvata una copia locale dei documenti, script
e file accessori coinvolti, inclusi quelli non versionati:
`runtime/validation/project-cleanup-before-20261112.zip`. È esclusa da Git e
dal build; consente il recupero dei contenuti precedenti senza mantenere
una seconda documentazione attiva.

## Esito delle verifiche

- Documentazione: da 20 a 13 file complessivi (guide e README), circa il 70%
  di byte in meno, includendo questo resoconto e il nuovo indice.
- Verificati i collegamenti locali, assenza di riferimenti ai documenti
  rimossi e assenza di richiami eseguibili ai quattro script eliminati.
- Sintassi dei tre script inline dei portali e di `people_admin.js` valida;
  nessuna URL script duplicata. Il confronto con la copia iniziale conferma
  che in `admin.html` sono stati rimossi solo i caricamenti ripetuti.
- Configurazioni Compose ordinaria e host valide con `.env.example`, senza
  avviare container. La rilettura distingue prerequisiti, comandi host/container
  e comportamento della discovery nel login web e nell'API di integrazione.
- I restanti 71 file applicativi/configurazioni/contratti censiti nella
  baseline sono rimasti identici. Checksum SHA-256 dell'immagine principale
  archiviata corrispondente al file originale.
- Test dello strumento `reassign_badge` superato. Il test della migrazione
  badge compila, ma Windows Application Control ne ha bloccato l'esecuzione:
  non è un test superato né un difetto dimostrato della migrazione.
- Manifest del modulo scripts letto correttamente dal tool Go. Il tentativo
  offline di `go mod tidy -diff` non ha completato la risoluzione per moduli
  assenti dalla cache; non si dichiara quindi una pulizia transitiva completa.

Non sono stati eseguiti collaudi live, migrazioni di dati o deploy.
