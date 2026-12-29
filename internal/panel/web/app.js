'use strict';
const $=id=>document.getElementById(id);
let currentMode=null,modeBusy=false,rulesLoaded=false,generalAddress='',appAddress='';
let running=false,busy=false,polling=false,desktop=false,proxyLink='',updateResult=null,checkBusy=false;
const native=()=>window.TGNative;
if(native()?.openRules)document.body.classList.add('native-shell');
let debug=false,webResize=false,resizeTimer,toastTimer,confirmAction=null,activePane='',restoreFocus=null,routeMode='auto',routeBusy=false,routeRevision=0;
const routeModes=[['auto','Автоматически'],['DNS','DNS'],['IP','IP'],['IPv4','IPv4'],['IPv6','IPv6'],['TLS 1.2','TLS 1.2'],['TLS 1.3','TLS 1.3'],['TLS records','TLS-записи'],['TLS split','TLS-разделение'],['IP + TLS split','IP + TLS-разделение'],['IP + TLS records','IP + TLS-записи'],['TCP','Прямой TCP']];
function notify(message){$('toast').textContent=message;$('toast').hidden=false;clearTimeout(toastTimer);toastTimer=setTimeout(()=>$('toast').hidden=true,4500)}
function setDebug(value){debug=!!value;$('debug-toggle').checked=debug;$('diagnostics').hidden=!debug;$('strategies').hidden=!debug||currentMode!=='telegram';$('diagnostics').hidden=!debug||currentMode!=='telegram'}
function menu(open){$('settings-menu').hidden=!open;$('menu-button').setAttribute('aria-expanded',String(open))}
function paintChannel(){document.querySelectorAll('[data-channel]').forEach(b=>b.setAttribute('aria-pressed',String(b.dataset.channel===channel())))}
function paintModes(){document.querySelectorAll('[data-route]').forEach(b=>{b.setAttribute('aria-pressed',String(b.dataset.route===routeMode));b.disabled=routeBusy});$('reconnect-route').disabled=routeBusy||!running;$('tcp-fallback').disabled=routeBusy;$('reset-strategy').disabled=routeBusy}
async function routeCommand(query,message){if(routeBusy)return;routeBusy=true;routeRevision++;paintModes();try{render(await request('strategy?'+query,'POST'));if(message)notify(message)}catch(e){notify(e.message)}finally{routeBusy=false;routeRevision++;paintModes();refresh()}}

for(const [id,label] of routeModes){const b=document.createElement('button');b.textContent=label;b.dataset.route=id;b.setAttribute('aria-pressed','false');b.addEventListener('click',async()=>{await routeCommand('action=select&mode='+encodeURIComponent(id),'Выбран маршрут: '+label)});$('route-options').appendChild(b)}
function openSettings(pane){if($('modal').hidden)restoreFocus=document.activeElement;menu(false);activePane=pane;$('modal').hidden=false;document.body.classList.add('modal-open');$('routes-pane').hidden=pane!=='routes';$('updates-pane').hidden=pane!=='updates';$('confirm-pane').hidden=pane!=='confirm';$('modal-title').textContent=pane==='routes'?'Активный маршрут':pane==='updates'?'Обновления':'Подтверждение';$('modal-close').focus();paintChannel();paintModes()}
window.openTGSettings=openSettings;
function closeSettings(){$('modal').hidden=true;document.body.classList.remove('modal-open');activePane='';confirmAction=null;if(restoreFocus&&restoreFocus.offsetParent!==null)restoreFocus.focus();else $('menu-button').focus()}
$('menu-button').addEventListener('click',()=>menu($('settings-menu').hidden));
document.addEventListener('click',e=>{if(!e.target.closest('.head-actions'))menu(false)});
$('open-routes').addEventListener('click',()=>openSettings('routes'));$('open-updates').addEventListener('click',()=>{openSettings('updates');checkUpdate()});
$('modal-close').addEventListener('click',closeSettings);$('modal').addEventListener('click',e=>{if(e.target===$('modal'))closeSettings()});
document.addEventListener('keydown',e=>{if(e.key==='Escape'){if(!$('modal').hidden)closeSettings();else menu(false)}if(e.key==='Tab'&&!$('modal').hidden){const f=[...$('modal').querySelectorAll('button,input,a,textarea,select')].filter(el=>el.offsetParent!==null&&!el.disabled&&!el.hidden);if(f.length&&(e.shiftKey&&document.activeElement===f[0]||!e.shiftKey&&document.activeElement===f[f.length-1])){e.preventDefault();(e.shiftKey?f[f.length-1]:f[0]).focus()}}});
$('debug-toggle').addEventListener('change',async()=>{const v=$('debug-toggle').checked;try{if(desktop){await action('debug',{enabled:v})}else if(native()&&native().setDebug){native().setDebug(v)}setDebug(v)}catch(e){setDebug(debug);notify(e.message)}});
document.querySelectorAll('[data-channel]').forEach(b=>b.addEventListener('click',()=>{$('update-channel').value=b.dataset.channel;paintChannel();$('update-channel').dispatchEvent(new Event('change'))}));
function confirmInPage(message,fn){confirmAction=fn;$('confirm-text').textContent=message;openSettings('confirm')}
$('confirm-cancel').addEventListener('click',()=>openSettings('updates'));$('confirm-ok').addEventListener('click',async()=>{const fn=confirmAction;confirmAction=null;openSettings('updates');if(fn)try{await fn()}catch(e){notify(e.message)}});
function rememberSize(){if(!desktop||!webResize||document.hidden)return;clearTimeout(resizeTimer);resizeTimer=setTimeout(()=>{if(innerWidth>=350&&innerHeight>=400)action('resize',{width:innerWidth,height:innerHeight}).catch(()=>{})},750)}
window.addEventListener('resize',rememberSize);

