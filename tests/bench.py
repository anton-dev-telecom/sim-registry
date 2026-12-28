"""Destructive benchmark: use a NEW disposable DB ONLY. Requires PGHOST PGUSER PGDATABASE."""
import subprocess,time,json,openpyxl,sys,io,httpx,os,concurrent.futures,statistics
from pathlib import Path
assert os.environ['PGDATABASE'].startswith('bench')
base=os.environ['TEST_URL']+'/api/'
h={'X-Registry':'sim'}
def new():
 c=httpx.Client(headers=h,timeout=240,trust_env=False)
 c.post(base+'login',json={'login':'admin','password':os.environ['TEST_PASSWORD']}).raise_for_status()
 return c
c=new()
def post(path,**kw):
 r=c.post(base+path,**kw);r.raise_for_status();return r.json()
def sql(s):
 subprocess.run(['psql','-X','-v','ON_ERROR_STOP=1','-c',s],check=True)
sql("""INSERT INTO operators VALUES('МТС'),('МегаФон'),('Т2'),('Билайн');
INSERT INTO tariffs VALUES('Интернет вещей'),('Телеметрия'),('Бизнес'),('Транспорт');
INSERT INTO departments VALUES('Север'),('Юг');
INSERT INTO phone_numbers(purpose,phone,ip,carrier,tariff,place,paperwork,note,peu,status,dept,device)
SELECT 'Телеметрия', (9000000000+i)::text, '10.'||(i/65536)||'.'||(i/256%256)||'.'||i%256,
(ARRAY['МТС','МегаФон','Т2','Билайн'])[1+i%4],(ARRAY['Интернет вещей','Телеметрия','Бизнес','Транспорт'])[1+(i/3)%4],
'','','','',CASE WHEN i%11=0 THEN 'Резерв' WHEN i%13=0 THEN 'Блокировка' WHEN i%31=0 THEN 'Архив' ELSE 'Активна' END,CASE WHEN i%2=0 THEN 'Север' ELSE 'Юг' END,'' FROM generate_series(1,95000) i;""")
w=openpyxl.Workbook();s=w.active;s.append(['№ телефона','ICC','IP','Оператор'])
for i in range(5000):s.append([str(9110000000+i),str(89000000000000000000+i),'010.003.002.001','МТС'])
b=io.BytesIO();w.save(b)
def upload(a):return post('preview',files={'file':('test.xlsx',b.getvalue())},data=a)
t=time.perf_counter();m=upload({'stage':'headers'});p=upload({'mapping':json.dumps(m['mapping']),'mode':'add'})
assert p['added']==5000
u=time.perf_counter();post('apply',json={'id':p['id']});end=time.perf_counter()
print('preview/apply/total',u-t,end-u,end-t,flush=True)
sql("VACUUM (ANALYZE) phone_numbers")
assert post('query',json={})['total']==100000
def one(cl,term):
 t=time.perf_counter();r=cl.post(base+'query',json={'text':term});r.raise_for_status();a=r.json();assert len(a['items'])>0
 return round((time.perf_counter()-t)*1000,1)
def stats(a):
 print(len(a),statistics.median(a),sorted(a)[int(.95*len(a))],max(a),flush=True)
for label,term in [('single page',''),('single lookup','9000043210'),('single common','Бизнес')]:
 print(label,end=' ');stats([one(c,term) for _ in range(20)])
clients=[new() for i in range(50)]
for label,term in [('50 lookup','9000043210'),('50 page','')]:
 with concurrent.futures.ThreadPoolExecutor(50) as pool:
  print(label,end=' ');stats(list(pool.map(lambda cl:one(cl,term),clients*3)))
