from pathlib import Path
import json, re, html, hashlib, zipfile
from docx import Document
from docx.shared import Cm, Pt, RGBColor
from docx.oxml import OxmlElement
from docx.oxml.ns import qn

ROOT=Path(__file__).resolve().parents[1]
summary=json.loads((ROOT/'_work/cleanup_summary.json').read_text(encoding='utf-8'))
manifest=json.loads((ROOT/'_work/source_manifest.json').read_text(encoding='utf-8'))
doc=Document()
sec=doc.sections[0]
sec.page_width=Cm(21);sec.page_height=Cm(29.7)
sec.top_margin=Cm(1.8);sec.bottom_margin=Cm(1.8)
sec.left_margin=Cm(1.9);sec.right_margin=Cm(1.9)
sec.footer_distance=Cm(.8)
styles=doc.styles
for sty in ('Normal','Body Text','List Bullet','List Number'):
    s=styles[sty];s.font.name='Arial';s.font.size=Pt(10.2)
    s.paragraph_format.space_after=Pt(6)
    s.paragraph_format.line_spacing=1.06
for sty,size in [('Title',25),('Subtitle',11),('Heading 1',16),('Heading 2',11.5)]:
    s=styles[sty];s.font.name='Arial';s.font.size=Pt(size)
    s.font.color.rgb=RGBColor(0,0,0) if sty=='Title' else RGBColor.from_string('243B53')
    s.paragraph_format.space_before=Pt(10 if sty=='Heading 2' else 0)
    s.paragraph_format.space_after=Pt(8)
    s.paragraph_format.keep_with_next=True
code_style=styles.add_style('Codice guida',1)
code_style.font.name='Consolas';code_style.font.size=Pt(8.7)
code_style.paragraph_format.space_before=Pt(4);code_style.paragraph_format.space_after=Pt(8)
code_style.paragraph_format.line_spacing=1.0
code_style.paragraph_format.left_indent=Cm(.15)
code_style.paragraph_format.right_indent=Cm(.15)
code_style.paragraph_format.keep_together=False
footer=sec.footer.paragraphs[0]
footer.paragraph_format.space_before=Pt(0)
run=footer.add_run('Marcatempo  |  Guida aggiornamenti  |  23 novembre 2026     Pagina ')
run.font.name='Arial';run.font.size=Pt(8);run.font.color.rgb=RGBColor.from_string('5B6573')
field=OxmlElement('w:fldSimple');field.set(qn('w:instr'),'PAGE');footer._p.append(field)
doc.core_properties.title='Guida agli aggiornamenti di Marcatempo a Napoli e Ferrara'
doc.core_properties.subject='Procedura comune di rilascio e bonifica delle history'
doc.core_properties.author=''
doc.core_properties.keywords='Marcatempo Napoli Ferrara Docker Alpine aggiornamenti'

blocks=[]
def p(text,style=None):
    doc.add_paragraph(text,style)
    blocks.append(('p',text))
def bullet(text):
    doc.add_paragraph(text,'List Bullet');blocks.append(('li',text))
def h2(text):
    doc.add_heading(text,2);blocks.append(('h2',text))
def page(title,first=False):
    if not first:doc.add_page_break()
    doc.add_heading(title,1);blocks.append(('h1',title))
def code(text):
    para=doc.add_paragraph(text.strip(),'Codice guida')
    shade=OxmlElement('w:shd');shade.set(qn('w:fill'),'F3F5F7');para._p.get_or_add_pPr().append(shade)
    blocks.append(('pre',text.strip()))
def table(headers,rows,widths=None):
    t=doc.add_table(rows=1, cols=len(headers));t.style='Table Grid';t.autofit=False
    if widths:
        for c,w in zip(t.columns,widths):c.width=Cm(w)
    for c,text in zip(t.rows[0].cells,headers):c.text=text
    repeat=OxmlElement('w:tblHeader');t.rows[0]._tr.get_or_add_trPr().append(repeat)
    for cell in t.rows[0].cells:
        sh=OxmlElement('w:shd');sh.set(qn('w:fill'),'E8EDF2');cell._tc.get_or_add_tcPr().append(sh)
        for r in cell.paragraphs[0].runs:r.bold=True
    for row in rows:
        for c,text in zip(t.add_row().cells,row):c.text=str(text)
    for row in t.rows:
        cant=OxmlElement('w:cantSplit');row._tr.get_or_add_trPr().append(cant)
        if widths:
            for cell,w in zip(row.cells,widths):cell.width=Cm(w)
        for cell in row.cells:
            for para in cell.paragraphs:
                para.paragraph_format.space_after=Pt(4)
                para.paragraph_format.line_spacing=1.0
                for r in para.runs:r.font.name='Arial';r.font.size=Pt(9)
    blocks.append(('table',(headers,rows)))

