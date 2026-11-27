from pathlib import Path
import re, json, csv, hashlib, collections, shlex
from analyze_histories import ROOT, SOURCES, redact

WORK = ROOT / '_work'

TYPO = {
    'docker compuse': 'Sottocomando inesistente; verificare docker compose.',
    'docker ompuse': 'Sottocomando inesistente; verificare docker compose.',
    'dockers ': 'Eseguibile errato; il comando corretto dipende dall intento.',
    'docker log ': 'Sottocomando errato; docker logs per consultare i log.',
    'docke-compose': 'Nome del comando errato.',
    'docker-compos ': 'Nome del comando errato.',
    'docker-compose up- d': 'Spaziatura errata; possibile up -d, da non ricostruire come esecuzione riuscita.',
    'ocker run': 'Manca la lettera iniziale del comando docker.',
    'https://https://': 'Schema URL duplicato; protocollo e porta vanno verificati.',
    '"curl -': 'Comandi curl incollati senza separatore.',
    'Select-String': 'Sintassi PowerShell dentro una history Linux.',
    'Copy-Item': 'Sintassi PowerShell dentro una history Linux.',
    'docker build --no cache': 'Flag errato e contesto build non esplicito.',
    'docker run - d': 'Flag docker run spezzato.',
    'docker down': 'Comando non valido; il ciclo Compose va identificato.',
    'docker-compose pull zibola/': 'Compose pull richiede nomi di servizi, non riferimenti di immagini.',
    'docker compose up -d --force-recreate marcatempo.': 'Punto finale nel nome del servizio.',
    'apk add docker-composempose': 'Nome pacchetto errato.',
    'shutdown - h': 'Flag di arresto spezzato; fuori aggiornamento ordinario.',
    'docker run -d --zibola': 'Opzione inesistente e immagine non specificata.',
    'docker pull zibola/Marcatempo': 'Il nome del repository immagine contiene lettere maiuscole.',
}

def promptless(command):
    m = re.match(r'^(?:APPLIANCE|DOCKER-SRV04):[^#]*#\s*(.*)$', command)
    return (m.group(1), True) if m else (command, False)

def is_output(c):
    return bool(re.match(r'^(?:\d{4}[/-]\d{2}[/-]\d{2}\s|marcatempo_app\s*\||CONTAINER ID\b|NAME\s|Filesystem\s|/dev/\S+\s+\d|[-d]r[w-][x-]|total \d|\[\+\]|✔|Boot(?:Current|Order|\d)|Timeout:|dp: |data: |v3\.\d|OK: |\(\s*\d+/\d+\)|/docker-entrypoint|\d+-listen-on|Manifest righe:|Persone:|ID Anviz:|Versione schema|Assegnazioni esistenti:|Records (?:totali|coperti|non coperti)|Raw (?:records|coperti|non coperti)|ID (?:manifest|records|raw)|DRY-RUN OK:|Archivio progetto leggibile$|DOCKER-SRV04$|/marcatempo_(?:app|proxy) |x86_64$|true$|false$|all$|5000$|\d+@192\.|10\.0\.100\.\d+ \d+ 192\.)', c))

