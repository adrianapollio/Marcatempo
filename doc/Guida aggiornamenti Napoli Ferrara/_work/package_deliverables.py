from pathlib import Path
import json,hashlib,zipfile,re,csv
ROOT=Path(__file__).resolve().parents[1]
checks=json.loads((ROOT/'_work/validation.json').read_text(encoding='utf-8'))
renders=json.loads((ROOT/'_work/render/render_report.json').read_text(encoding='utf-8'))
assert len(renders)==11 and all(x['characters']>1000 for x in renders)
for source in json.loads((ROOT/'_work/source_manifest.json').read_text(encoding='utf-8')):
    raw=Path(r'C:\Users\brt\Downloads')/source['file']
    assert hashlib.sha256(raw.read_bytes()).hexdigest()==source['sha256']

# Controllo mirato dei dati personali presenti negli output originali.
private_names=set()
for site in ('Napoli','Ferrara'):
    raw=(Path(r'C:\Users\brt\Downloads')/f'elencoComandiNovembre{site}.txt').read_text(encoding='utf-8-sig')
    private_names.update(m.group(1).strip() for m in re.finditer(r'Nome:\s*([^\r\n]+)',raw) if len(m.group(1).strip())>=5)
shared_text='\n'.join((ROOT/f).read_text(encoding='utf-8-sig') for f in ('Napoli_history_bonificata.txt','Ferrara_history_bonificata.txt','Guida_aggiornamenti_Marcatempo.html','Comandi_procedura_comune.txt'))
audit=list(csv.DictReader((ROOT/'Registro_bonifica.csv').open(encoding='utf-8-sig'),delimiter=';'))
shared_text+='\n'+'\n'.join(r['testo_bonificato'] for r in audit)
assert not [name for name in private_names if name.lower() in shared_text.lower()]
assert not re.search(r'(?i)(?:PIN:\s*\d|Card:\s*\d|-card-serial\s+\d|-person-key\s+P-\d)',shared_text)

manifest=ROOT/'Manifest_fonti_e_consegna.txt'
with manifest.open('a',encoding='utf-8') as f:
    f.write('\nVERIFICHE DELLA CONSEGNA\n')
    f.write('\n'.join(checks)+'\n')
    f.write('Guida Word renderizzata con Word e rasterizzatore del pacchetto documenti: 11 pagine ispezionate.\n')
    f.write('Controllo mirato di omissione dei nomi nei log, dei PIN e dei seriali badge superato.\n')
    f.write('Impronte delle due fonti ricontrollate: originali invariati.\n')
    f.write('Nessuna prova sui server reali: versioni, mount, reti, configurazione e collaudo restano i controlli F0-F5.\n')
files=['LEGGIMI.txt','Guida_aggiornamenti_Marcatempo_Napoli_Ferrara.docx',
       'Guida_aggiornamenti_Marcatempo.html','Comandi_procedura_comune.txt',
       'Napoli_history_bonificata.txt','Ferrara_history_bonificata.txt',
       'Registro_bonifica.csv','Manifest_fonti_e_consegna.txt']
hashfile=ROOT/'SHA256SUMS_consegna.txt'
hashfile.write_text(''.join(hashlib.sha256((ROOT/f).read_bytes()).hexdigest()+'  '+f+'\n' for f in files),encoding='utf-8')
files.append(hashfile.name)
dest=ROOT/'Guida_e_history_bonificate_Napoli_Ferrara.zip'
with zipfile.ZipFile(dest,'w',zipfile.ZIP_DEFLATED,compresslevel=9) as z:
    for f in files:z.write(ROOT/f,f)
with zipfile.ZipFile(dest) as z:
    assert z.testzip() is None
    assert set(z.namelist())==set(files)
    for f in files:assert z.read(f)==(ROOT/f).read_bytes()
print(json.dumps({'zip':str(dest),'bytes':dest.stat().st_size,'files':files,'pages':len(renders),'audit_rows':len(audit)},ensure_ascii=False,indent=2))