doc.add_paragraph('Guida agli aggiornamenti di Marcatempo','Title')
doc.add_paragraph('Napoli e Ferrara\nProcedura comune e bonifica delle history\n23 novembre 2026','Subtitle')
blocks.append(('title','Guida agli aggiornamenti di Marcatempo'))
blocks.append(('p','Napoli e Ferrara · Procedura comune e bonifica delle history · 23 novembre 2026'))
h2('La procedura che proponiamo')
p('Possiamo usare lo stesso metodo di aggiornamento per entrambe le sedi: identificare il contesto, preparare una release precisa, conservare immagini e configurazione precedenti, copiare i dati con tutti i writer fermi, attivare il candidato e accettarlo soltanto dopo le verifiche. Directory, file Compose, rete, certificati e parametri dei device restano nel profilo della singola sede.')
p('La parte finale delle history mostra già una convergenza: entrambe caricano il pacchetto di sicurezza del 19 novembre 2026 e ricreano i servizi senza build e senza pull. Questo è il modello più adatto da rendere ripetibile. Le history documentano comandi digitati e alcuni output; gli esiti non riportati devono essere verificati sul server prima del prossimo intervento.')
h2('Quali aggiornamenti distinguiamo')
table(['Intervento','Metodo'],[
    ('Marcatempo e proxy Nginx','Release applicativa con immagini identificate e piano di ripristino.'),
    ('Alpine Docker e avvio','Manutenzione dell’host con simulazione, recupero da console e possibile riavvio.'),
    ('Badge presenze alias e import','Migrazione dati dedicata con approvazione, backup e verifica del risultato.'),
    ('Sorgenti e strumenti','Allineamento separato; non cambia da solo l’immagine già in esecuzione.')
],[5,12.2])
h2('Come usare il materiale')
p('La guida descrive decisioni e controlli. Comandi_procedura_comune.txt contiene i blocchi F0–F5, il ripristino R e l’inventario OS. I repertori bonificati sono materiale storico annotato, non script. Registro_bonifica.csv consente di risalire a ogni riga delle due fonti; gli originali rimangono intatti.')
p('Un rilascio applicativo non deve includere automaticamente modifiche ai badge, pulizie Docker globali, cambi di rete o aggiornamenti del bootloader.')

page('Differenze fra le due sedi')
p('Conserviamo le differenze che descrivono l’installazione e rendiamo comune la procedura. H indica il numero della history; in questi estratti la riga fisica del file è H + 1. I riferimenti sono verificabili nel registro allegato.')
table(['Aspetto','Napoli','Ferrara'],[
    ('Nome host storico','APPLIANCE nei prompt. Non è una verifica del nome attuale.','DOCKER-SRV04 anche in output esplicito, H463–478.'),
    ('Directory di lavoro','/root/marcatempo in minuscolo, H3653 e H3681.','/root/Marcatempo con M maiuscola, H552 e H576.'),
    ('File Compose finale','docker-compose.yml, H3653–3692.','docker-compose.host.yml, H552–587.'),
    ('Ambiente','In passato .env e .env.napoli alternati; poi copia in .env, H2874–2888.','Prevalentemente .env esplicito, H108–129. Il file effettivo resta da confermare.'),
    ('Dati','runtime/data usato nella copia prima del rilascio, H3690. Il mount attivo va letto da inspect.','Output H477: /root/Marcatempo/runtime/data → /app/data.'),
    ('Proxy e rete','Comandi con upstream http://marcatempo:8080 e relativo test, H2679 e H3332–3334: indicazione di rete Compose.','File host e test su 127.0.0.1:8080, H267–321. Output di NetworkMode non allegato: da confermare.'),
    ('Certificati','runtime/certs nei comandi di migrazione; verificare il mount finale e l’hostname TLS.','Output H478: runtime/certs → /etc/nginx/certs e nginx.host.conf → /etc/nginx/nginx.conf.'),
    ('Avvio host','Output UEFI con percorso fallback BOOTX64.EFI, H3536–3548; interventi GRUB H3635–3641.','Comandi per rilevare BIOS/UEFI e hypervisor, ma senza esiti sufficienti a stabilire lo stesso modello di Napoli.'),
    ('CLI Compose','Compaiono sia docker compose sia docker-compose.','Compaiono entrambe le forme. Il nome con trattino non prova che la versione sia V1.'),
    ('Release applicativa finale','Caricamento delle immagini 20261119-security, H3654–3693.','Stesso pacchetto e stessi tag, H553–588.')
],[3.1,7.05,7.05])
p('Su Linux la maiuscola nel percorso conta. Non rinominiamo cartelle per uniformità: impostiamo percorsi assoluti e lo stesso nome di progetto Compose già in uso. Un modello bridge non può adottare automaticamente l’upstream localhost del modello host, o viceversa. [S1–S3]')

