from pathlib import Path
import importlib.util, os, json
ROOT=Path(__file__).resolve().parents[1]
SKILL=Path(r'C:\Users\brt\.codex\plugins\cache\openai-primary-runtime\documents\26.1119.11507\skills\documents\render_docx.py')
POPLER=Path(r'C:\Users\brt\.cache\codex-runtimes\codex-primary-runtime\dependencies\native\poppler\Library\bin')
os.environ['PATH']=str(POPLER)+os.pathsep+os.environ.get('PATH','')
spec=importlib.util.spec_from_file_location('canonical_docx_renderer',SKILL)
renderer=importlib.util.module_from_spec(spec);spec.loader.exec_module(renderer)
# LibreOffice non e incluso nel runtime Windows. Conversione DOCX/PDF gia
# effettuata da Word; per le immagini si usa il rasterizzatore canonico.
pdf=ROOT/'_work/render/guida-word.pdf'
assert pdf.exists() and pdf.stat().st_size>1000
def word_pdf(input_path,user_profile,convert_tmp_dir,stem,verbose=False):
    return str(pdf),'PDF prodotto da Word in processo dedicato non visibile.'
renderer.convert_to_pdf=word_pdf
pages=renderer.rasterize(str(ROOT/'Guida_aggiornamenti_Marcatempo_Napoli_Ferrara.docx'),str(ROOT/'_work/render'),120,False,False)
from pypdf import PdfReader
reader=PdfReader(pdf)
report=[]
for i,page in enumerate(reader.pages,1):
    text=page.extract_text()
    report.append({'page':i,'characters':len(text),'first_lines':text.splitlines()[:3]})
(ROOT/'_work/render/render_report.json').write_text(json.dumps(report,ensure_ascii=False,indent=2),encoding='utf-8')
print(json.dumps(report,ensure_ascii=False,indent=2))
print('PNG',len(pages))
