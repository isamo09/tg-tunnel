'use strict';
const $=id=>document.getElementById(id);
let running=false,busy=false,polling=false;
function bytes(n){let u=0;const units=['Б','КиБ','МиБ','ГиБ','ТиБ'];while(n>=1024&&u<units.length-1){n/=1024;u++}return n.toFixed(u?1:0)+' '+units[u]}
function render(s){
 running=s.running;$('state').textContent=running?'Прокси запущен':'Прокси остановлен';
 $('dot').classList.toggle('on',running);$('ring').classList.toggle('on',running);
 $('toggle').disabled=busy;$('toggle').setAttribute('aria-label',running?'Остановить прокси':'Запустить прокси');
 $('endpoint').textContent='127.0.0.1:'+s.port;
 $('hint').textContent=running?(s.active?'Есть локальные соединения':'Ожидание подключения Telegram'):'Нажмите кнопку для запуска';
 $('link').value=s.link;$('copy').disabled=!running;
 $('open').classList.toggle('disabled',!running);$('open').setAttribute('aria-disabled',String(!running));
 if(running){$('open').href=s.link}else{$('open').removeAttribute('href')}
 $('active').textContent=s.active;$('connections').textContent=s.wss+' / '+s.tcp;
 $('up').textContent=bytes(s.up);$('down').textContent=bytes(s.down);
 $('fallback').textContent=s.fallback?'Разрешён':'Выключен';$('total').textContent=s.total;$('errors').textContent=s.errors;
 $('interrupted').textContent=s.interrupted;$('interrupt').hidden=!s.lastInterrupt;$('interrupt').textContent=s.lastInterrupt?'Последний обрыв: '+s.lastInterrupt:'';
 $('error').hidden=!s.lastError;$('error').textContent=s.lastError?'Последняя ошибка: '+s.lastError:'';
}
async function request(path,method='GET'){
 const r=await fetch('api/'+path,{method,headers:method==='POST'?{'X-Tunnel-Control':'1'}:{},cache:'no-store'});
 if(!r.ok)throw Error(await r.text());return r.json();
}
async function refresh(){if(busy||polling)return;polling=true;try{const s=await request('status');if(!busy)render(s)}catch(e){if(!busy){$('state').textContent='Ядро недоступно';$('toggle').disabled=true;$('open').removeAttribute('href');$('open').classList.add('disabled');$('open').setAttribute('aria-disabled','true');$('copy').disabled=true;$('link').value=''}}finally{polling=false}}
$('toggle').addEventListener('click',async()=>{if(busy)return;busy=true;$('toggle').disabled=true;try{render(await request(running?'stop':'start','POST'))}catch(e){$('error').hidden=false;$('error').textContent=e.message}finally{busy=false;$('toggle').disabled=false}});
$('copy').addEventListener('click',async()=>{try{await navigator.clipboard.writeText($('link').value);$('copy').textContent='Скопировано'}catch(e){$('link').select();$('copy').textContent='Выделено'}setTimeout(()=>$('copy').textContent='Копировать',1500)});
refresh();setInterval(refresh,2000);

async function checkUpdate(){
 const button=$('check-update'), link=$('update-link');button.disabled=true;link.hidden=true;$('update-status').textContent='Проверка GitHub…';
 try{const r=await request('update?channel='+encodeURIComponent($('update-channel').value),'POST');$('version').textContent=r.current;$('update-status').textContent=r.available?'Доступна '+r.latest+(r.asset?'':' (файл для этой платформы отсутствует)'):(r.latest?'Новых версий нет. Последняя: '+r.latest:'В этом канале пока нет публикаций');if(r.latest&&r.latest!==r.current){link.href=r.download||r.url;link.textContent=r.download?'Скачать '+r.asset:'Открыть релиз';link.hidden=false}}
 catch(e){$('update-status').textContent='Не удалось проверить обновления. Попробуйте позже.'}
 finally{button.disabled=false}
}
$('check-update').addEventListener('click',checkUpdate);
request('version').then(r=>{$('version').textContent=r.current;$('update-channel').value=r.channel||'stable';checkUpdate()}).catch(()=>{});$('update-channel').addEventListener('change',checkUpdate);