page('Che cosa abbiamo bonificato')
p('Le fonti contengono 3.733 righe Napoli e 628 Ferrara, per un totale di 4.361. Il nome “Novembre” descrive gli estratti ricevuti: nei contenuti compaiono anche log e operazioni riferiti a marzo, aprile e luglio. L’ordine H non assegna una data certa a ogni comando.')
table(['Esito della riga originale','Napoli','Ferrara'],[
    ('Comando conservato',summary['Napoli']['decisions'].get('CONSERVATO',0),summary['Ferrara']['decisions'].get('CONSERVATO',0)),
    ('Continuazione riunita a un comando',summary['Napoli']['decisions'].get('CONTINUAZIONE',0),summary['Ferrara']['decisions'].get('CONTINUAZIONE',0)),
    ('Ripetizione testuale accorpata',summary['Napoli']['decisions'].get('ACCORPATO',0),summary['Ferrara']['decisions'].get('ACCORPATO',0)),
    ('Esclusa dal repertorio',summary['Napoli']['decisions'].get('ESCLUSO',0),summary['Ferrara']['decisions'].get('ESCLUSO',0)),
],[10.2,3.5,3.5])
p('Il repertorio accorpa solo testi uguali e riunisce continuazioni lessicali riconoscibili. Non inventa parti mancanti, non cambia parametri e non attesta l’esecuzione. I frammenti ambigui restano nel registro con un motivo di esclusione. I nomi delle CLI sono conservati come nelle fonti.')
h2('Esempi che richiedono una correzione o una separazione')
bullet('Errori di sintassi: docker compuse, docker log, up- d e marcatempo. con il punto finale. Esempi Napoli H82, H102, H2733 e H3383; Ferrara H144 omette la d iniziale di docker.')
bullet('Comandi Windows in shell Linux: Copy-Item a Napoli H1004 e Select-String a H2656. Non sono ricette utilizzabili su Alpine.')
bullet('Contaminazioni fra sedi: Napoli H3294–3304 contiene percorso, file host e messaggio “FERRARA RAGGIUNGIBILE”; Ferrara H362–370 contiene percorso minuscolo e un CSV nominato Napoli.')
bullet('Rischi per i dati: cancellazioni del database e dei file WAL/shm, chmod 666 e prune globali. Sono segnalati e tenuti fuori dal percorso di update, senza trasformarli in comandi corretti.')
bullet('Output e sorgenti incollati: lunghi log e un blocco di codice Go a Napoli H2005–2561. Il codice riguarda ricostruzioni dei dati e non è una procedura di rilascio.')
bullet('Informazioni personali: log con PIN, numeri di badge, nomi e timbrature non sono ripubblicati nei repertori. Il registro omette il contenuto delle operazioni sui dati del personale, conservandone categoria e riferimento.')
p('Un’esclusione dal repertorio non cancella la fonte: il registro riporta sede, H, riga fisica, decisione, motivo, gruppo e impronta della riga originale. I messaggi di output non diventano comandi e una ripetizione non viene interpretata come retry riuscito.')

page('Il percorso comune di aggiornamento')
p('Usiamo una release identificata da manifest, checksum attesi, immagini e compatibilità dello schema dati. La stessa release può essere distribuita a entrambe le sedi; ciascun server mantiene la propria configurazione. Il pacchetto comune osservato nelle history è un precedente storico, non una scelta automatica per il prossimo intervento.')
table(['Fase','Che cosa facciamo','Condizione per proseguire'],[
    ('F0 Identificazione','Confermiamo sede, root, progetto Compose, env, rete, mount e versione degli strumenti.','Nessuna ambiguità su server, dati attivi o configurazione.'),
    ('F1 Conservazione','Apriamo una cartella privata di change e salviamo configurazioni, Image ID, immagini e stato iniziale.','La vecchia versione può essere richiamata con riferimenti esatti.'),
    ('F2 Candidato','Verifichiamo il pacchetto, carichiamo le immagini e controlliamo il Compose risolto con override immagini.','Immagini e architettura corrette; differenze limitate al cambio previsto.'),
    ('F3 Dati','Entriamo in manutenzione, fermiamo i writer e copiamo l’intera directory persistente.','Backup leggibile, verificato e coerente; piano dati/schema definito.'),
    ('F4 Attivazione','Ricreiamo i servizi con il candidato senza build e senza pull.','Image ID corretti, processi stabili e configurazione Nginx valida.'),
    ('F5 Accettazione','Verifichiamo rete interna, HTTPS, accessi, presenze, report e attività di fondo.','Controlli obbligatori superati e accettazione registrata.'),
    ('R Ripristino','Se il candidato non è accettato, ripristiniamo il contesto precedente secondo la compatibilità dati.','Servizio nuovamente verificato; scritture successive gestite esplicitamente.')
],[3.3,7.3,6.6])
h2('Perché non basta pull seguito da up')
p('Il tag latest può cambiare, una build eseguita sul server può produrre un artefatto diverso da quello collaudato e un up senza file espliciti può usare la rete sbagliata. Le history mostrano tutti questi percorsi. La proposta comune privilegia immagini precompilate approvate, con tag di rilascio e Image ID o digest attesi. Il caricamento offline deve verificare il pacchetto prima di Docker load. [S1, S4]')
p('Non usiamo down come passaggio normale: fermare e ricreare i servizi è sufficiente nel contesto verificato e preserva la rete di progetto. Un down o un cambio di rete richiedono una motivazione separata. Anche l’aggiornamento del solo proxy deve conservare e ricontrollare l’applicazione.')

