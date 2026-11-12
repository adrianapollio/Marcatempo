# Conteggio ore nel portale

Aggiornato al **12 novembre 2026**. Descrive la logica visualizzata da
[admin.html](../admin.html) e [index.html](../index.html), non una
certificazione delle ore né il futuro confronto ERP. Il calcolo è oggi
replicato nei due frontend: qualsiasi modifica richiede verifica di entrambi,
riepiloghi ed export. La sua eventuale centralizzazione è lavoro futuro.

## Regole base e azioni

Teorico standard 8 ore, domenica esclusa; festività/chiusure hanno teorico
zero. Bilancio: ore lavorate meno teorico. Le chiavi UI sono `entrata`,
`uscita`, `inizio_pausa`, `fine_pausa`, `inizio_trasferta`,
`ritorno_trasferta`, normalizzate dalle azioni finali di `records`.
Il raw non entra direttamente nel conteggio: vedere
[sincronizzazione e resolver](DETTAGLI_SINCRONIZZAZIONE.md).

## Intervalli e pausa

Il calcolo costruisce intervalli validi e unisce quelli sovrapposti:

- entrata → primo stop coerente (uscita, trasferta o pausa completa);
- fine pausa → stop successivo, se la coppia pausa è completa;
- inizio trasferta → ritorno;
- ritorno trasferta → uscita quando presente.

Se esistono entrata e ritorno trasferta ma mancano sia uscita sia inizio
trasferta, il ritorno può funzionare da uscita implicita.
Le colonne principali trattengono la prima coppia trasferta coerente;
le successive sono `extraMarks`. La vista a colonne e i suoi extra non
costituiscono un motore generale di ricostruzione di tutti i turni.

| Pausa | Trattamento |
|---|---|
| Coppia completa e ordinata | Già esclusa dagli intervalli, nessuna deduzione aggiuntiva |
| Un solo estremo | Deduzione standard di 60 minuti |
| Nessuna pausa e durata di almeno 8 ore | Deduzione standard di 60 minuti |

Una pausa parziale con entrata/uscita non tronca la giornata: si considera
l'intervallo continuo e si applica la deduzione. La deduzione richiede una
durata lavorata valida, non crea ore da timbrature isolate.

## Giornate incomplete e giorno corrente

Per giornate passate con lavoro iniziato ma non chiuso il codice applica
un fallback di 480 minuti, mantenendo l'anomalia. Nel caso ufficio con tre
marcature su quattro e senza trasferte, conserva l'eventuale durata reale
maggiore, applicando la pausa prevista: 480 minuti è una soglia/fallback,
non un tetto. La sola uscita o una pausa senza intervalli validi non
giustificano automaticamente otto ore.

Oggi non c'è stima realtime per il lavoro in sede senza uscita; una trasferta
aperta può usare l'ora corrente per il proprio segmento. Le ore di oggi
entrano nei totali solo a giornata chiusa (`isFinished`): uscita presente,
trasferta completa senza entrata oppure entrata/ritorno con uscita implicita.
Finché aperta, il teorico giornaliero viene neutralizzato per evitare un
negativo provvisorio. Controllare lo stesso criterio in tabella, aggregati
ed export quando si modifica la logica.

## Anomalie e report

Warning per estremi mancanti, sequenze incoerenti e marcature extra.
Su giornata completa con entrata/pausa/uscita, extra costituiti solo da
duplicati di quelle azioni possono non generare warning; ciò non modifica
il calcolo. Gli extra restano rilevanti per consultazione e diagnostica.

Assenze sintetiche, filtri di visibilità e
`ADMIN_SYNTHETIC_ABSENCE_LOOKBACK_DAYS` appartengono alla presentazione:
non sono eventi hardware o richieste approvate. In modalità storico active
il raggruppamento usa la persona stabile, conservando gli ID Anviz originali.

Il [confronto timesheet futuro](CONFRONTO_TIMESHEET.md) usa durate osservate,
policy versionata e completezza esplicita. Non deve importare direttamente
fallback 8 ore, uscita implicita, pausa standard o stima realtime come ore
documentate.
