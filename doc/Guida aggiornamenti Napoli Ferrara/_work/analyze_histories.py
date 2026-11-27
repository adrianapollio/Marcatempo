from pathlib import Path
import re, json, hashlib, collections

ROOT = Path(__file__).resolve().parents[1]
WORK = ROOT / '_work'
WORK.mkdir(parents=True, exist_ok=True)
SOURCES = {'Napoli': Path(r'C:\Users\brt\Downloads\elencoComandiNovembreNapoli.txt'),
           'Ferrara': Path(r'C:\Users\brt\Downloads\elencoComandiNovembreFerrara.txt')}

def redact(s):
    original = s
    if re.match(r'^(?:\d{4}[/-]\d{2}[/-]\d{2}\s|marcatempo_app\s*\|)', s):
        return '[OUTPUT DI LOG OMESSO DALLA COPIA CONDIVISIBILE]', True
    if re.search(r'(?i)(?:PIN\s*:|Card\s*:|Nome\s*:|employee=\d|person_key\|.*\|)', s):
        return '[CONTENUTO SU PERSONALE O BADGE OMESSO]', True
    s = re.sub(r'(?i)(-(?:person-key|anviz-id|card-serial)\s+)\S+', r'\1[IDENTIFICATIVO_OMESSO]', s)
    if 'EMPLOYEE_ALIAS_MAPPINGS' in s and re.search(r'\d+>\d+', s):
        s = re.sub(r'\d+>\d+(?:,\d+>\d+)*', '[MAPPATURE_PERSONALE_OMESSE]', s)
    s = re.sub(r'(?i)(badge-reassign-)[a-z]+-', r'\1[PERSONA_OMESSA]-', s)
    s = re.sub(r'(https?://)[^\s/@:]+:[^\s/@]+@', r'\1[CREDENZIALI_RIMOSSE]@', s, flags=re.I)
    s = re.sub(r'(?i)(Authorization\s*:\s*(?:Bearer|Basic)\s+)[^\s\x22\x27]+', r'\1[RIMOSSO]', s)
    s = re.sub(r'(?i)((?:[A-Z_][A-Z0-9_]*(?:PASSWORD|PASSWD|SECRET|TOKEN|API_KEY)|PASSWORD|PASSWD|SECRET|TOKEN|API_KEY)\s*=\s*)([\x22\x27]?)[^\s;\x22\x27]+', r'\1[RIMOSSO]', s)
    s = re.sub(r'(?i)(--(?:password|token|secret)(?:=|\s+))[^\s]+', r'\1[RIMOSSO]', s)
    s = re.sub(r'(?i)(\bcurl\b.*?\s-u\s+)[^\s]+', r'\1[CREDENZIALI_RIMOSSE]', s)
    s = re.sub(r'(?i)(\b(?:ghp|github_pat|glpat)[_-])[A-Za-z0-9_-]+', '[TOKEN_RIMOSSO]', s)
    if 'PRIVATE KEY-----' in s:
        s = '[MATERIALE DI CHIAVE PRIVATA RIMOSSO]'
    return s, s != original

all_records = []
manifest = []
for site, path in SOURCES.items():
    content = path.read_bytes()
    lines = content.decode('utf-8-sig').splitlines()
    rows = []
    for physical, line in enumerate(lines, 1):
        m = re.match(r'^\s*(\d+)\s+(.*)$', line)
        history = int(m.group(1)) if m else None
        command = m.group(2) if m else line
        safe, changed = redact(command)
        is_output = bool(re.match(r'^(?:\d{4}[/-]\d{2}[/-]\d{2}\s|marcatempo_app\s*\|)', command))
        row = {'site': site, 'line': physical, 'history': history, 'command': safe, 'redacted': changed,
               'log_output': is_output, 'sha256_original_line': hashlib.sha256(line.encode('utf-8')).hexdigest()}
        rows.append(row)
    all_records.extend(rows)
    (WORK / f'{site.lower()}_sanitized.txt').write_text('\n'.join(f"L{r['line']:04d} H{r['history'] if r['history'] is not None else '-'} {r['command']}" for r in rows), encoding='utf-8')
    manifest.append({'site': site, 'file': path.name, 'bytes': len(content), 'lines': len(lines),
                     'sha256': hashlib.sha256(content).hexdigest(), 'numbered': sum(r['history'] is not None for r in rows),
                     'redacted_lines_count': sum(r['redacted'] for r in rows)})
(WORK / 'records.json').write_text(json.dumps(all_records, ensure_ascii=False, indent=2), encoding='utf-8')
(WORK / 'source_manifest.json').write_text(json.dumps(manifest, ensure_ascii=False, indent=2), encoding='utf-8')
print(json.dumps(manifest, ensure_ascii=False, indent=2))
for site in SOURCES:
    rows = [r for r in all_records if r['site'] == site]
    print(site, collections.Counter(re.split(r'\s+',r['command'].strip())[0] for r in rows).most_common(22))