page('Profilo e controlli prima del fermo')
p('Compiliamo una scheda per sede e la conserviamo con il registro del rilascio. Il comando Compose deve ricevere sempre root di progetto, nome di progetto esistente, file env e file di configurazione. Il nome di progetto va letto dalle etichette dei container: non ne introduciamo uno nuovo durante l’update.')
table(['Parametro','Valore o controllo richiesto'],[
    ('Sede e hostname','Napoli / Ferrara; verificare hostname e destinazione della sessione SSH.'),
    ('Root e Compose','Percorsi della tabella sedi, rispettando maiuscole e minuscole.'),
    ('Progetto e file attivi','Nome dalle label; file base ed eventuale override immagini dal registro precedente.'),
    ('Env governato','Percorso assoluto e valori approvati; a Napoli risolvere .env contro .env.napoli.'),
    ('Persistenza','Mount reale di /app/data, attendance.db non vuoto e tutti gli altri mount persistenti.'),
    ('Rete e HTTPS','NetworkMode di entrambi i container, upstream, nome DNS, CA e URL esterno.'),
    ('Candidato e ritorno','Manifest della release, architettura, schema compatibile e versione di ritorno esatta.'),
],[4.5,12.7])
code('''docker inspect --format '{{.Name}} rete={{.HostConfig.NetworkMode}}' \\
  marcatempo_app marcatempo_proxy
docker inspect --format '{{range .Mounts}}{{.Type}}:{{.Source}} -> {{.Destination}}; {{end}}' \\
  marcatempo_app
docker inspect -f '{{index .Config.Labels "com.docker.compose.project"}}' \\
  marcatempo_app''')
p('F0 nel file comandi costruisce la funzione mt_dc per mantenere questi argomenti costanti. Se manca un container, una label o il mount atteso, ci fermiamo: non creiamo cartelle vuote e non scegliamo una copia alternativa del database in base al nome o alla dimensione.')
h2('Ambiente senza ambiguità')
p('Un’assegnazione ANVIZ_SYNC_ENABLED=false digitata da sola non modifica .env e non garantisce il valore nel container. Un export può invece prevalere sull’interpolazione Compose. Usiamo il file governato in una sessione pulita e confrontiamo il risultato risolto; non copiamo automaticamente device, alias o modalità badge dall’altra sede. I dump completi di env e inspect restano privati. [S2]')
p('La baseline proposta è Compose V2 con le opzioni necessarie. docker-compose può essere anche una versione V2 standalone: lo verifichiamo con version e con le opzioni disponibili, senza dedurlo dal trattino.')

page('Preparazione della release e dei backup')
h2('Prima del fermo')
p('F1 crea una cartella privata fuori dal progetto. Conserviamo il Compose originale, l’eventuale override immagini già attivo, env, configurazioni Nginx e l’inventario dei container. Assegniamo tag locali di rollback agli Image ID realmente in esecuzione e salviamo le immagini prima di caricare il nuovo pacchetto. Non usiamo “l’ultima immagine” come criterio di ritorno.')
p('F2 controlla il checksum atteso ricevuto da una fonte fidata. Un semplice sha256sum dell’archivio produce un’impronta, ma senza confronto non ne verifica l’autenticità. Le history Ferrara H553 e Napoli H3656–3658 mostrano questa differenza. Un file checksum arrivato nello stesso canale compromesso non garantisce da solo la provenienza.')
p('Estraiamo i due membri immagine in file temporanei e poi eseguiamo docker image load. Evitiamo la pipeline tar | docker load, perché set -e, senza pipefail, non garantisce di intercettare il fallimento del primo comando. Confrontiamo Image ID, sistema operativo e architettura con il manifest.')
h2('Un override limitato alle immagini')
code('''services:
  marcatempo:
    image: 'riferimento_app_approvato'
  nginx:
    image: 'riferimento_proxy_approvato' ''')
p('Questo è un esempio di struttura, non un file pronto. Il file comandi genera l’override con i riferimenti compilati. Validiamo base più override con project-directory esplicita e confrontiamo i Compose risolti: rete, mount, porte, certificati e parametri di sede devono restare quelli approvati.')
p('Dopo l’accettazione, base più nuovo override diventano la combinazione operativa registrata. Ogni successivo comando deve usare quella combinazione. Nel profilo del prossimo update il nuovo override immagini sostituisce quello precedente; non si accumulano livelli di override di sole immagini. Altri override o profili richiedono una revisione del profilo operativo.')
h2('Copia coerente nella finestra di manutenzione')
p('F3 ferma proxy, applicazione e ogni altro writer sullo stesso archivio. Confermiamo che i processi siano fermi, copiamo tutta la directory dati e includiamo gli eventuali file -wal e -shm. Verifichiamo l’archivio e una seconda copia SQLite con PRAGMA quick_check, che deve restituire ok. Le letture di controllo non devono alterare il backup conservato. [S5]')
p('Salviamo anche certificati e altri mount persistenti rilevati nell’inventario. docker export non include i dati dei volumi e non sostituisce questa copia. Un backup applicativo non è un’immagine ripristinabile dell’intero host. [S6]')