function bytes(n){let u=0;const units=['Б','КиБ','МиБ','ГиБ','ТиБ'];while(n>=1024&&u<units.length-1){n/=1024;u++}return n.toFixed(u?1:0)+' '+units[u]}
function render(s){document.querySelectorAll("[data-proxy-mode]").forEach(b=>{const state=b.dataset.proxyMode==="telegram"?s.telegram:s.general;let mark=b.querySelector(".mode-live");if(!mark){mark=document.createElement("small");mark.className="mode-live";b.appendChild(mark)}mark.textContent=(state?.running?"● Работает":"○ Остановлен")+(b.dataset.proxyMode===s.mode?" · Выбран":"");mark.classList.toggle("live",!!state?.running)});$("keep-telegram").checked=s.keepTelegram!==false;$("background-tg").hidden=!s.telegram?.running;const tgLink=s.telegram?.running?s.telegram.link||"":"";$("background-tg-link").hidden=!tgLink;$("open-tg-background").href=desktop?"#telegram":tgLink;running=s.mode==="general"&&native()?.vpnReady?native().vpnReady():s.running;setProxyMode(s.mode||((s.mode==='')?'':'telegram'));if(currentMode==='general'){renderGeneral(s);return}if(!currentMode){$('toggle').disabled=true;$('state').textContent='Выберите режим';return}routeMode=s.routeMode||'auto';paintModes();$('route-current').textContent='Выбран: '+(routeModes.find(x=>x[0]===routeMode)?.[1]||routeMode)+' · Последнее соединение: '+(s.strategy||'ожидание');$('client-closed').textContent=s.clientClosed||0;$('tcp-fallback').checked=!!s.fallback;$('strategy-name').textContent=s.strategy||'Ожидание соединения';$('strategy-rate').textContent=s.strategyRate>0?bytes(s.strategyRate)+'/с':'Недостаточно данных';$('strategy-latency').textContent=s.strategyLatency>0?Math.round(s.strategyLatency)+' мс':'—';$('strategy-switches').textContent=s.strategySwitches||0;$('state').textContent=running?'Прокси запущен':'Прокси остановлен';$('dot').classList.toggle('on',running);$('ring').classList.toggle('on',running);$('toggle').disabled=busy;$('toggle').setAttribute('aria-label',running?'Остановить прокси':'Запустить прокси');$('endpoint').textContent='127.0.0.1:'+s.port;$('hint').textContent=running?(s.active?'Есть локальные соединения':'Ожидание подключения Telegram'):'Нажмите кнопку для запуска';proxyLink=s.link||'';$('link').textContent=proxyLink||'Ссылка появится после запуска';$('copy').disabled=!running;$('open').classList.toggle('disabled',!running);$('open').setAttribute('aria-disabled',String(!running));if(running){$('open').href=desktop?'#telegram':proxyLink}else{$('open').removeAttribute('href')};$('active').textContent=s.active;$('connections').textContent=s.wss+' / '+s.tcp;$('up').textContent=bytes(s.up);$('down').textContent=bytes(s.down);$('fallback').textContent=s.fallback?'Разрешён':'Выключен';$('total').textContent=s.total;$('errors').textContent=s.errors;$('interrupted').textContent=s.interrupted;$('diag-count').textContent=s.errors+' ошибок · '+s.interrupted+' обрывов';$('interrupt').hidden=!s.lastInterrupt;$('interrupt').textContent=s.lastInterrupt?'Последний обрыв: '+s.lastInterrupt:'';$('error').hidden=!s.lastError;$('error').textContent=s.lastError?'Последняя ошибка: '+s.lastError:'';}
async function request(path,method='GET'){const r=await fetch('api/'+path,{method,headers:method==='POST'?{'X-Tunnel-Control':'1'}:{},cache:'no-store'});if(!r.ok)throw Error(await r.text());return r.json()}
const channel=()=>$('update-channel').value;
function action(action,extra={}){return request('desktop?'+new URLSearchParams({action,channel:channel(),...extra}),'POST')}
function drawProgress(msg){const p=$("download-progress");p.hidden=!msg?.startsWith("Загрузка:");let m=msg?.match(/(\d+)%/);if(m)p.value=Number(m[1]);else p.removeAttribute("value")}
function renderDesktop(s){drawProgress(s.message);$('network-settings').hidden=false;$('network-settings').textContent='Открыть настройки сети';webResize=!!s.webResize;setDebug(s.debug);$('auto-row').hidden=false;$('auto-update').checked=s.auto;$('hide-app').hidden=!s.canHide;$('exit-app').hidden=false;$('install-status').hidden=!s.message;$('install-status').textContent=s.message||'';$('update-link').classList.toggle('disabled',s.busy);if(s.busy)$('update-link').setAttribute('aria-disabled','true');else $('update-link').removeAttribute('aria-disabled')}
async function refresh(){if(busy||polling||routeBusy||modeBusy)return;polling=true;const rev=routeRevision;try{const s=await request('status');if(!busy&&!routeBusy&&!modeBusy&&rev===routeRevision)render(s);if(desktop)renderDesktop(await request('desktop'));else if(native()&&native().getUpdateStatus){if(native().getDebug&&debug!==native().getDebug())setDebug(native().getDebug());const msg=native().getUpdateStatus();drawProgress(msg);$('install-status').textContent=msg||'';$('install-status').hidden=!msg}}catch(e){if(!busy&&!routeBusy&&rev===routeRevision){$('state').textContent='Ядро недоступно';$('toggle').disabled=true;$('open').removeAttribute('href');$('open').classList.add('disabled');$('open').setAttribute('aria-disabled','true');$('copy').disabled=true;proxyLink='';$('link').textContent='Ссылка недоступна'}}finally{polling=false}}
$('toggle').addEventListener('click',async()=>{if(busy||modeBusy||!currentMode)return;if(native()?.toggleService){native().toggleService();return}busy=true;$('toggle').disabled=true;try{render(await request(running?'stop':'start','POST'))}catch(e){notify(e.message)}finally{busy=false;$('toggle').disabled=false}});
$('open').addEventListener('click',async e=>{if(!running){e.preventDefault();return}if(desktop){e.preventDefault();try{await action('telegram')}catch(e){notify(e.message)}}});
async function copyText(s){if(native()&&typeof native().copyLink==='function'){native().copyLink(s);return true}try{await navigator.clipboard.writeText(s);return true}catch(e){const t=document.createElement('textarea');t.className='copy-helper';t.value=s;t.readOnly=true;document.body.appendChild(t);t.select();let ok=false;try{ok=document.execCommand('copy')}finally{t.remove();window.getSelection()?.removeAllRanges()}return ok}}
$('copy').addEventListener('click',async()=>{let ok=false;try{ok=await copyText(proxyLink)}catch(e){};$('copy').textContent=ok?'Скопировано':'Не удалось';setTimeout(()=>$('copy').textContent='Копировать',1500)});
async function checkUpdate(fresh=false){if(checkBusy)return;checkBusy=true;const button=$('check-update'),link=$('update-link');button.disabled=true;link.hidden=true;$('update-status').textContent='Проверка GitHub…';const selected=channel();try{const r=await request('update?channel='+encodeURIComponent(selected)+(fresh?'&fresh=1':''),'POST');if(selected!==channel())return;updateResult=r;$('last-checked').textContent=r.checkedAt?'Проверено '+new Date(r.checkedAt).toLocaleString():'';$('version').textContent=r.current;$('update-summary').textContent=r.available?'Доступна '+r.latest:'Актуально';$('update-status').textContent=r.available?'Доступна '+r.latest+(r.asset?'':' (файл для этой платформы отсутствует)'):(r.latest?'Новых версий нет. Последняя: '+r.latest:'В этом канале пока нет публикаций');if(native()&&!r.available&&r.latest&&r.latest!==r.current){$('update-status').textContent='Версия '+r.latest+' старше установленной. Android требует совместимую подпись и больший versionCode.'}if(r.latest&&r.latest!==r.current){link.href=r.download||r.url;link.textContent=r.available&&r.asset&&(desktop||native())?'Установить':native()&&r.asset?'Проверить совместимость отката':r.download?'Скачать':'Открыть релиз';link.hidden=false}}catch(e){$('update-summary').textContent='Недоступно';$('update-status').textContent='Не удалось проверить обновления. Попробуйте позже.'}finally{button.disabled=false;checkBusy=false;if(selected!==channel())checkUpdate(true)}}
$('check-update').addEventListener('click',()=>checkUpdate(true));
$('update-link').addEventListener('click',e=>{if(!updateResult)return;if(!desktop&&!native())return;e.preventDefault();if(e.currentTarget.classList.contains('disabled'))return;const r=updateResult,selected=channel();if(desktop){if(r.available&&r.asset)confirmInPage('Установить '+r.latest+' и перезапустить приложение?',async()=>renderDesktop(await action('install')));else action('release').catch(e=>notify(e.message))}else if(r.asset&&r.latest!==r.current&&native().installCandidate){confirmInPage(r.available?'Загрузить и проверить APK '+r.latest+'? Android запросит подтверждение установки.':'Проверить подпись и versionCode старой версии '+r.latest+'? При несовместимости установка не начнётся.',()=>native().installCandidate(selected,r.latest))}else if(r.available&&r.asset){native().openUpdate(selected)}else{location.href=r.download||r.url}});
$('update-channel').addEventListener('change',async()=>{paintChannel();try{if(desktop){renderDesktop(await action('preferences',{auto:$('auto-update').checked}))}else if(native()){native().setChannel(channel())}}catch(e){$('update-status').textContent=e.message}checkUpdate(true)});
$('auto-update').addEventListener('change',async()=>{try{if(desktop){renderDesktop(await action('preferences',{auto:$('auto-update').checked}))}else if(native()&&native().setAuto){native().setAuto($('auto-update').checked)}}catch(e){$('install-status').hidden=false;$('install-status').textContent=e.message}});
$('hide-app').addEventListener('click',()=>action('hide').catch(()=>{}));$('exit-app').addEventListener('click',()=>action('exit').catch(()=>{}));
// No text selection, drag, context menu or touch highlight. Keyboard focus remains visible.
document.addEventListener('selectstart',e=>{if(!e.target.classList?.contains('copy-helper')&&!e.target.matches('textarea,input[type=text]'))e.preventDefault()});document.addEventListener('contextmenu',e=>e.preventDefault());document.addEventListener('dragstart',e=>e.preventDefault());
// Android's native bridge provides system-respecting down/up haptic feedback.
const touchButtons=new Set();document.addEventListener('pointerdown',e=>{if(e.pointerType!=='touch'||!native())return;const b=e.target.closest('button,a,summary,select,input[type=checkbox]');if(!b||b.disabled||b.getAttribute('aria-disabled')==='true')return;touchButtons.add(e.pointerId);native().haptic(true)});document.addEventListener('pointerup',e=>{if(touchButtons.delete(e.pointerId)&&native())native().haptic(false)});document.addEventListener('pointercancel',e=>touchButtons.delete(e.pointerId));
async function init(){try{const r=await request('version');desktop=r.desktop===true;$('version').textContent=r.current;$('update-channel').value=r.channel||'stable';if(desktop){const state=await request('desktop');$('update-channel').value=state.channel;renderDesktop(state)}else if(native()){const selected=native().getChannel();if(selected==='stable'||selected==='prerelease')$('update-channel').value=selected;if(native().getDebug)setDebug(native().getDebug());if(native().getAuto){$('auto-row').hidden=false;$('auto-update').checked=native().getAuto()}}}catch(e){};paintChannel();refresh();checkUpdate()}
init();setInterval(refresh,2000);setInterval(checkUpdate,30*60*1000);

