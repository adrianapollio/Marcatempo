# Autenticazione SSO e collegamenti ERP

Aggiornato al **12 novembre 2026**. Supporto locale presente e disabilitato
per default; attivazione sui server non attestata. Il codice attuale
consente la coesistenza con login locale. L'obiettivo finale è un client
centrale, ruoli aziendali e accesso ordinario solo SSO, secondo la
[roadmap](ARCHITETTURA_E_ROADMAP.md).

## Funzionamento attuale

Il backend gestisce Authorization Code con PKCE S256, `state` monouso,
cookie del tentativo, nonce e validazione dei token (firma RS256, issuer,
audience, authorized party e scadenze). I token restano nel backend.
L'identità verificata passa dal servizio ERP e dalla proiezione locale:

```text
(issuer, sub) → appUserUuid → person_key → badge corrente
```

Il servizio ERP deve restituire `success: true` e `data` con `appUserUuid`,
`externalSubject` uguale al subject autenticato, `canonicalStatus: ACTIVE`,
`principalType: HUMAN` e `roleSnapshotValidUntil` valido. Le capability ERP
non concedono oggi privilegi Marcatempo: il codice usa `employees.is_admin`
e richiede persona attiva con badge corrente. Ruoli aziendali, ambiti e
accesso amministrativo senza badge restano da implementare.

Ogni richiesta autenticata ricontrolla collegamento, persona e badge.
Revoca/rettifica invalida la sessione. Le timbrature SSO non richiedono PIN;
il payload non può cambiare dipendente. Le scritture SSO richiedono l'Origin
esatto. Cookie distinti per fonte, host-only, HttpOnly, Secure, SameSite Lax.

La sessione scade alla prima scadenza fra ID token, access token, snapshot
dei ruoli e 12 ore applicative. Nessun refresh token/renewal automatico:
alla scadenza serve nuovo login. Logout locale e sessione Keycloak sono
distinti; il backchannel logout revoca le sessioni SSO interessate con
controllo dei replay. Un errore SSO non attiva un accesso PIN automatico.

Il [contratto auth](../api/openapi/marcatempo-auth-v1.yaml) è incorporato e
pubblicato a `GET /api/auth/openapi.yaml`. Le API ERP di export usano
[autenticazione tecnica distinta](API_INTEGRAZIONE.md).

## Provider, CA e ingresso ERP

Issuer previsto: `https://auth.brtnet.local/realms/BRT`, da verificare con
discovery TLS attendibile. Il controllo del 12 ottobre si fermò su
`x509: certificate signed by unknown authority`; non prova lo stato attuale.
La CA presentata allora era `keycloak-config-local-ca`.

Ottenere dal responsabile del provider il certificato pubblico CA in PEM e
verificarne provenienza/impronta. Non serve la chiave privata. Il bundle
deve coprire anche l'eventuale diversa CA del servizio identità ERP.
Non disabilitare TLS. Per il controllo in sola lettura:

```sh
go run ./cmd/oidc-check -issuer https://auth.brtnet.local/realms/BRT -ca /percorso/ca-aziendale.pem
```

Nell'immagine il binario è `/app/oidc_check`. Browser, backend e Keycloak
devono riconoscere i certificati dei rispettivi collegamenti; gli IP delle
callback devono essere coperti dai SAN del certificato del portale.

`OIDC_ERP_CANONICAL_CONTEXT_URL` deve indicare l'ingresso backend autorizzato
che espone `GET /me/canonical-context`. Il gateway ERP osservato in novembre
usa `auth_request` e cookie oauth2-proxy sulle rotte browser: la sua URL non
garantisce l'accesso bearer del client Marcatempo. Concordare l'ingresso con
l'owner ERP senza rimuovere l'autorizzazione del gateway.

## Client e configurazione

I template esistenti sono per le due installazioni precedenti alla fusione:

| Fonte | Client / portale |
|---|---|
| `napoli-prod` | [marcatempo-napoli-web](../deploy/keycloak/napoli-client.json), `https://192.168.1.254` |
| `ferrara-prod` | [marcatempo-ferrara-web](../deploy/keycloak/ferrara-client.json), `https://192.168.0.90` |

Sono esempi di transizione, non la configurazione del futuro centrale.
Entrambi usano client backend confidenziali, Standard Flow/PKCE, redirect
esatti e flussi password/implicit/service account disabilitati. Il mapper
audience `users-service` deve essere verificato con l'ERP effettivo.
Il client tecnico export è separato. Il futuro client centrale richiede
DNS, callback `/auth/oidc/callback` e backchannel logout
`/auth/oidc/backchannel-logout` propri e raggiungibili.