page('Attivazione e accettazione del rilascio')
p('Eseguiamo F4 soltanto quando candidato, configurazione e backup hanno superato i controlli. I comandi sono riferiti alla funzione mt_dc definita in F0 e alla cartella esatta del change.')
code('''mt_dc -f "$MT_CHANGE/compose.release.yml" up -d \\
  --no-build --pull never --force-recreate marcatempo nginx
docker exec marcatempo_proxy nginx -t
docker inspect --format '{{.Name}} {{.Image}} {{.State.Status}} restart={{.RestartCount}}' \\
  marcatempo_app marcatempo_proxy''')
p('Non ricompiliamo il programma e non recuperiamo immagini diverse durante l’attivazione. Running o il successo di up indicano soltanto lo stato dei processi. Confrontiamo gli Image ID realmente avviati e leggiamo i log della nuova partenza, cercando errori SQLite, migrazioni fallite, restart loop e problemi del proxy. [S1]')
h2('Controlli di rete che restano specifici')
table(['Sede','Controllo interno condizionato alla rete confermata'],[
    ('Napoli','Dal proxy verso http://marcatempo:8080/ soltanto se i servizi condividono una rete Compose con quel nome DNS.'),
    ('Ferrara','Dall’host verso http://127.0.0.1:8080/ soltanto se l’applicazione usa effettivamente la rete host.')
],[3,14.2])
p('Questi test non sostituiscono il controllo dell’indirizzo HTTPS usato dagli operatori. Verifichiamo certificato, hostname, CA e risposta attesa. Non accettiamo un test con curl -k o wget --no-check-certificate come prova di TLS corretto. Le fonti non dimostrano l’esistenza di un endpoint /health.')
h2('Il collaudo che consente di chiudere il change')
bullet('Accesso con un profilo autorizzato e corretta visibilità delle funzioni previste.')
bullet('Consultazione delle presenze su un periodo noto e generazione di un report di confronto.')
bullet('Dati e parametri della sede preservati: device, alias, modalità badge, sincronizzazioni e fuso orario.')
bullet('Nginx valido, assenza di errori applicativi e connessione ai device corretti senza import manuali di riparazione.')
bullet('Backup e attività pianificate attivi secondo il profilo della sede; prova di ripristino programmata separatamente.')
p('Registriamo release, Image ID, profilo Compose, backup, esiti e responsabile dell’accettazione. Una verifica obbligatoria fallita lascia il rilascio non accettato. La risposta prevista a una pagina protetta può essere un redirect o un diniego: va definita nel collaudo, senza trattare qualunque HTTP 200 come successo.')

page('Ripristino e gestione di un insuccesso')
p('Il piano di ritorno si decide prima dell’avvio del candidato. Le history conservano immagini e file env, ma mostrano anche selezioni basate su ls/head e tag latest: non le adottiamo come metodo comune. Il ripristino deve riferire la stessa cartella di change e gli Image ID salvati in F1.')
table(['Situazione','Azione'],[
    ('Errore prima di F3','Non cambiare i servizi. Conservare l’evidenza e correggere il candidato fuori dalla finestra di fermo.'),
    ('Errore durante la copia','Restare in manutenzione. Verificare quali servizi erano inizialmente attivi e decidere esplicitamente il riavvio della versione precedente.'),
    ('Candidato avviato e schema compatibile','Bloccare i writer, conservare evidenze e dati correnti; ripristinare immagini e configurazione precedenti con i riferimenti esatti.'),
    ('Schema incompatibile o migrazione parziale','Non avviare la vecchia app sul nuovo database. Valutare ripristino della copia coerente o recupero guidato dei dati.'),
    ('Nuove scritture da preservare','Quarantena della copia corrente e decisione sulle scritture da recuperare. Tornare al backup può perdere le operazioni successive al cambio.')
],[6.2,11])
p('Fase R nel file comandi conserva il metodo di selezione del contesto e ripristina immagini e configurazioni. Il ripristino dei dati resta un passaggio esplicito: non include cancellazioni automatiche né combinazioni fra database vecchio e WAL/shm della versione fallita.')
code('''mt_dc -f "$MT_CHANGE/compose.rollback.yml" config -q
mt_dc -f "$MT_CHANGE/compose.rollback.yml" up -d \\
  --no-build --pull never --force-recreate marcatempo nginx''')
