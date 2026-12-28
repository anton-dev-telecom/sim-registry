"""Access checks with the smoke.py data."""
import httpx, time, base64, hmac, hashlib, struct, os
from support import run, client, pwd
def otp(secret,off=0):
 t=int(time.time()//30)+off
 raw=hmac.new(base64.b32decode(secret),struct.pack('>Q',t),hashlib.sha1).digest()
 i=raw[-1]&15
 return str((struct.unpack('>I',raw[i:i+4])[0]&0x7fffffff)%1000000).zfill(6)
run('roles',dict(name='Менеджер',rights=['create','edit']),'PUT')
run('users',dict(Login='guest3',Password=pwd,Role='Менеджер',Enabled=True),'PUT')
v=client('guest3')
assert run('me',who=v)['Rights']==['create','edit']
run('export',{},code=403,who=v)
sec=base64.b32encode(os.urandom(20)).decode()
run('otp',dict(password=pwd,secret=sec,code=otp(sec)),who=v)
run('logout',{},who=v)
assert run('login',dict(login='guest3',password=pwd),who=v)['challenge']
code=otp(sec)
run('login',dict(login='guest3',password=pwd,code=code),who=v)
run('login',dict(login='guest3',password=pwd,code=code),code=401,who=v)
run('password',dict(current=pwd,password=pwd+'!',code=otp(sec,1)),who=v)
sid=next(s['id'] for s in run('admin')['sessions'] if s['login']=='guest3')
run('sessions',dict(id=sid),'DELETE')
run('me',code=401,who=v)
print('PASS OTP, replay guard, roles, password, session revocation')
run('users',dict(Login='guest3',Password=pwd,Role='Менеджер',Enabled=True),'PUT',409)
run('roles',dict(name='Менеджер',rights=[]),'PUT',409)
run('roles',dict(name='Менеджер',rights=['create','edit','audit'],existing=True),'PUT')
run('users',dict(Login='guest3',Role='Менеджер',Enabled=True,Dept='Восток',Existing=True,Reset=True),'PUT')
v=httpx.Client(headers={'X-Registry':'sim'},trust_env=False)
run('login',dict(login='guest3',password=pwd+'!'),who=v)
row=run('query',{'text':'9011111111'})['items'][0]
run('history?id='+str(row['ID']),code=403,who=v)
row['V'][8]='WestPrivate'
run('cards',row,'PUT')
row=run('query',{'text':'9011111111'})['items'][0]
row['V'][8]=''
row['V'][11]='Восток'
run('cards',row,'PUT')
hist=run('history?id='+str(row['ID']),who=v)
assert len(hist['assignments'])==1 and hist['events'][0]['previous'] is None
assert run('audit?q=WestPrivate')
assert not run('audit?q=WestPrivate',who=v)
# The deassigned SIM is now in use on another Eastern number.
assert [a['detail'] for a in run('audit?q=89000000000000111111',who=v)] == ['9022222222']
print("PASS history and journal after department transfer, duplicate logins and roles")
for j in range(13):
 rows=run('query',{'sort':[{'col':j,'desc':True}],'filters':[{'col':j,'op':'contains','value':''}]})
 assert rows['total']==4
print("PASS all 13 column sort and filter queries")