$('tcp-fallback').addEventListener('change',async()=>{await routeCommand('action=tcp&enabled='+$('tcp-fallback').checked)});
$('reset-strategy').addEventListener('click',async()=>{await routeCommand('action=reset','История маршрутов сброшена')});

$('reconnect-route').addEventListener('click',()=>routeCommand('action=reconnect','Telegram переподключится к выбранному маршруту'));

function setProxyMode(mode){
 if(currentMode===mode)return;
 currentMode=mode;rulesLoaded=false;
 const general=mode==='general';
 document.body.classList.toggle('general-mode',general);
 $('first-mode').hidden=!!mode;
 $('tg-connect').hidden=general||!mode;
 $('general-connect').hidden=!general;
 $('general-rules').hidden=!general||!!native()?.openRules;
 $('native-rules').hidden=!general||!native()?.openRules;
 if(native()?.openRules){$('first-mode').hidden=true;$('general-setup').hidden=true;$('vpn-description').hidden=!general;}
 $('open-routes').hidden=general||!mode;
 $('mode-subtitle').textContent=general?(native()?.openRules?'VPN тоннель':'Общий HTTP/HTTPS прокси'):'Локальный MTProto · WSS';
 $('footer-mode').textContent=general?(native()?.openRules?'VPN тоннель · TCP/UDP · TLS по правилам':'HTTP/HTTPS · локальный прокси, не VPN'):'Локальный MTProto · не VPN';
 $('connections-label').textContent=general?'Обработка / напрямую':'WSS / TCP';
 document.querySelectorAll('[data-proxy-mode]').forEach(b=>b.setAttribute('aria-pressed',String(b.dataset.proxyMode===mode)));
 setDebug(debug);
 if(general&&!native()?.openRules)loadRules();
}
function renderGeneral(s){
 const g=s.general||{},vpn=!!native()?.openRules;
 $('state').textContent=vpn?(running?'VPN тоннель запущен':'VPN тоннель остановлен'):(running?'Общий прокси запущен':'Общий прокси остановлен');
 $('dot').classList.toggle('on',running);$('ring').classList.toggle('on',running);$('toggle').disabled=busy||modeBusy;
 $('toggle').setAttribute('aria-label',vpn?(running?'Остановить VPN тоннель':'Запустить VPN тоннель'):(running?'Остановить общий прокси':'Запустить общий прокси'));
 generalAddress='127.0.0.1:'+g.port;appAddress='127.0.0.1:'+g.appPort;
 $('endpoint').textContent=vpn?'VPN тоннель':generalAddress;$('general-address').textContent=generalAddress;$('app-address').textContent=appAddress;
 $('copy-general').disabled=!running;$('copy-app').disabled=!running;
 $('hint').textContent=running?(vpn?'TCP/UDP · правила обработки TLS':'Ожидание HTTP/HTTPS-соединений'):'Нажмите кнопку для запуска';
 $('active').textContent=g.active||0;$('connections').textContent=(g.selected||0)+' / '+(g.direct||0);
 $('up').textContent=bytes(g.up||0);$('down').textContent=bytes(g.down||0);
 $('processed-count').textContent='TLS изменено: '+(g.modified||0)+' · Ошибок: '+(g.errors||0);
}
async function loadRules(){
 if(rulesLoaded)return;
 try{const r=await request('general');if(currentMode!=='general')return;const cfg=r.status.general.rules;const root=$('preset-groups');root.replaceChildren();
 for(const group of r.presets){const el=document.createElement('label');el.className='preset-row';const input=document.createElement('input');input.type='checkbox';input.dataset.group=group.name;input.checked=cfg.groups.includes(group.name);const txt=document.createElement('span');txt.textContent=group.name;const count=document.createElement('small');count.textContent=group.domains.length+' дом.';el.append(input,txt,count);el.title=group.domains.join(', ');root.append(el);}
 $('custom-rules').value=cfg.custom.join('\n');$('technique').value=cfg.technique;
 $('rule-count').textContent=cfg.groups.length+' групп · '+cfg.custom.length+' правил';rulesLoaded=true;
 }catch(e){notify(e.message)}
}
$('save-rules').addEventListener('click',async()=>{if(!rulesLoaded)return;const b=$('save-rules');b.disabled=true;try{const cfg={groups:[...document.querySelectorAll('[data-group]:checked')].map(e=>e.dataset.group),custom:$('custom-rules').value.split(/[\n,;]+/).map(x=>x.trim()).filter(Boolean),technique:$('technique').value};const r=await fetch('api/general',{method:'POST',headers:{'X-Tunnel-Control':'1','Content-Type':'application/json'},body:JSON.stringify(cfg)});if(!r.ok)throw Error(await r.text());render(await r.json());rulesLoaded=false;await loadRules();notify('Правила сохранены')}catch(e){notify(e.message)}finally{b.disabled=false}});
function showModeList(open){$('mode-list').hidden=!open;$('mode-button').setAttribute('aria-expanded',String(open))}
$('mode-button').addEventListener('click',()=>showModeList($('mode-list').hidden));
document.addEventListener('click',e=>{if(!e.target.closest('.brand'))showModeList(false)});
document.querySelectorAll('[data-proxy-mode]').forEach(b=>b.addEventListener('click',async()=>{if(modeBusy||b.dataset.proxyMode===currentMode)return;modeBusy=true;routeRevision++;showModeList(false);document.querySelectorAll('[data-proxy-mode]').forEach(x=>x.disabled=true);try{const s=await request('mode?mode='+b.dataset.proxyMode,'POST');render(s);if(native()?.modeChanged)native().modeChanged();notify(s.mode==='general'?'Общий прокси выбран':'TG прокси выбран')}catch(e){notify(e.message)}finally{modeBusy=false;$('toggle').disabled=!currentMode||busy;routeRevision++;document.querySelectorAll('[data-proxy-mode]').forEach(x=>x.disabled=false);refresh()}}));
$('open-tg-background').addEventListener('click',async e=>{if(desktop){e.preventDefault();try{await action('telegram')}catch(e){notify(e.message)}}});
$('copy-tg-background').addEventListener('click',async()=>{try{const s=await request('status');if(s.telegram?.link&&await copyText(s.telegram.link))notify('Ссылка скопирована')}catch(e){notify(e.message)}});
$('copy-general').addEventListener('click',async()=>{if(await copyText(generalAddress))notify('Адрес скопирован')});
$('copy-app').addEventListener('click',async()=>{if(await copyText(appAddress))notify('Адрес приложения скопирован')});
$('network-settings').hidden=!native()?.wifiSettings;
$('network-settings').addEventListener('click',()=>{if(desktop)action('network-settings').catch(e=>notify(e.message));else native()?.wifiSettings?.()});

$('native-rules').addEventListener('click',()=>native()?.openRules?.());

$("keep-telegram").addEventListener("change",async()=>{try{render(await request("keep-telegram?enabled="+$("keep-telegram").checked,"POST"))}catch(e){notify(e.message);refresh()}});