p('Prima di questi comandi devono essere risolti compatibilità dello schema, eventuale ripristino dati e conservazione delle nuove scritture. Per i bind verificati si conserva la directory corrente con un nome nuovo e si ricopia il backup allo stesso percorso con proprietario e permessi corretti. Per named volume o mount diversi serve un piano specifico.')
h2('Perché evitiamo il riavvio automatico indiscriminato')
p('Nei blocchi finali delle history una trap riavvia i container che risultavano attivi prima del cambio. È un aiuto durante una semplice copia, ma dopo la sostituzione della configurazione può riavviare anche un candidato fallito e confondere l’esito. La proposta separa il recupero della copia dall’attivazione del candidato; nessuna trap dichiara riuscito un rilascio.')
p('Dopo il ritorno ripetiamo F4 e F5 e registriamo la combinazione Compose di rollback come attiva. La prova di integrità di un archivio non sostituisce il collaudo di un ripristino completo.')

page('Aggiornamenti Alpine Docker e avvio')
p('L’aggiornamento dell’host è un change separato dall’applicazione. Richiede un recupero dell’intera macchina verificabile, accesso da console, controllo della connettività di gestione e una finestra con riavvio. Il backup di Marcatempo non basta a recuperare kernel, rete o bootloader.')
h2('Aggiornare i pacchetti nella stessa release')
code('''cat /etc/alpine-release
uname -r
uname -m
cat /etc/apk/repositories
df -h / /boot
sshd -t
apk update
apk upgrade --simulate''')
p('Controlliamo gli indici main/community e la simulazione prima del lotto di patch. apk update aggiorna gli indici; apk add --upgrade apk-tools modifica già il sistema, anche se è concatenato a un successivo --simulate. Dopo il lotto autorizzato e il riavvio verifichiamo kernel, SSH, rete, Docker, Compose e il collaudo applicativo F4–F5. [S7]')
h2('Passare a una release Alpine diversa')
p('Le history contengono il cambio dei repository da v3.23 a v3.24 e apk upgrade --available. Lo trattiamo come aggiornamento di release, non come normale patching. Occorrono note ufficiali della destinazione, repository coerenti, inventario di pacchetti/servizi, spazio e verifica dell’avvio. Il numero 3.24 presente nelle fonti non viene assunto come destinazione obbligatoria del prossimo intervento. [S7]')
table(['Punto specifico','Come lo trattiamo'],[
    ('Napoli UEFI e fallback','Le fonti mostrano /boot/efi e BOOTX64.EFI. Il comando GRUB e la copia del loader fallback richiedono il piano della macchina, inclusi mount EFI e Secure Boot.'),
    ('Ferrara avvio da confermare','Sono presenti interrogazioni BIOS/UEFI e hypervisor senza risultati completi. Non copiamo i comandi di installazione GRUB di Napoli.'),
    ('Repository','La sed storica cerca esattamente URL http v3.23; può non agire su configurazioni già https o su altri mirror. Verificare il file risultante, non solo l’exit code.'),
    ('Firewall e accesso remoto','Conservare configurazione e regole; verificare Docker, rete host/bridge e raggiungibilità dei device dopo il riavvio.')
],[5.2,12])
p('Non replichiamo automaticamente grub-install, grub-mkconfig, copie di bootx64.efi o cambi dei repository. La parte comune è il metodo di inventario, backup, simulazione e controllo dopo il riavvio; la gestione del boot resta specifica.')

page('Sorgenti dati e manutenzioni da separare')
h2('Sorgenti e strumenti del rilascio')
p('Dopo il rilascio le due history allineano i sorgenti dal pacchetto sorgenti-strumenti, conservando hash dei file di sede prima e dopo la copia: Napoli H3695–3720 e Ferrara H590–615. Manteniamo questo controllo, ma l’allineamento dei sorgenti non aggiorna da solo il container in esecuzione.')
bullet('Verificare prima checksum e inventario dell’archivio, inclusi percorsi assoluti, .. e link; estrarre in staging, fuori dalla directory operativa.')
bullet('Conservare i sorgenti precedenti e definire esplicitamente i file che il payload può sostituire. Non copiare in blocco runtime, dati, certificati, .env o file locali di rete.')
bullet('Confrontare i checksum del payload con la destinazione e quelli della configurazione locale prima/dopo. Considerare anche i file obsoleti: cp -R sovrascrive o aggiunge, ma non dimostra una sincronizzazione esatta.')
bullet('Registrare release e provenienza del pacchetto. Una copia di sorgenti può lasciare .git riferito a un commit diverso: il solo git status o git pull successivo non certifica l’artefatto installato.')
h2('Build dal repository come percorso distinto')
p('git pull --ff-only limita il modo in cui avanza il branch, ma non sceglie una release collaudata né garantisce il risultato della build. Se serve una build, usare un commit approvato, toolchain e immagini base fissate, prove e artefatti con manifest. Eseguirla in un ambiente controllato e distribuire il medesimo candidato alle sedi. Evitare rebuild sul server dopo un caricamento offline: si potrebbe rimpiazzare l’immagine appena verificata.')
h2('Interventi sui dati del personale')
p('Migrazioni badge, passaggi off/shadow/active, alias dipendenti, riparazioni DST, inserimenti di presenze e SQL diretti sono procedure di dominio distinte. Anche quando richiedono un nuovo programma, il piano dati deve indicare attore, motivo, input approvato, dry-run, backup, verifica e recupero. Non diventano passaggi fissi del rilascio comune.')
h2('Attività infrastrutturali e pulizia')
p('L’account SFTP e il cron di esportazione backup presenti solo nella history Napoli richiedono una guida dedicata. Non vanno ricreati su Ferrara per analogia. Non inseriamo prune globali, cancellazioni del database/WAL, chmod 666, disabilitazioni TLS o modifiche SSH per numero di riga nella procedura ordinaria.')
p('La pulizia di vecchie immagini e backup avviene solo dopo accettazione, periodo di conservazione e prova di ritorno previsti. Prima si completa e si protegge il backup esterno alla macchina, che può contenere dati del personale, certificati e segreti.')

