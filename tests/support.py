"""Integration suite. Run only on an empty, disposable instance initialized with TEST_PASSWORD."""
import httpx, os
url=os.environ['TEST_URL']+'/api/'
pwd=os.environ['TEST_PASSWORD']
def client(login='admin'):
 c=httpx.Client(headers={'X-Registry':'sim'},trust_env=False,timeout=100)
 r=c.post(url+'login',json={'login':login,'password':pwd})
 assert r.status_code==200,r.text
 return c
c=client()
def run(path,payload=None,method=None,code=200,who=None,**kw):
 if payload is not None: kw.update(json=payload)
 r=(who or c).request(method or ('POST' if kw else 'GET'),url+path,**kw)
 assert r.status_code==code,(path,r.status_code,r.text[:200])
 if code==200:return r.json() if 'json' in r.headers.get('content-type','') else r.content