def category(site, hist, c, raw):
    if is_output(raw) or raw in ('/root/Marcatempo', '/root/marcatempo'):
        return 'OUTPUT', 'Output, log o risultato incollato; non e un comando da ripetere.'
    if not c.strip(): return 'RUMORE', 'Riga vuota o solo prompt.'
    for wrong, reason in TYPO.items():
        anywhere = wrong in {'https://https://', '"curl -', 'Select-String', 'Copy-Item'}
        if (wrong in c if anywhere else c.startswith(wrong)): return 'ERRORE', reason
    if re.search(r'(?i)(?:\brm\s.*(?:attendance|\*|\s/)|\bprune\b|\bchmod\s+(?:-\S+\s+)*666\b|--no-check-certificate|\bcurl\s+-[^\s]*k\b)', c):
        return 'RISCHIO', 'Operazione distruttiva, pulizia globale, permessi eccessivi o verifica TLS disabilitata; esclusa dalla procedura.'
    if site == 'Napoli' and 3294 <= hist <= 3304:
        return 'CONTAMINAZIONE', 'Blocco Ferrara presente nella history Napoli; percorso e messaggio di esito non trasferibili.'
    if site == 'Ferrara' and (346 <= hist <= 350 or 362 <= hist <= 381):
        return 'CONTAMINAZIONE', 'Percorso minuscolo o nome Napoli nella history Ferrara; da verificare, non prova del server.'
    if (site=='Napoli' and re.match(r'^cd (?:~/|/root/)?Marcatempo/?$',c)) or (site=='Ferrara' and re.match(r'^cd (?:~/|/root/)?marcatempo/?$',c)):
        return 'CONTAMINAZIONE', 'Grafia del percorso diversa dal profilo della sede; possibile tentativo o copia, esito non dimostrato.'
    if site == 'Napoli' and 2005 <= hist <= 2561:
        return 'CODICE_DATI', 'Sorgente Go, heredoc o frammento di ricostruzione dati; separato dal rilascio.'
    if site == 'Napoli' and 2915 <= hist <= 3016:
        return 'SFTP_CRON', 'Installazione SSH, account SFTP, esportazione backup e cron; procedura infrastrutturale separata.'
    if re.search(r'(?i)(?:marcatempo-audit|badge-(?:migration|admin|audit)|badge.history|BADGE_HISTORY_MODE|EMPLOYEE_ALIAS|replace_(?:device|records)|rebuild_testing|shift_device|import_anviz|fix_anviz|clean_156|insert_device_record|make_admin|\b(?:DELETE|UPDATE|INSERT|SELECT|FROM|WHERE|GROUP BY|ORDER BY)\b|keinos/sqlite3|\bgo run\b)', c):
        return 'DATI_BADGE', 'Migrazione, riconciliazione, diagnostica o modifica di dati del personale; non inclusa nell update ordinario.'
    if re.match(r'^(?:history\b|clear$|reset$|exit$|su$|time$|halt$|Halt$|IP A$|èwd$)', c):
        return 'RUMORE', 'Navigazione della sessione, estrazione history o comando estraneo al rilascio.'
    if c.startswith(('git-clone', 'cd roor', 'cd /ls', 'cd\\', 'cd \\', 'vi etc\\')):
        return 'ERRORE', 'Sintassi o percorso palesemente errato nel contesto; non corretto silenziosamente.'
    if re.match(r'^(?:set |umask |trap |(?:RC|rc)=|echo |exit \d|return |true$|false$|\{|\}|EOF$)', c):
        return 'FRAMMENTO', 'Elemento di un blocco shell o messaggio; non e autonomo e resta nel registro con il riferimento originale.'
    if c.startswith(('apk ', 'rc-', 'reboot', 'sshd ', 'uname ', 'cat /etc/', 'cat /sys/', 'efibootmgr', 'grub-', 'nft ', 'dmesg', 'od ', 'mt_secureboot=', 'awk ')) or '/boot/' in c:
        return 'SISTEMA', 'Inventario o manutenzione del sistema operativo; separare dal rilascio applicativo.'
    if re.search(r'(?:backup|ripristino|rollback|sha256sum|docker (?:save|export)|docker image (?:save|tag)|pre-badge|pre-active|stato-prima|container-prima)', c, re.I):
        return 'BACKUP', 'Riferimento storico per backup, integrita o ripristino; percorsi e stato vanno verificati.'
    if c.startswith(('sed ', 'vi ', 'nano ', 'cp .env', 'cp -p .env', 'printf ', 'ANVIZ_', 'MARCATEMPO_', 'BADGE_')) or re.search(r'(?:\.env|nginx\.conf|nginx\.host\.conf)', c):
        return 'CONFIGURAZIONE', 'Configurazione locale o sua ispezione; non adottare valori storici automaticamente.'
    if re.match(r'^git (?:status|log|rev-parse|branch|--no-pager)',c):
        return 'VERIFICA', 'Inventario Git storico; non dimostra quale immagine e in esecuzione.'
    if re.match(r'^(?:git |docker(?:-compose| compose)\b.*(?:\bpull\b|\bup\b|\bbuild\b|\bdown\b|\bstop\b|\bstart\b|\brestart\b)|docker (?:pull|load|build|stop|start|restart)\b)', c):
        return 'UPDATE', 'Comando di rilascio storico; valido solo nel contesto di directory, progetto e file espliciti.'
    if re.match(r'^(?:docker(?:-compose| compose)?\s+(?:ps|logs|inspect|images|top|version|--version|exec|config|image inspect|run)\b|docker-compose$|ip |ping |nc |arp |hostname$|pwd$|df |wget |curl |ls |grep |diff |sha256sum )', c):
        return 'VERIFICA', 'Verifica o diagnostica; non dimostra da sola il successo del rilascio.'
    if re.match(r'^(?:cd |mkdir |cp |mv |chmod |chown |ln |find |scp |ssh |sftp |tar |umask |set |trap |test |echo |[A-Za-z_][A-Za-z_0-9]*=)', c):
        return 'CONTESTO', 'Preparazione o comando dipendente dal contesto; riesaminare prima del riuso.'
    return 'FRAMMENTO', 'Frammento, output non riconosciuto o contenuto senza contesto sufficiente; escluso dal repertorio.'