page('Verifiche residue e riferimenti')
h2('Da chiudere sul server prima del primo uso')
bullet('Confermare hostname/IP di gestione, root esatta e insieme dei file Compose attivi, incluso il nome di progetto dalle label.')
bullet('Confermare env effettivo e parametri approvati della sede; a Napoli eliminare l’ambiguità operativa .env / .env.napoli senza cambiare automaticamente i valori.')
bullet('Inventariare tutti i mount e i writer, rete dei due container, upstream Nginx e percorso HTTPS con CA attendibile.')
bullet('Scegliere la release approvata, verificarne manifest e architettura, dichiarare compatibilità dello schema e piano di ritorno dei dati.')
bullet('Confermare versione e opzioni Compose, stato dei servizi al boot, capacità disco e destinazione protetta della copia esterna.')
bullet('Per Alpine, confermare release installata, release obiettivo, hardware o VM, bootloader, EFI/Secure Boot e console di recupero.')
h2('Registro minimo per ogni intervento')
p('Sede e operatore; inizio/fine con fuso orario; hostname; file e progetto Compose; release, checksum e Image ID prima/dopo; dati e configurazioni salvati; posizione del backup; esiti tecnici e funzionali; eventuali anomalie; decisione di accettazione o ripristino; combinazione di file operativa dopo il change.')
h2('Fonti tecniche ufficiali')
refs=[
 ('S1','Docker Compose up e opzioni di attivazione','https://docs.docker.com/reference/cli/docker/compose/up/'),
 ('S2','Docker Compose interpolazione delle variabili','https://docs.docker.com/compose/how-tos/environment-variables/variable-interpolation/'),
 ('S3','Docker Compose reti e risoluzione dei nomi','https://docs.docker.com/compose/how-tos/networking/'),
 ('S4','Docker Compose parametri di progetto e file','https://docs.docker.com/reference/cli/docker/compose/'),
 ('S5','SQLite backup e copie durante le transazioni','https://www.sqlite.org/howtocorrupt.html'),
 ('S6','Docker export e dati dei volumi esclusi','https://docs.docker.com/reference/cli/docker/container/export/'),
 ('S7','Alpine Package Keeper e aggiornamento dei pacchetti','https://docs.alpinelinux.org/user-handbook/0.1a/Working/apk.html'),
]
for label,title,url in refs:
    para=doc.add_paragraph()
    para.paragraph_format.space_after=Pt(4)
    run=para.add_run(f'[{label}] {title}\n{url}');run.font.size=Pt(8.3)
    blocks.append(('p',f'[{label}] {title}\n{url}'))
p('Consultazione tecnica del 23 novembre 2026. I riferimenti supportano il comportamento degli strumenti; i dettagli di installazione provengono dalle due history. Le impronte delle fonti e la descrizione dei file consegnati sono in Manifest_fonti_e_consegna.txt.')

dest=ROOT/'Guida_aggiornamenti_Marcatempo_Napoli_Ferrara.docx'
for s in doc.styles:
    if s.name in ('Title','Subtitle'):
        for node in list(s.element.iter(qn('w:pBdr'))):node.getparent().remove(node)
        for node in list(s.element.iter(qn('w:u'))):node.getparent().remove(node)
for para in doc.paragraphs[:3]:
    for node in list(para._p.iter(qn('w:pBdr'))):node.getparent().remove(node)
    borders=OxmlElement('w:pBdr')
    for side in ('top','left','bottom','right','between'):
        border=OxmlElement('w:'+side);border.set(qn('w:val'),'nil');borders.append(border)
    para._p.get_or_add_pPr().append(borders)
doc.save(dest)