Valori pubblici nei file [Napoli](../deploy/keycloak/napoli.env.example) e
[Ferrara](../deploy/keycloak/ferrara.env.example). Configurare:

- `OIDC_ENVIRONMENT`, `OIDC_SOURCE_ID`, `OIDC_ISSUER_URL`: ambito della proiezione.
- `OIDC_CLIENT_ID`, `OIDC_REDIRECT_URL`, `OIDC_ERP_CANONICAL_CONTEXT_URL`.
- `OIDC_CLIENT_SECRET_PATH`, `OIDC_CA_CERT_PATH`: percorsi host dei file;
  l'overlay li monta come `OIDC_CLIENT_SECRET_FILE` e `OIDC_CA_CERT_FILE`.

Secret generati dal provider, separati per client e conservati fuori dal
repository; non copiarli nel browser, in comandi o log. L'overlay
[docker-compose.oidc.yml](../docker-compose.oidc.yml) attiva OIDC e cookie
Secure solo se aggiunto esplicitamente al Compose ordinario oppure host.

## Preparazione della proiezione identità

Prerequisiti: backup/prova su copia, schema persone/storico verificato e
`BADGE_HISTORY_MODE=active`. Il comando non migra le persone né cambia
automaticamente questa modalità.

Esempio per il futuro candidato centrale, con ambito da confermare, da
eseguire nella shell del contenitore della nuova immagine con il DB candidato
montato. Per avviare il solo tool da host vedere la [guida deploy](DEPLOYMENT_GUIDE.md).

```sh
/app/identity_links -operation migrate -db /app/data/attendance.db -environment prod -source-id marcatempo-prod -issuer https://auth.brtnet.local/realms/BRT
```

Richiede un file DB esistente; crea metadati qualificati, collegamenti,
indici e ricevute. L'avvio verifica lo schema ma non lo crea. Non applicare
questo source ID a una proiezione già qualificata per un'altra fonte:
riconciliazione e rigenerazione centrale sono parte della fusione.

Le decisioni provengono dall'owner identità ERP. Il
[manifest di esempio](../deploy/keycloak/identity-decisions.example.json)
è vuoto. Ogni decisione richiede `erpLinkUuid`, `personKey`, `appUserUuid`,
`version` positiva, `status` CONFIRMED/REVOKED, `confirmedByAppUserUuid`,
`confirmedAt` e `reason`, con ambiente/fonte/issuer corretti.

```sh
/app/identity_links -operation apply -db /app/data/attendance.db -environment prod -source-id marcatempo-prod -issuer https://auth.brtnet.local/realms/BRT -manifest /app/data/oidc/decisioni-confermate.json
```

La verifica del file non dimostra da sola l'autorità dell'abbinamento.
Il batch è atomico; consegne identiche sono idempotenti, versioni precedenti
non ripristinano revoche e versioni uguali con contenuto diverso sono respinte.
Conflitti fanno fallire il batch; prima/dopo e ricevuta sono nella transazione.
Le tabelle persona, badge, employees, alias e presenze restano invariate.
La consegna automatica ERP/registro/outbox resta da implementare.

## Attivazione, verifiche e ritorno

Solo dopo CA, issuer, client, ingresso ERP e mapping verificati, validare la
configurazione completa con gli stessi file ambiente del rilascio:

```sh
docker compose -f docker-compose.yml -f docker-compose.oidc.yml config --quiet
```

Per host usare `docker-compose.host.yml` come primo file. Questo controllo
non avvia servizi e non collauda provider, proxy o collegamenti.
Schema, configurazione o file locali secret/CA non validi con OIDC richiesto
bloccano l'intera applicazione prima dei worker Anviz. La discovery remota
è invece rinviata al tentativo di login: un provider irraggiungibile o un
errore TLS remoto impediscono SSO senza fermare l'acquisizione. L'API di
integrazione ha un diverso comportamento all'avvio, descritto nella roadmap.

I test locali coprono provider sintetici, errori token/callback, revoche,
isolamento sessioni, Origin e proiezioni atomiche. Le precedenti verifiche
non attestano build immagine, prova nginx/container o collegamento al realm
aziendale. Collaudare login/logout, rinnovo tramite nuovo accesso, permessi,
revoche e badge con utenti collegati sul dataset di prova.

Il ritorno a un'immagine compatibile con lo schema additivo conserva nuove
tabelle e ricevute; non cancellarle per il normale rollback. Disabilitare
l'overlay OIDC ripristina il flusso locale ancora presente, ma non risolve
automaticamente eventuali rettifiche di dati o permessi. Per il passaggio
finale a SSO esclusivo seguire roadmap e controlli di sicurezza.
