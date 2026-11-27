from pathlib import Path
import re,json,csv,subprocess,hashlib,zipfile
from docx import Document
ROOT=Path(__file__).resolve().parents[1]
PYTHON=Path(r'C:\Users\brt\.cache\codex-runtimes\codex-primary-runtime\dependencies\python\python.exe')
SHELL=Path(r'C:\Users\brt\.cache\codex-runtimes\codex-primary-runtime\dependencies\native\git\usr\bin\sh.exe')
audit=list(csv.DictReader((ROOT/'Registro_bonifica.csv').open(encoding='utf-8-sig'),delimiter=';'))
assert len(audit)==4361
checks=[]
for site,n in [('Napoli',3733),('Ferrara',628)]:
    rows=[r for r in audit if r['sede']==site]
    assert len(rows)==n and {int(r['history']) for r in rows}==set(range(n))
    assert all(int(r['riga_originale'])==int(r['history'])+1 for r in rows)
    rawpath=Path(r'C:\Users\brt\Downloads')/f'elencoComandiNovembre{site}.txt'
    raw=rawpath.read_text(encoding='utf-8-sig').splitlines()
    assert all(hashlib.sha256(line.encode('utf-8')).hexdigest()==row['sha256_riga_originale'] for line,row in zip(raw,rows))
    assert all(r['categoria'] not in {'RISCHIO','ERRORE','OUTPUT','FRAMMENTO','DATI_BADGE'} for r in rows if r['decisione'] in {'CONSERVATO','CONTINUAZIONE'})
    checks.append(f'{site}: copertura completa, riferimenti e impronte riga verificati')
    clean=(ROOT/f'{site}_history_bonificata.txt').read_text(encoding='utf-8-sig')
    assert not re.search(r'(?i)(?:PIN:\s*\d|Card:\s*\d|-card-serial\s+\d|-person-key\s+P-\d|Nome:\s*[A-Z])',clean)
    assert not re.search(r'\[OUTPUT.*\]\s*$',clean,re.M)

commands=(ROOT/'Comandi_procedura_comune.txt').read_text(encoding='utf-8')
codeblocks=re.findall(r'```sh\n(.*?)\n```',commands,re.S)
assert len(codeblocks)>=10
for i,block in enumerate(codeblocks):
    target=ROOT/'_work'/f'syntax-{i:02d}.sh';target.write_text(block+'\n',encoding='utf-8',newline='\n')
    proc=subprocess.run([str(SHELL),'--noprofile','--norc','-n',str(target)],capture_output=True,text=True)
    assert proc.returncode==0,(i,proc.stderr)
checks.append(f'{len(codeblocks)} blocchi shell: sintassi valida, nessun comando operativo eseguito')

# Testa solo la funzione di composizione argv con funzioni Docker fittizie.
function=re.search(r'(mt_dc\(\) \{.*?^\})',codeblocks[0],re.M|re.S).group(1)
override=ROOT/'_work/override-test.yml';override.write_text('services: {}\n',encoding='utf-8')
for cli in ('plugin','standalone'):
    for active in (False,True):
        activepath=str(override).replace('\\','/') if active else ''
        script="""docker() { printf '<%s>\\n' docker "$@"; }
docker-compose() { printf '<%s>\\n' docker-compose "$@"; }
MT_ROOT='/root/Folder with spaces'
MT_PROJECT='progetto-esistente'
MT_COMPOSE='/root/Folder with spaces/docker-compose.yml'
MT_ENV='/root/Folder with spaces/.env'
"""+f"MT_CLI='{cli}'\nMT_ACTIVE_OVERRIDE='{activepath}'\n"+function+"\nmt_dc -f '/root/change/compose.release.yml' config --images\n"
        test=ROOT/'_work/mock-compose.sh';test.write_text(script,encoding='utf-8',newline='\n')
        proc=subprocess.run([str(SHELL),'--noprofile','--norc',str(test)],capture_output=True,text=True)
        assert proc.returncode==0,proc.stderr
        expected=['docker','compose'] if cli=='plugin' else ['docker-compose']
        expected+=['--project-directory','/root/Folder with spaces','-p','progetto-esistente','--env-file','/root/Folder with spaces/.env','-f','/root/Folder with spaces/docker-compose.yml']
        if active:expected+=['-f',activepath]
        expected+=['-f','/root/change/compose.release.yml','config','--images']
        actual=[line[1:-1] for line in proc.stdout.splitlines()]
        assert actual==expected,(cli,active,actual,expected)
checks.append('4 casi mock argv: plugin/standalone, override assente/presente, percorsi con spazi e ordine file corretti')

doc=Document(ROOT/'Guida_aggiornamenti_Marcatempo_Napoli_Ferrara.docx')
assert sum(p.style.name=='Title' for p in doc.paragraphs)==1
assert sum(p.style.name=='Heading 1' for p in doc.paragraphs)==10
assert len(doc.tables)==8
for text in [p.text for p in doc.paragraphs]:
    assert 'turn0' not in text and ':codex' not in text
checks.append('Struttura Word: titolo, dieci capitoli e otto tabelle presenti')
(ROOT/'_work/validation.json').write_text(json.dumps(checks,ensure_ascii=False,indent=2),encoding='utf-8')
print(json.dumps(checks,ensure_ascii=False,indent=2))
