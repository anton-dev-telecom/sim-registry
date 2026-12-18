"""Run on an empty test server only. Run access.py immediately afterwards."""
import io, openpyxl
from support import run, client, pwd

print(run('me'))
row=['Связь','9011111111','89000000000000111111','10.0.0.1','МТС','Модем','Офис','','','','Активна','Запад','Трекер']
run('cards',{'V':row})
run('cards',{'V':row},code=409)
d=run('query',{'text':'свя','sort':[{'col':3}]})
assert d['total']==1,d
item=d['items'][0];item['V'][2]='89000000000000222222'
run('cards',item,'PUT')
run('cards',item,'PUT',409)
assert len(run('history?id='+str(item['ID']))['assignments'])==2
for role,name,dept in [('Наблюдатель','viewer','Запад'),('Инженер','engineer','Запад')]:
 run('users',dict(Login=name,Enabled=True,Role=role,Password=pwd,Dept=dept),'PUT')
v=client('viewer')
run('cards',{'V':row},code=403,who=v)
run('admin',code=403,who=v);run('audit',code=403,who=v)
e=client('engineer')
row[1]='9022222222';row[11]='Восток';run('cards',{'V':row},code=403,who=e);run('cards',{'V':row})
assert run('query',{},who=e)['total']==1
def plan(rows,mode='add'):
 w=openpyxl.Workbook();sh=w.active;sh.append(['№ телефона','ICC','IP','Оператор'])
 for a in rows:sh.append(a)
 b=io.BytesIO();w.save(b)
 def upload(data):return run('preview',data=data,files={'file':('Тест.xlsx',b.getvalue())})
 mapping=upload({'stage':'headers'})['mapping']
 return upload({'mapping':str(mapping),'mode':mode})
p=plan([['9033333333','82339900000000003333','010.000.008.009','Теле2'],['9033333333','','',''],['9044444444','82339900000000003333','',''],['9055555555','','1.2.3.256',''],['9011111111','','','']])
print(p)
assert (p['duplicates'],p['errors'],p['added'],p['fixed'])==(3,1,1,1)
for kind,n in [('duplicates',4),('errors',2)]:
 assert openpyxl.load_workbook(io.BytesIO(run('report?id='+p['id']+'&type='+kind))).active.max_row==n
assert run('query',{})['total']==2
run('apply',p);assert run('query',{})['total']==3
run('undo',p);assert run('query',{})['total']==2
p=plan([['9011111111','89000000000000222222','010.001.001.001','Проверка']],'update')
assert p['changed']==1
run('apply',p);run('undo',p)
p=plan([['9055555555','','','МТС'],['9066666666','','','МТС']])
run('apply',p)
i=run('query',{'filters':[{'col':1,'op':'eq','value':'9055555555'}]})['items'][0]
run('bulk',{'cards':[i],'field':10,'value':'Резерв'})
run('undo',p,code=400)
assert run('query',{})['total']==4
assert run('summary')['carriers']
assert len(run('audit'))>=10
assert openpyxl.load_workbook(io.BytesIO(run('export',{}))).active.max_row==5
assert run('system')['copies']
print('PASS mutations, rollback, access, import, reports, audit, backup')
