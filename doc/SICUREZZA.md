# Sicurezza: stato e lavoro residuo

Revisione del codice locale al **12 novembre 2026**. Sostituisce l'audit
preliminare del 3 marzo, le cui affermazioni su assenza di sessioni,
autorizzazione admin e HTTPS non descrivono più il checkout. È una ricognizione
statica, non un penetration test o un'attestazione dei server.

## Protezioni presenti

- [auth.go](../auth.go): sessioni casuali conservate nel backend, scadenza,
  cookie HttpOnly/SameSite e controlli di ruolo. Le API admin/system usano
  la sessione; modificare `localStorage.isAdmin` non assegna privilegi server.
- [oidc.go](../oidc.go): Authorization Code/PKCE, validazione token,
  proiezione verificata, revoche, cookie Secure e Origin sulle scritture SSO.
- [people_onboarding.go](../people_onboarding.go): sessione System Admin,
  Origin, JSON e controlli di concorrenza per le conferme persone/badge.
- [internal/integration](../internal/integration): API di lettura con JWT,
  issuer/audience/client/scope, TLS verificato e DTO senza PIN/card/GPS.
- [nginx](../nginx.conf): terminazione HTTPS e redirect da HTTP; la callback
  OIDC è esclusa dai log proxy che potrebbero esporre code/state.
- [anviz_sync.go](../anviz_sync.go): il parser staff corrente registra
  identificativi ed esito senza stampare PIN o seriale card.

## Interventi residui

| Area | Evidenza e azione |
|---|---|
| PIN e login legacy | `employees.pin` resta in chiaro; il portale dipendente locale conserva `empPin` in localStorage. `authenticatedEmployeeID` accetta ancora header ID/PIN e le richieste web hanno un percorso PIN. Per il passaggio finale rimuovere tutti gli ingressi locali dal backend e dalla UI, distinguendoli dai dati necessari all'hardware. |
| Ruoli aziendali | I privilegi attuali dipendono ancora da `employees.is_admin` e dal badge corrente. Implementare ruoli/ambiti e account amministrativi senza badge secondo la roadmap, con revoca verificata. |
| Cookie legacy | `Secure` dipende da `COOKIE_SECURE`. L'overlay OIDC lo imposta; i Compose base non lo trasmettono. Verificare configurazione/override effettivo del deploy HTTPS. |
| CSRF | Origin è controllato nei nuovi percorsi persone e nelle scritture SSO. Non estendere questa garanzia a tutte le rotte legacy senza verifica e uniformazione. |
| Rendering | Nei portali restano template con `innerHTML` e funzioni di escape; serve revisione dei singoli flussi con dati non fidati. Il nuovo pannello persone usa `textContent` per i nomi. Non dichiarare risolto ogni rischio XSS dalla sola presenza di escape. |
| Dipendenze browser | Aggiornate il 19 novembre: jsPDF 4.2.1, AutoTable 5.0.9 e Flatpickr 4.6.13, con asset e licenze locali incorporati nel binario. Origine e hash sono in `web/vendor/manifest.json`; gli export PDF hanno un test di compatibilità. Google Fonts resta un caricamento CSS esterno. |
| Login e HTTP | Nei percorsi esaminati non risulta un limite applicativo ai tentativi di login né una policy uniforme di header di sicurezza; progettare e collaudare limiti/header compatibili con i portali. |
| Dati e segreti | Runtime, backup, `.env`, CA/chiavi e release locali sono esclusi dai sorgenti. Permessi host, accesso ai backup e restrizione dell'upstream HTTP vanno verificati sul server, soprattutto con rete host. |

Il precedente documento conteneva anche una proposta con token OIDC nel
browser e collegamento diretto al badge: è superata dal flusso backend e
dalla persona stabile. La [roadmap](ARCHITETTURA_E_ROADMAP.md) è il riferimento
per priorità e passaggio a SSO; la [guida SSO](AUTENTICAZIONE_SSO.md) descrive
la configurazione presente.

## Verifiche prima del rilascio

La manutenzione del 19 novembre 2026 aggiorna Go a 1.26.11, go-jose a 4.1.9,
oauth2 a 0.38.0, modernc.org/sqlite a 1.62.0 e GoSNMP a 1.47.0, con le
dipendenze degli strumenti. Le basi Docker Go, NGINX e Alpine sono fissate
per versione e digest; i runtime aggiornano i pacchetti durante la build.
Il backend senza CGO usa ora Alpine 3.24.4 con CA e tzdata, mantenendo i
percorsi `/app` e `/app/data`. Questo elimina i pacchetti Debian inutilizzati
che conservavano avvisi senza patch; la compatibilità del driver e dell'avvio
va verificata nei test prima di ogni rilascio.
I digest vanno rivisti esplicitamente al prossimo aggiornamento. Questo
descrive il checkout, non le installazioni ancora da sostituire sui server.

Excelize 2.11.1 ha ulteriori advisory per il calcolo formule e `GetShapes`,
con correzione indicata nella futura 2.11.2. Il tool corrente legge soltanto
valori memorizzati, non usa queste API e limita la dimensione decompressa.
Per GoSNMP l'avviso critico SNMPv3 non riguarda l'invio di trap v2c del codice.
Documentare queste distinzioni nelle scansioni senza dichiarare risolto
ogni avviso del pacchetto o ogni rischio applicativo.

Provare rifiuto anonimo/ruolo errato delle API sensibili, isolamento del
token tecnico, cambio badge e revoca con sessioni già aperte, scadenze/logout,
Origin e cookie. Al passaggio esclusivo verificare anche che le vecchie
rotte e gli header/PIN non consentano più accesso. Controllare TLS e
restrizioni HTTP reali, redazione dei log e protezione di backup/secret.
Le verifiche sintetiche già presenti non sostituiscono questi controlli
nel contesto di rilascio.
