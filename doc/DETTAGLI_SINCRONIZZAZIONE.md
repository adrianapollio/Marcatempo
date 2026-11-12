# Sincronizzazione Anviz e resolver

Aggiornato al **12 novembre 2026**, confrontato con
[anviz_sync.go](../anviz_sync.go) e [db.go](../db.go).

## Acquisizione

Il worker usa TCP 5010, login `0x38`, profili staff `0x72` quando richiesti e
presenze `0x40`, paginando in chunk. La sync automatica parte se abilitata
e ci sono device attivi; tenta subito uno scarico e poi ripete ogni 30 minuti
per default. Il comando manuale è indipendente dal flag di polling.
Un mutex serializza le sync per device nello stesso processo; due istanze
distinte richiedono comunque un solo acquisitore per terminale.

| Impostazione | Default Compose | Default backend senza override |
|---|---|---|
| `ANVIZ_SYNC_ENABLED` | `false` | `true` |
| `ANVIZ_SYNC_INTERVAL_MINUTES` | `30` | `30` |
| `ANVIZ_AUTO_ATTENDANCE_MODE` | `all` | `new` |
| `ANVIZ_MANUAL_ATTENDANCE_MODE` | `all` | `all` |
| `ANVIZ_AUTO_SYNC_STAFF` | `false` | `false` |
| `ANVIZ_MANUAL_SYNC_STAFF` | `true` se omesso | `false` |
| `ANVIZ_SIMPLIFIED_DEVICE_RAW_ACTIONS` | `true` | `false` |

Il [file ambiente di esempio](../.env.example) imposta esplicitamente
`ANVIZ_MANUAL_SYNC_STAFF=false`, prevalendo sul fallback Compose. Verificare
sempre il valore nel processo in esecuzione. Per `all` si rilegge l'archivio;
`new` dipende dalla modalità/puntatore del firmware. Il worker non invia il
comando `CLEAR NEW RECORDS` (`0x4E`): non assumere che un download cancelli
gli eventi. Lo switch backend `ANVIZ_RECENT_FIRST_DEVICES` forza `new` per
gli ID elencati durante la sync automatica, ma non è trasmesso dai Compose
base senza override.

`ANVIZ_DEVICES` usa `ID@IP` separati da virgole;
`ANVIZ_ACTIVE_DEVICE_IDS` seleziona il sottoinsieme attivo. Parametri comuni:
chunk 25, delay comandi 5000 ms, timeout connessione/lettura/scrittura 5/20/10
secondi. La staff sync aggiorna nome e PIN in `employees`; con il modulo
persone abilitato conserva anche osservazioni ID/card/device. Il parser
staff corrente non stampa PIN nei log. Non abilitare staff prima della
riconciliazione anagrafiche.

## Raw, deduplica e tempo

```text
terminale → device_raw_records → resolver backend → records → portali/API
```

Raw e finali device usano la chiave di deduplica
`(device_id, employee_id, raw_device_timestamp, status_code)`; per web/manuali
la chiave è `(employee_id, timestamp, action)`. I record hardware legacy
senza metadati hanno percorsi di riconoscimento dedicati: non attribuire
arbitrariamente un device e non cancellare i raw per risolvere un duplicato.

Il timestamp Anviz rappresenta l'orologio locale, interpretato in
`Europe/Rome` con le conversioni dedicate; non è semplicemente un Unix UTC.
L'export API normalizza gli istanti in UTC. Correzioni DST/import devono
evitare doppie conversioni e preservare metadati e barriera raw.

## Due input device, quattro azioni finali

Con semplificazione attiva e terminale riprogrammato, gli slot hardware
`IN`/status 0 e `OUT`/status 1 rappresentano rispettivamente i gruppi raw
`in_out` e `pausa`. Il significato dipende dal codice, non dall'etichetta
visibile. Verificare programma hardware e flag prima dell'attivazione.

Il resolver legge la timeline precedente della giornata (per persona quando
lo storico è active) e produce azioni esplicite:

| Raw | Contesto | Finale |
|---|---|---|
| `in_out` | Lavoro aperto o pausa aperta | `Out` |
| `in_out` | Nessun lavoro aperto, ma esiste già una marcatura pausa | `Out` |
| `in_out` | Nessuna delle condizioni precedenti | `In` |
| `pausa` | Pausa aperta | `F_pausa` |
| `pausa` | Lavoro aperto senza pausa aperta | `I_pausa` |
| `pausa` | Nessun lavoro aperto | `I_pausa`, fallback diagnosticabile |

Esempio: `in_out, pausa, pausa, in_out` diventa
`In, I_pausa, F_pausa, Out`. La presenza di una pausa evita che un `in_out`
di fine turno diventi un ingresso quando manca la prima entrata.
Questo resolver non ripara automaticamente sequenze patologiche.

`records` resta la fonte finale di letture e conteggi. Lo storico legacy
con `U_trasf/R_trasf` rimane leggibile; `I_break/F_break` sono ricondotti
alla pausa dai percorsi di normalizzazione. Web/manuali conservano le
proprie azioni: la semplificazione device non li modifica automaticamente.

## Diagnostica e recupero

Log sync e pannello System Admin distinguono raw/finali, device ed esiti.
Health check TCP ed eventuali trap SNMP descrivono raggiungibilità, non
completezza dello scarico. Lo stato export dichiara ancora copertura
`unknown`; persistere tentativi/successi/errori è un'attività della
[roadmap](ARCHITETTURA_E_ROADMAP.md).

Dopo offline il recupero dipende da memoria e modalità effettiva del device:
non promettere assenza di perdita senza collaudo. Per estratti storici usare
i [tool di manutenzione](../scripts/README.md), con backup, prova su copia,
device e intervallo espliciti. I vecchi conteggi di una singola operazione
Ferrara non sono valori attesi per gli import futuri.
