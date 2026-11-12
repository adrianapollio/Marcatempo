Questa cartella è il layout legacy. Il percorso standard dei nuovi deploy
è `runtime/`, oppure quello scelto con `MARCATEMPO_RUNTIME_DIR`.

Uso raccomandato dalla root del repository:

- `runtime/data/` per database e backup runtime
- `runtime/imports/` per Excel, estratti e import manuali
- `runtime/validation/` per copie di verifica e analisi locali

Prima di spostare file presenti qui, verificare `.env` e mount del container:
un vecchio deploy con `MARCATEMPO_RUNTIME_DIR=.` potrebbe usarli ancora.
La [guida deploy](../doc/DEPLOYMENT_GUIDE.md) descrive il trasferimento con
scrittori fermi e backup coerente. Non ricollocare un database mentre è in uso.