# Copia HTML leggera per consultazione offline; stesso contenuto del Word.
html_parts=['<!doctype html><html lang="it"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Guida aggiornamenti Marcatempo</title><style>body{font:16px/1.5 Arial,sans-serif;color:#17212b;max-width:1000px;margin:36px auto;padding:0 24px}h1{margin-top:48px;line-height:1.2}h2{margin-top:28px;font-size:21px}pre{background:#f3f5f7;padding:14px;white-space:pre-wrap;overflow-wrap:anywhere;font:13px/1.5 Consolas,monospace}table{border-collapse:collapse;width:100%;font-size:14px}th,td{border:1px solid #c8d0d8;padding:10px;text-align:left;vertical-align:top}th{background:#e8edf2}li{margin:8px 0}a{color:#194f80} @media print{body{margin:0;font-size:10pt}h1{break-before:page}table,pre{font-size:9pt}tr{break-inside:avoid}}</style><body>']
for kind,value in blocks:
    if kind=='title':html_parts.append(f'<h1 style="break-before:auto">{html.escape(value)}</h1>')
    elif kind in ('p','h1','h2','li'):
        tag=kind
        text=html.escape(value).replace('\n','<br>')
        if kind=='li':html_parts.append(f'<ul><li>{text}</li></ul>')
        else:html_parts.append(f'<{tag}>{text}</{tag}>')
    elif kind=='pre':html_parts.append('<pre>'+html.escape(value)+'</pre>')
    elif kind=='table':
        headers,rows=value
        html_parts.append('<table><thead><tr>'+''.join('<th>'+html.escape(str(x))+'</th>' for x in headers)+'</tr></thead><tbody>')
        for row in rows:html_parts.append('<tr>'+''.join('<td>'+html.escape(str(x))+'</td>' for x in row)+'</tr>')
        html_parts.append('</tbody></table>')
html_parts.append('</body></html>')
(ROOT/'Guida_aggiornamenti_Marcatempo.html').write_text('\n'.join(html_parts),encoding='utf-8')

intro=['FONTI E FILE CONSEGNATI','Revisione 23 novembre 2026','',
       'Originali letti in sola lettura dalla cartella Downloads. Nessun comando delle history e stato eseguito.',
       'Nessuna connessione, autenticazione o modifica a Napoli/Ferrara e stata effettuata.',
       'Gli estratti non provano esiti mancanti e non costituiscono un inventario live.', '', 'FONTI']
for m in manifest:intro += [m['file'],f"Righe: {m['lines']}; byte: {m['bytes']}",f"SHA-256: {m['sha256']}",'']
intro += ['CRITERI DI BONIFICA',
          'Tolti numeri e prompt; distinti output, errori, operazioni sui dati, sistema e rilascio.',
          'Accorpate solo ripetizioni testuali esatte; le continuazioni lessicali certe conservano tutti gli H.',
          'Le esclusioni ambigue sono conservative: il dettaglio resta nel CSV e nelle fonti intatte.',
          'PIN, badge, nomi e operazioni sul personale non sono ripubblicati come ricette.',
          'Il CSV usa punto e virgola e UTF-8 BOM; i testi che potrebbero essere formule hanno prefisso apostrofo.',
          'Ogni riga originale ha un solo record; gli H sono univoci per sede e la riga fisica e H+1.', '', 'FILE']
descriptions={
 'Guida_aggiornamenti_Marcatempo_Napoli_Ferrara.docx':'Guida principale modificabile in Word.',
 'Guida_aggiornamenti_Marcatempo.html':'Stesso contenuto consultabile offline nel browser.',
 'Comandi_procedura_comune.txt':'Blocchi commentati F0-F5, ripristino alternativo R e inventario OS; non script.',
 'Napoli_history_bonificata.txt':'Repertorio storico Napoli con ripetizioni accorpate e riferimenti H.',
 'Ferrara_history_bonificata.txt':'Repertorio storico Ferrara con ripetizioni accorpate e riferimenti H.',
 'Registro_bonifica.csv':'4361 record, uno per ogni riga originale, con categoria, decisione e motivo.',
}
for file,description in descriptions.items():intro += [file,description,'']
intro+=['RIEPILOGO',json.dumps(summary,ensure_ascii=False,indent=2)]
(ROOT/'Manifest_fonti_e_consegna.txt').write_text('\n'.join(intro)+'\n',encoding='utf-8-sig')
(ROOT/'LEGGIMI.txt').write_text('MARCATEMPO — GUIDA UPDATE NAPOLI E FERRARA\n\nAprire la guida Word oppure la copia HTML nel browser.\nPer i comandi usare Comandi_procedura_comune.txt fase per fase.\nLe history bonificate sono repertori storici, non script eseguibili.\nRegistro_bonifica.csv collega tutte le 4361 righe alle decisioni di bonifica.\nManifest_fonti_e_consegna.txt riporta provenienza, impronte e limiti.\n\nGli originali non sono stati modificati. Le configurazioni attuali e gli esiti\nnon presenti negli estratti devono essere confermati prima di intervenire.\n',encoding='utf-8-sig')
(ROOT/'_work/document_blocks.json').write_text(json.dumps(blocks,ensure_ascii=False,indent=2),encoding='utf-8')
print(dest)
print('Capitoli',sum(k=='h1' for k,v in blocks))
