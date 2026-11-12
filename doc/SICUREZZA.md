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
| Dipendenze browser | Flatpickr, jsPDF e AutoTable arrivano da CDN senza SRI; valutare versioni fissate e asset locali/SRI. Evitare caricamenti duplicati. |
| Login e HTTP | Nei percorsi esaminati non risulta un limite applicativo ai tentativi di login né una policy uniforme di header di sicurezza; progettare e collaudare limiti/header compatibili con i portali. |
| Dati e segreti | Runtime, backup, `.env`, CA/chiavi e release locali sono esclusi dai sorgenti. Permessi host, accesso ai backup e restrizione dell'upstream HTTP vanno verificati sul server, soprattutto con rete host. |

Il precedente documento conteneva anche una proposta con token OIDC nel
browser e collegamento diretto al badge: è superata dal flusso backend e
dalla persona stabile. La [roadmap](ARCHITETTURA_E_ROADMAP.md) è il riferimento
per priorità e passaggio a SSO; la [guida SSO](AUTENTICAZIONE_SSO.md) descrive
la configurazione presente.

## Verifiche prima del rilascio

Provare rifiuto anonimo/ruolo errato delle API sensibili, isolamento del
token tecnico, cambio badge e revoca con sessioni già aperte, scadenze/logout,
Origin e cookie. Al passaggio esclusivo verificare anche che le vecchie
rotte e gli header/PIN non consentano più accesso. Controllare TLS e
restrizioni HTTP reali, redazione dei log e protezione di backup/secret.
Le verifiche sintetiche già presenti non sostituiscono questi controlli
nel contesto di rilascio.