def open_quote(s):
    try:
        shlex.split(s, posix=True)
        return False
    except ValueError as e:
        return 'No closing quotation' in str(e)

all_rows=[]
summaries={}
for site, source in SOURCES.items():
    raw_lines=source.read_text(encoding='utf-8-sig').splitlines()
    rows=[]
    for line_no, full in enumerate(raw_lines, 1):
        match=re.match(r'^\s*(\d+)\s+(.*)$', full)
        hist=int(match.group(1))
        raw=match.group(2).rstrip()
        command, prompt=promptless(raw)
        safe, redacted=redact(command)
        cat, reason=category(site,hist,safe,raw)
        if is_output(raw): safe='[OUTPUT OMESSO]'
        if cat == 'CODICE_DATI': safe='[SORGENTE O FRAMMENTO DATI OMESSO]'
        if re.search(r'(?i)\b(?:SELECT|DELETE|UPDATE|INSERT|FROM|WHERE)\b', safe) and cat=='DATI_BADGE':
            safe='[ISTRUZIONE SUI DATI OMESSA]'
            redacted=True
        rows.append({'sede':site,'riga_originale':line_no,'history':hist,'categoria':cat,'decisione':'ESCLUSO',
                     'motivo':reason,'prompt_rimosso':prompt,'contenuto_omesso':redacted,
                     'riferimento_gruppo':'','testo_bonificato':safe,
                     'sha256_riga_originale':hashlib.sha256(full.encode('utf-8')).hexdigest()})
    # Riunisce solo continuazioni lessicali certe. Non aggiunge comandi mancanti.
    groups=[]
    i=0
    while i<len(rows):
        r=rows[i]
        if r['categoria'] in {'OUTPUT','RUMORE','ERRORE','RISCHIO','CODICE_DATI','SFTP_CRON','CONTAMINAZIONE','FRAMMENTO','DATI_BADGE'}:
            i+=1; continue
        seq=[r]; joined=r['testo_bonificato']; j=i+1
        while j<len(rows) and len(seq)<30 and (joined.rstrip().endswith(('\\','|','&&','||')) or open_quote(joined)):
            nxt=rows[j]
            if nxt['categoria'] in {'OUTPUT','RUMORE','ERRORE','RISCHIO','CODICE_DATI','SFTP_CRON','CONTAMINAZIONE'}: break
            seq.append(nxt)
            joined=re.sub(r'\\\s*$', '', joined)+' '+nxt['testo_bonificato'].lstrip('> ').strip()
            j+=1
        # Evita di pubblicare introduzioni di if, heredoc o blocchi senza chiusura.
        if open_quote(joined) or joined.rstrip().endswith(('\\','|','&&','||')) or '<<' in joined or re.match(r'^(?:if |for |while |case |\(|\)|fi\b|else\b|then\b|done\b)',joined):
            for x in seq:
                x['motivo']+=' Blocco non autonomo: consultare originale, non ripetere isolatamente.'
            i=max(j,i+1); continue
        if any(x['categoria']=='DATI_BADGE' for x in seq):
            for x in seq: x['categoria']='DATI_BADGE';x['motivo']='Continuazione di operazione sui dati; separata dall update.'
            i=max(j,i+1); continue
        # Qualifica l intera unita ricostruita.
        cat,reason=category(site,r['history'],joined,joined)
        if cat in {'DATI_BADGE','RISCHIO','ERRORE','CONTAMINAZIONE'}:
            for x in seq:x['categoria']=cat;x['motivo']=reason
            i=max(j,i+1);continue
        group_category=r['categoria']
        for k,x in enumerate(seq):
            x['categoria']=group_category
            if k:
                x['motivo']='Continuazione lessicale riunita al comando iniziale; categoria del gruppo, nessuna parte aggiunta.'
        groups.append({'text':joined,'rows':seq,'category':group_category})
        i=max(j,i+1)
    unique={}
    for group in groups:
        key=group['text'].strip()
        if key in unique:
            canonical=unique[key]
            canonical['refs'].extend(x['history'] for x in group['rows'])
            for x in group['rows']:
                x['decisione']='ACCORPATO';x['riferimento_gruppo']=canonical['id']
                x['motivo']+=' Ripetizione testuale accorpata, senza inferire esiti o date.'
        else:
            gid=f"{site[0]}{len(unique)+1:04d}"
            unique[key]={'id':gid,'text':key,'category':group['category'],'refs':[x['history'] for x in group['rows']]}
            for k,x in enumerate(group['rows']):
                x['decisione']='CONSERVATO' if k==0 else 'CONTINUAZIONE'
                x['riferimento_gruppo']=gid
    lines=[f'HISTORY BONIFICATA {site.upper()}', 'Revisione del 23 novembre 2026', '',
           'Repertorio storico annotato. Non e uno script e non va eseguito in sequenza.',
           'I comandi conservati non sono certificati come riusciti; usare la guida per la procedura comune.',
           'H indica il numero nella history originale; la riga fisica e H+1 in questi due file.',
           'Sono rimossi numeri di history, prompt e output. Le continuazioni certe sono riunite.',
           'Le ripetizioni testuali sono accorpate conservando tutti i riferimenti.',
           'Comandi diversi o parametri diversi restano distinti. I dati personali non necessari sono omessi.', '',
           'RIEPILOGO DELLA BONIFICA']
    for cat,count in collections.Counter(x['categoria'] for x in rows).most_common():lines.append(f'{cat}: {count} righe originali')
    lines+=['',f'Unita testuali conservate dopo accorpamento: {len(unique)}', '', 'LEGENDA',
            'UPDATE: aggiornamento storico, con contesto da rendere esplicito.',
            'VERIFICA: consultazione o diagnostica.',
            'BACKUP: riferimento storico, non ripristino autorizzato o collaudato.',
            'SISTEMA: manutenzione Alpine o boot, da gestire in intervento separato.',
            'CONFIGURAZIONE e CONTESTO: materiale da riesaminare, non impostazioni approvate.', '']
    labels={'UPDATE':'AGGIORNAMENTI APPLICATIVI STORICI','VERIFICA':'VERIFICHE E DIAGNOSTICA',
            'BACKUP':'BACKUP E RIPRISTINO STORICI','SISTEMA':'SISTEMA OPERATIVO E AVVIO',
            'CONFIGURAZIONE':'CONFIGURAZIONI DA RIESAMINARE','CONTESTO':'CONTESTO E PREPARAZIONE'}
    for cat,label in labels.items():
        entries=[u for u in unique.values() if u['category']==cat]
        if not entries:continue
        lines += [label,'='*len(label),'']
        for u in entries:
            refs=', '.join('H'+str(h) for h in u['refs'])
            lines += [f"[{u['id']}] {refs}",u['text'],'']
    lines += ['ESCLUSIONI', 'Vedere Registro_bonifica.csv per ogni singola riga esclusa e il motivo.',
              'Errori e contaminazioni non sono corretti automaticamente. Operazioni sui badge, SQL,',
              'cancellazioni database/WAL, prune, SFTP e cron non fanno parte della procedura comune.']
    (ROOT/f'{site}_history_bonificata.txt').write_text('\n'.join(lines)+'\n',encoding='utf-8-sig')
    summaries[site]={'original_lines':len(rows),'categories':dict(collections.Counter(x['categoria'] for x in rows)),
                     'decisions':dict(collections.Counter(x['decisione'] for x in rows)),
                     'retained_units':len(unique),'redacted_lines':sum(x['contenuto_omesso'] for x in rows)}
    all_rows.extend(rows)
    (WORK/f'{site.lower()}_classified.json').write_text(json.dumps(rows,ensure_ascii=False,indent=2),encoding='utf-8')
with (ROOT/'Registro_bonifica.csv').open('w',newline='',encoding='utf-8-sig') as f:
    writer=csv.DictWriter(f,fieldnames=list(all_rows[0]),delimiter=';')
    writer.writeheader()
    for r in all_rows:
        r=dict(r)
        if r['categoria']=='DATI_BADGE':
            r['testo_bonificato']='[OPERAZIONE O VERIFICA SUI DATI DEL PERSONALE OMESSA]'
            r['contenuto_omesso']=True
        if r['testo_bonificato'].startswith(('=','+','-','@','\t')):r['testo_bonificato']="'"+r['testo_bonificato']
        writer.writerow(r)
(WORK/'cleanup_summary.json').write_text(json.dumps(summaries,ensure_ascii=False,indent=2),encoding='utf-8')
print(json.dumps(summaries,ensure_ascii=False,indent=2))
