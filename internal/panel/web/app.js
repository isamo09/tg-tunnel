'use strict';
const $=id=>document.getElementById(id);
let currentMode=null,modeBusy=false,rulesLoaded=false,generalAddress='',appAddress='';
let desktopVPN=false,desktopVPNActive=false,desktopVPNError='',desktopVPNPackets='',generalRunning=false;
let portPrefs=null, nativePendingUntil=0, startingTarget=null;
let running=false,busy=false,polling=false,desktop=false,proxyLink='',updateResult=null,checkBusy=false;
const native=()=>window.TGNative;
if(native()?.openRules)document.body.classList.add('native-shell');
let offeredUpdate="",debug=false,webResize=false,resizeTimer,toastTimer,confirmAction=null,activePane='',restoreFocus=null,routeMode='auto',routeBusy=false,routeRevision=0;
const routeModes=[['auto','Автоматически'],['DNS','DNS'],['IP','IP'],['IPv4','IPv4'],['IPv6','IPv6'],['TLS 1.2','TLS 1.2'],['TLS 1.3','TLS 1.3'],['TLS records','TLS-записи'],['TLS split','TLS-разделение'],['IP + TLS split','IP + TLS-разделение'],['IP + TLS records','IP + TLS-записи'],['TCP','Прямой TCP']];
const generalRouteModes=[['auto','Автоматически'],['records','TLS-записи'],['split','TCP-разделение'],['records+split','TLS + TCP'],['direct','Напрямую']];
function notify(message){$('toast').textContent=message;$('toast').hidden=false;clearTimeout(toastTimer);toastTimer=setTimeout(()=>$('toast').hidden=true,4500)}
function setDebug(value){debug=!!value;$('ports-editor').hidden=!debug;$('ports-disabled').hidden=debug;$('debug-toggle').checked=debug;$('diagnostics').hidden=!debug;$('strategies').hidden=!debug||!currentMode;$('diagnostics').hidden=!debug||!currentMode}
function menu(open){$('settings-menu').hidden=!open;$('menu-button').setAttribute('aria-expanded',String(open))}
function paintChannel(){document.querySelectorAll('[data-channel]').forEach(b=>b.setAttribute('aria-pressed',String(b.dataset.channel===channel())))}
function paintModes(){document.querySelectorAll('[data-route]').forEach(b=>{b.setAttribute('aria-pressed',String(b.dataset.route===routeMode));b.disabled=routeBusy});$('reconnect-route').disabled=routeBusy||!running;$('tcp-fallback').disabled=routeBusy;$('reset-strategy').disabled=routeBusy}
async function routeCommand(query,message){if(routeBusy||modeBusy||!currentMode)return;routeBusy=true;routeRevision++;paintModes();try{render(await request('strategy?profile='+encodeURIComponent(currentMode)+'&'+query,'POST'));if(message)notify(message)}catch(e){notify(e.message)}finally{routeBusy=false;routeRevision++;paintModes();refresh()}}

function buildRoutes(){const general=currentMode==='general';$('route-options').replaceChildren();$('route-description').textContent=general?'Выбранный способ применяется только к адресам и приложениям из списка, на новых TLS-соединениях. Остальной трафик идёт напрямую. Авто запоминает рабочий вариант для каждого адреса.':'Ручной режим не подменяется другим маршрутом. IP доступен только для DC с заданным адресом. Сеансы сохраняются до переподключения.';$('reconnect-route').hidden=general;$('tcp-fallback-row').hidden=general;for(const [id,label] of (general?generalRouteModes:routeModes)){const b=document.createElement('button');b.textContent=label;b.dataset.route=id;b.setAttribute('aria-pressed','false');b.addEventListener('click',async()=>{await routeCommand('action=select&mode='+encodeURIComponent(id),'Выбран маршрут: '+label)});$('route-options').appendChild(b)}}
function openSettings(pane){if($('modal').hidden)restoreFocus=document.activeElement;menu(false);activePane=pane;$('modal').hidden=false;document.body.classList.add('modal-open');$('routes-pane').hidden=pane!=='routes';$('updates-pane').hidden=pane!=='updates';$('confirm-pane').hidden=pane!=='confirm';$('settings-pane').hidden=pane!=='settings';if(pane==='settings'){if(portPrefs)for(const k of ['tg','general','app','panel'])$('port-'+k).value=portPrefs[k]??0;$('ports-result').textContent='';}$('modal-title').textContent=pane==='routes'?'Активный маршрут':pane==='updates'?'Обновления':pane==='settings'?'Настройки':'Подтверждение';$('modal-close').focus();paintChannel();paintModes()}
window.openTGSettings=openSettings;
function closeSettings(){$('modal').hidden=true;document.body.classList.remove('modal-open');activePane='';confirmAction=null;if(restoreFocus&&restoreFocus.offsetParent!==null)restoreFocus.focus();else $('menu-button').focus()}
$('menu-button').addEventListener('click',()=>menu($('settings-menu').hidden));
document.addEventListener('click',e=>{if(!e.target.closest('.head-actions'))menu(false)});
$('open-settings').addEventListener('click',()=>openSettings('settings'));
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
function render(s){generalRunning=!!s.general?.running;$('background-vpn').textContent=s.general?.xray?.state==='connected'?'● VPN в фоне · Xray подключён':'● Локальный VPN работает в фоне';portPrefs=s.ports||portPrefs;$("keep-general").checked=s.keepGeneral!==false;$("background-vpn").hidden=!s.general?.running||!(native()?.vpnReady?.()||desktopVPNActive);document.querySelectorAll("[data-proxy-mode]").forEach(b=>{const state=b.dataset.proxyMode==="telegram"?s.telegram:s.general;let mark=b.querySelector(".mode-live");if(!mark){mark=document.createElement("small");mark.className="mode-live";b.appendChild(mark)}mark.textContent=(state?.running?"● Работает":"○ Остановлен")+(b.dataset.proxyMode===s.mode?" · Выбран":"");mark.classList.toggle("live",!!state?.running)});$("keep-telegram").checked=s.keepTelegram!==false;$("background-tg").hidden=!s.telegram?.running;const tgLink=s.telegram?.running?s.telegram.link||"":"";$("background-tg-link").hidden=!tgLink;$("open-tg-background").href=desktop?"#telegram":tgLink;running=s.mode==="general"&&native()?.vpnReady?native().vpnReady():s.running;setProxyMode(s.mode||((s.mode==='')?'':'telegram'));if(currentMode==='general'){renderGeneral(s);paintTransition();return}if(!currentMode){$('toggle').disabled=true;$('state').textContent='Выберите режим';return}routeMode=s.routeMode||'auto';paintModes();$('route-current').textContent='Выбран: '+(routeModes.find(x=>x[0]===routeMode)?.[1]||routeMode)+' · Последнее соединение: '+(s.strategy||'ожидание');$('client-closed').textContent=s.clientClosed||0;$('tcp-fallback').checked=!!s.fallback;$('strategy-summary').textContent=routeMode==='auto'?'Авто':routeMode;$('strategy-name').textContent=s.strategy||'Ожидание соединения';$('strategy-rate').textContent=s.strategyRate>0?bytes(s.strategyRate)+'/с':'Недостаточно данных';$('strategy-latency').textContent=s.strategyLatency>0?Math.round(s.strategyLatency)+' мс':'—';$('strategy-switches').textContent=s.strategySwitches||0;$('state').textContent=running?'Прокси запущен':'Прокси остановлен';$('dot').classList.toggle('on',running);$('ring').classList.toggle('on',running);$('toggle').disabled=busy||!!native()?.transitioning?.();$('toggle').setAttribute('aria-label',running?'Остановить прокси':'Запустить прокси');$('endpoint').textContent='127.0.0.1:'+s.port;$('hint').textContent=running?(s.active?'Есть локальные соединения':'Ожидание подключения Telegram'):'Нажмите кнопку для запуска';proxyLink=s.link||'';$('link').textContent=proxyLink||'Ссылка появится после запуска';$('copy').disabled=!running;$('open').classList.toggle('disabled',!running);$('open').setAttribute('aria-disabled',String(!running));if(running){$('open').href=desktop?'#telegram':proxyLink}else{$('open').removeAttribute('href')};$('active').textContent=s.active;$('connections').textContent=s.wss+' / '+s.tcp;$('up').textContent=bytes(s.up);$('down').textContent=bytes(s.down);$('fallback').textContent=s.fallback?'Разрешён':'Выключен';$('total').textContent=s.total;$('errors').textContent=s.errors;$('interrupted').textContent=s.interrupted;$('diag-count').textContent=s.errors+' ошибок · '+s.interrupted+' обрывов';$('interrupt').hidden=!s.lastInterrupt;$('interrupt').textContent=s.lastInterrupt?'Последний обрыв: '+s.lastInterrupt:'';$('error').hidden=!s.lastError;$('error').textContent=s.lastError?'Последняя ошибка: '+s.lastError:'';paintTransition();}
async function request(path,method='GET'){const r=await fetch('api/'+path,{method,headers:method==='POST'?{'X-Tunnel-Control':'1'}:{},cache:'no-store'});if(!r.ok)throw Error(await r.text());return r.json()}
const channel=()=>$('update-channel').value;
function maybeOfferUpdate(){const r=updateResult;if(!desktop||native()||!r?.available||!r.asset||!$('modal').hidden||document.hidden||!currentMode||offeredUpdate===r.latest||$('update-link').classList.contains('disabled'))return;offeredUpdate=r.latest;confirmInPage('Доступно обновление '+r.latest+'. Установить сейчас?',async()=>{if(desktop)renderDesktop(await action('install'));else location.href=r.download||r.url});$('modal-title').textContent='Обновление доступно'}
function action(action,extra={}){return request('desktop?'+new URLSearchParams({action,channel:channel(),...extra}),'POST')}
function drawProgress(msg){const p=$("download-progress");p.hidden=!msg?.startsWith("Загрузка:");let m=msg?.match(/(\d+)%/);if(m)p.value=Number(m[1]);else p.removeAttribute("value")}
function renderDesktop(s){$('autostart-row').hidden=false;$('autostart').checked=!!s.autostart;$('startup-tray-row').hidden=!s.autostart;$('startup-tray').checked=!!s.autostart&&!!s.startupTray;$('startup-tray-title').textContent=s.startupDock?'Запускать свёрнутым в Dock':'Запускать свёрнутым в трей';desktopVPN=!!s.vpnEnabled;desktopVPNActive=!!s.vpnActive;desktopVPNError=s.vpnError||'';desktopVPNPackets=s.vpnPackets||'';$('desktop-vpn-option').hidden=!desktop;$('desktop-vpn').checked=desktopVPN;$('desktop-vpn').disabled=generalRunning||busy||modeBusy;updateVPNLabels();drawProgress(s.message);$('network-settings').hidden=false;$('network-settings').textContent='Открыть настройки сети';webResize=!!s.webResize;setDebug(s.debug);if(currentMode==='general'&&debug&&desktopVPNError){$('vpn-last-error').hidden=false;$('vpn-last-error').textContent=desktopVPNError}$('auto-row').hidden=false;$('auto-update').checked=s.auto;$('hide-app').hidden=!s.canHide;$('exit-app').hidden=false;$('install-status').hidden=!s.message;$('install-status').textContent=s.message||'';$('update-link').classList.toggle('disabled',s.busy);if(s.busy)$('update-link').setAttribute('aria-disabled','true');else $('update-link').removeAttribute('aria-disabled')}
async function refresh(){if(busy||polling||routeBusy||modeBusy)return;polling=true;const rev=routeRevision;try{const s=await request('status');if(!busy&&!routeBusy&&!modeBusy&&rev===routeRevision)render(s);if(desktop)renderDesktop(await request('desktop'));else if(native()&&native().getUpdateStatus){if(native().getDebug&&debug!==native().getDebug())setDebug(native().getDebug());const msg=native().getUpdateStatus();drawProgress(msg);$('install-status').textContent=msg||'';$('install-status').hidden=!msg}}catch(e){if(!busy&&!routeBusy&&rev===routeRevision){$('state').textContent='Ядро недоступно';$('toggle').disabled=true;$('open').removeAttribute('href');$('open').classList.add('disabled');$('open').setAttribute('aria-disabled','true');$('copy').disabled=true;proxyLink='';$('link').textContent='Ссылка недоступна'}}finally{polling=false;maybeOfferUpdate()}}
function paintTransition(){const pending=busy||modeBusy||!!native()?.transitioning?.()||Date.now()<nativePendingUntil;
 $('ring').classList.toggle('pending',pending);$('toggle').setAttribute('aria-busy',String(pending));
 if(pending){$('toggle').disabled=true;$('state').textContent=modeBusy?'Смена режима…':startingTarget===false?'Остановка…':'Подключение…';}else {startingTarget=null;$('toggle').disabled=!currentMode;}
}
$('toggle').addEventListener('click',async()=>{if(busy||modeBusy||!currentMode||native()?.transitioning?.())return;startingTarget=!running;if(native()?.toggleService){nativePendingUntil=Date.now()+1100;paintTransition();native().toggleService();setTimeout(refresh,1200);return}busy=true;paintTransition();try{render(await request(running?'stop':'start','POST'))}catch(e){notify(e.message)}finally{busy=false;paintTransition();refresh()}});
$('open').addEventListener('click',async e=>{if(!running){e.preventDefault();return}if(desktop){e.preventDefault();try{await action('telegram')}catch(e){notify(e.message)}}});
async function copyText(s){if(native()&&typeof native().copyLink==='function'){native().copyLink(s);return true}try{await navigator.clipboard.writeText(s);return true}catch(e){const t=document.createElement('textarea');t.className='copy-helper';t.value=s;t.readOnly=true;document.body.appendChild(t);t.select();let ok=false;try{ok=document.execCommand('copy')}finally{t.remove();window.getSelection()?.removeAllRanges()}return ok}}
$('copy').addEventListener('click',async()=>{let ok=false;try{ok=await copyText(proxyLink)}catch(e){};$('copy').textContent=ok?'Скопировано':'Не удалось';setTimeout(()=>$('copy').textContent='Копировать',1500)});
async function checkUpdate(fresh=false){if(checkBusy)return;checkBusy=true;const button=$('check-update'),link=$('update-link');button.disabled=true;link.hidden=true;$('update-status').textContent='Проверка GitHub…';const selected=channel();try{const r=await request('update?channel='+encodeURIComponent(selected)+(fresh?'&fresh=1':''),'POST');if(selected!==channel())return;updateResult=r;$('last-checked').textContent=r.checkedAt?'Проверено '+new Date(r.checkedAt).toLocaleString():'';$('version').textContent=r.current;$('update-summary').textContent=r.available?'Доступна '+r.latest:'Актуально';$('update-status').textContent=r.available?'Доступна '+r.latest+(r.asset?'':' (файл для этой платформы отсутствует)'):(r.latest?'Новых версий нет. Последняя: '+r.latest:'В этом канале пока нет публикаций');if(native()&&!r.available&&r.latest&&r.latest!==r.current){$('update-status').textContent='Версия '+r.latest+' старше установленной. Android требует совместимую подпись и больший versionCode.'}if(r.latest&&r.latest!==r.current){link.href=r.download||r.url;link.textContent=r.available&&r.asset&&(desktop||native())?'Установить':native()&&r.asset?'Проверить совместимость отката':r.download?'Скачать':'Открыть релиз';link.hidden=false}}catch(e){$('update-summary').textContent='Недоступно';$('update-status').textContent='Не удалось проверить обновления. Попробуйте позже.'}finally{button.disabled=false;checkBusy=false;if(selected!==channel())checkUpdate(true);else maybeOfferUpdate()}}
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
init();setInterval(refresh,2000);setInterval(()=>checkUpdate(true),30*60*1000);

$('tcp-fallback').addEventListener('change',async()=>{await routeCommand('action=tcp&enabled='+$('tcp-fallback').checked)});
$('reset-strategy').addEventListener('click',async()=>{await routeCommand('action=reset','История маршрутов сброшена')});

$('reconnect-route').addEventListener('click',()=>routeCommand('action=reconnect','Telegram переподключится к выбранному маршруту'));

function updateVPNLabels(){const vpn=!!native()?.openRules||desktopVPN;const general=currentMode==='general';$('general-setup').hidden=general&&vpn;$('vpn-description').hidden=!general||!vpn;if(general){$('mode-subtitle').textContent=vpn?'Локальный VPN':'Общий HTTP/HTTPS прокси';$('footer-mode').textContent=vpn?'Локальный VPN · TCP/UDP · TLS по правилам':'HTTP/HTTPS · локальный прокси, не VPN'}if(desktop){document.querySelectorAll('[data-proxy-mode=general]').forEach(b=>{if(b.firstChild?.nodeType===Node.TEXT_NODE)b.firstChild.nodeValue=desktopVPN?'Локальный VPN':'Общий прокси';const strong=b.querySelector('strong');if(strong)strong.textContent=desktopVPN?'Локальный VPN':'Общий прокси';const desc=b.querySelector('span');if(desc)desc.textContent=desktopVPN?'Сайты и приложения · правила VPN':'HTTP/HTTPS для сайтов и приложений'})}}
function setProxyMode(mode){
 if(currentMode===mode)return;
 const hadMode=!!currentMode;currentMode=mode;rulesLoaded=false;
 if(hadMode){const dash=document.querySelector('.dashboard');dash.classList.remove('mode-enter');void dash.offsetWidth;dash.classList.add('mode-enter');}
 const general=mode==='general';
 document.body.classList.toggle('general-mode',general);
 $('first-mode').hidden=!!mode;
 $('tg-connect').hidden=general||!mode;
 $('general-connect').hidden=!general;
 $('general-rules').hidden=!general||!!native()?.openRules;
 $('native-routing').hidden=!general||!native()?.openRules;
 if(native()?.openRules){$('first-mode').hidden=true;$('general-setup').hidden=true;$('vpn-description').hidden=!general;}
 $('open-routes').hidden=!mode;buildRoutes();for(const id of ['tg-fallback-stat','tg-closed-stat','tg-interrupt-stat'])$(id).hidden=general;for(const id of ['general-tgwss-stat','general-httpsrecovered-stat','general-direct-stat','general-modified-stat','general-udp443-stat','general-tcpfallback-stat','general-doh-stat','general-dns-stat','general-dialtimeouts-stat','general-dialdeferred-stat','general-tlsretry-stat','general-tlssuppressed-stat','general-tlsfailures-stat','general-tlsnames-stat','general-notls-stat'])$(id).hidden=!general;$('general-dns-error').hidden=true;$('general-tcp-timeout-error').hidden=true;$('general-tls-error').hidden=true;$('strategy-rate-label').textContent=general?'Автовыбор: TLS-ответы / неудачи':'Последняя измеренная скорость';
 $('mode-subtitle').textContent=general?(native()?.openRules?'Локальный VPN':'Общий HTTP/HTTPS прокси'):'Локальный MTProto · WSS';
 $('footer-mode').textContent=general?(native()?.openRules?'Локальный VPN · TCP/UDP · TLS по правилам':'HTTP/HTTPS · локальный прокси, не VPN'):'Локальный MTProto · не VPN';
 $('connections-label').textContent=general?'Обработка / напрямую':'WSS / TCP';
 document.querySelectorAll('[data-proxy-mode]').forEach(b=>b.setAttribute('aria-pressed',String(b.dataset.proxyMode===mode)));
 setDebug(debug);updateVPNLabels();
 if(general&&!native()?.openRules)loadRules();
}
$('xray-live').onclick=()=>window.openXray();
function renderXray(g){
 const x=g.xray, card=$('xray-live');
 card.hidden=!x || x.state==='off';
 if(card.hidden)return;
 const state=g.running?x.state:'stopped';
 card.dataset.state=state;
 const label={connected:'Подключён',waiting:'Ждём ответ',idle:'Ожидание трафика',failed:'Нет ответа',stopped:'Туннель остановлен'};
 $('xr-state').textContent='Xray · '+label[state];
 $('xr-traffic').textContent='Сервер №'+x.server+(g.running?' · ↓ '+bytes(x.down)+' · ↑ '+bytes(x.up):'')+(state==='connected'?' · Потоков с ответом: '+x.answered:'');
}
function renderGeneral(s){
 renderXray(s.general||{});
 const g=s.general||{},route=g.route||{},vpn=!!native()?.openRules||desktopVPN;generalRunning=!!g.running;$('desktop-vpn').disabled=generalRunning||busy||modeBusy;updateVPNLabels();
 $('state').textContent=vpn?(native()?.transitioning?.()?'Переключение…':desktop&&desktopVPNError?'Ошибка VPN: '+desktopVPNError:desktop&&running&&!desktopVPNActive?'VPN не активен · остановите режим':running?'Локальный VPN запущен':'Локальный VPN остановлен'):(running?'Общий прокси запущен':'Общий прокси остановлен');
 $('dot').classList.toggle('on',running);$('ring').classList.toggle('on',running);$('toggle').disabled=busy||modeBusy||!!native()?.transitioning?.();
 $('toggle').setAttribute('aria-label',vpn?(running?'Остановить Локальный VPN':'Запустить Локальный VPN'):(running?'Остановить общий прокси':'Запустить общий прокси'));
 generalAddress='127.0.0.1:'+g.port;appAddress='127.0.0.1:'+g.appPort;
 $('endpoint').textContent=vpn?'Локальный VPN':generalAddress;$('general-address').textContent=generalAddress;$('app-address').textContent=appAddress;
 $('copy-general').disabled=!running;$('copy-app').disabled=!running;
 $('hint').textContent=running?(vpn?'TCP/UDP · правила обработки TLS':'Ожидание HTTP/HTTPS-соединений'):'Нажмите кнопку для запуска';
 $('active').textContent=g.active||0;$('connections').textContent=(g.selected||0)+' / '+(g.direct||0);
 $('up').textContent=bytes(g.up||0);$('down').textContent=bytes(g.down||0);
 routeMode=g.rules?.technique||'auto';paintModes();$('route-current').textContent='Выбран: '+(generalRouteModes.find(x=>x[0]===routeMode)?.[1]||routeMode)+' · Последний: '+(generalRouteModes.find(x=>x[0]===route.last)?.[1]||'ожидание');
 $('strategy-name').textContent='Последний маршрут: '+(generalRouteModes.find(x=>x[0]===route.last)?.[1]||'нет данных');$('strategy-rate').textContent=(route.successes||0)+' / '+(route.failures||0);$('strategy-latency').textContent=route.latency>0?Math.round(route.latency)+' мс':'—';$('strategy-switches').textContent=route.switches||0;$('strategy-summary').textContent=(routeMode==='auto'?'Авто · '+(route.hosts||0)+' адресов':generalRouteModes.find(x=>x[0]===routeMode)?.[1]||routeMode);
 $('total').textContent=g.total||0;$('errors').textContent=g.errors||0;$('general-tgwss').textContent=(g.telegramWSS||0)+' / '+(g.telegramFailed||0);$('general-httpsrecovered').textContent=g.httpsRecovered||0;$('general-direct').textContent=g.direct||0;$('general-modified').textContent=g.modified||0;$('general-udp443').textContent=(g.udp443Replies||0)+' / '+(g.udp443||0);$('general-tcpfallback').textContent=g.tcpFallbackPackets||0;$('general-doh').textContent=(g.dnsProvider||'—')+' · '+(g.dnsFallbacks||0);$('general-dns').textContent=g.dnsErrors||0;$('general-dialtimeouts').textContent=g.tcpDialTimeouts||0;$('general-dialdeferred').textContent=g.tcpDialDeferred||0;$('general-tlsretry').textContent=(g.tlsRecovered||0)+' / '+(g.tlsRetries||0);$('general-tlssuppressed').textContent=g.tlsRetrySuppressed||0;$('general-tlsfailures').textContent=g.tlsFirstFailures||0;$('general-tcp-timeout-error').hidden=!g.lastTCPTimeout;$('general-tcp-timeout-error').textContent=g.lastTCPTimeout?'TCP: '+g.lastTCPTimeout:'';$('general-tls-error').hidden=!g.lastTLSFailure;$('general-tls-error').textContent=g.lastTLSFailure?'TLS: '+g.lastTLSFailure:'';$('general-dns-error').hidden=!g.lastDNSError;$('general-dns-error').textContent=g.lastDNSError?'DNS: '+g.lastDNSError:'';$('general-tlsnames').textContent=g.tlsNames||0;$('general-notls').textContent=g.selectedNoTLS||0;$('diag-count').textContent=(g.errors||0)+' ошибок';$('interrupt').hidden=true;$('error').hidden=!g.lastError;$('error').textContent=g.lastError?'Последняя ошибка: '+g.lastError:'';
 $('technique').value=routeMode;
 $('processed-count').textContent='TLS изменено: '+(g.modified||0)+' · Ошибок: '+(g.errors||0);$('vpn-packets').hidden=!debug||!vpn;$('vpn-packets').textContent='IP-пакеты вход/выход: '+(native()?.vpnPackets?.()||desktopVPNPackets||'—');$('vpn-last-error').hidden=!debug||!(g.lastError||desktopVPNError);$('vpn-last-error').textContent=g.lastError||desktopVPNError||'';
}
function updateServiceCount(){const all=document.querySelectorAll('[data-group]');$('service-count').textContent=[...all].filter(e=>e.dataset.route!=='0').length+' / '+all.length}
$('preset-groups').addEventListener('change',updateServiceCount);
function showTargetSelection(){$('target-selection').hidden=$('all-traffic').checked}
$('all-traffic').addEventListener('change',showTargetSelection);
async function loadRules(){
 if(rulesLoaded)return;
 try{const r=await request('general');if(currentMode!=='general')return;const cfg=r.status.general.rules;const root=$('preset-groups');root.replaceChildren();
 for(const group of r.presets){
  const el=document.createElement('button');el.className='preset-row';el.dataset.group=group.name;
  const title=document.createElement('span'), status=document.createElement('small');
  title.textContent=group.name;el.append(title,status);el.title=group.domains.join(', ');
  function show(n){
   el.dataset.route=String(n);
   status.textContent=['☐ Напрямую','☑ Обфускация','◆ VPN · Xray'][n];
   el.setAttribute('aria-label',group.name+' · '+status.textContent);
  }
  show(cfg.xrayGroups?.includes(group.name)?2:cfg.groups.includes(group.name)?1:0);
  el.onclick=()=>{show((Number(el.dataset.route)+1)%3);updateServiceCount()};
  root.append(el);
 }
 $('custom-rules').value=cfg.custom.join('\n');$('technique').value=cfg.technique;$('prefer-tcp').checked=!!cfg.preferTCP;$('all-traffic').checked=!!cfg.allTraffic;updateServiceCount();showTargetSelection();
 $('rule-count').textContent=cfg.allTraffic?'Весь трафик':(cfg.groups.length+(cfg.xrayGroups||[]).length)+' групп · '+cfg.custom.length+' правил';rulesLoaded=true;
 }catch(e){notify(e.message)}
}
$('save-rules').addEventListener('click',async()=>{if(!rulesLoaded)return;const b=$('save-rules');b.disabled=true;try{const cfg={xrayGroups:[...document.querySelectorAll('[data-group][data-route="2"]')].map(e=>e.dataset.group),groups:[...document.querySelectorAll('[data-group][data-route="1"]')].map(e=>e.dataset.group),custom:$('custom-rules').value.split(/[\n,;]+/).map(x=>x.trim()).filter(Boolean),technique:routeMode,preferTCP:$('prefer-tcp').checked,allTraffic:$('all-traffic').checked};const r=await fetch('api/general',{method:'POST',headers:{'X-Tunnel-Control':'1','Content-Type':'application/json'},body:JSON.stringify(cfg)});if(!r.ok)throw Error(await r.text());render(await r.json());rulesLoaded=false;await loadRules();notify('Правила сохранены')}catch(e){notify(e.message)}finally{b.disabled=false}});
function showModeList(open){$('mode-list').hidden=!open;$('mode-button').setAttribute('aria-expanded',String(open))}
$('mode-button').addEventListener('click',()=>showModeList($('mode-list').hidden));
document.addEventListener('click',e=>{if(!e.target.closest('.brand'))showModeList(false)});
document.querySelectorAll('[data-proxy-mode]').forEach(b=>b.addEventListener('click',async()=>{if(modeBusy||routeBusy||b.dataset.proxyMode===currentMode)return;modeBusy=true;paintTransition();routeRevision++;showModeList(false);document.querySelectorAll('[data-proxy-mode]').forEach(x=>x.disabled=true);try{const s=await request('mode?mode='+b.dataset.proxyMode,'POST');render(s);if(native()?.modeChanged)native().modeChanged();notify(s.mode==='general'?(desktopVPN?'Локальный VPN выбран':'Общий прокси выбран'):'TG прокси выбран')}catch(e){notify(e.message)}finally{modeBusy=false;paintTransition();routeRevision++;document.querySelectorAll('[data-proxy-mode]').forEach(x=>x.disabled=false);refresh()}}));
$('open-tg-background').addEventListener('click',async e=>{if(desktop){e.preventDefault();try{await action('telegram')}catch(e){notify(e.message)}}});
$('copy-tg-background').addEventListener('click',async()=>{try{const s=await request('status');if(s.telegram?.link&&await copyText(s.telegram.link))notify('Ссылка скопирована')}catch(e){notify(e.message)}});
$('copy-general').addEventListener('click',async()=>{if(await copyText(generalAddress))notify('Адрес скопирован')});
$('copy-app').addEventListener('click',async()=>{if(await copyText(appAddress))notify('Адрес приложения скопирован')});
$('network-settings').hidden=!native()?.wifiSettings;
$('network-settings').addEventListener('click',()=>{if(desktop)action('network-settings').catch(e=>notify(e.message));else native()?.wifiSettings?.()});

$('desktop-vpn').addEventListener('change',async()=>{const b=$('desktop-vpn');b.disabled=true;try{renderDesktop(await action('system-vpn',{enabled:b.checked}));await refresh()}catch(e){b.checked=desktopVPN;notify(e.message)}finally{b.disabled=generalRunning||busy||modeBusy}});
$('native-rules').addEventListener('click',()=>native()?.openRules?.());

$("keep-telegram").addEventListener("change",async()=>{try{render(await request("keep-telegram?enabled="+$("keep-telegram").checked,"POST"))}catch(e){notify(e.message);refresh()}});

$("keep-general").addEventListener("change",async()=>{try{render(await request("keep-general?enabled="+$("keep-general").checked,"POST"))}catch(e){notify(e.message);refresh()}});
$('save-ports').addEventListener('click',async()=>{if(!debug)return;const p={};for(const k of ['tg','general','app','panel']){const f=$('port-'+k);if(!f.checkValidity()){notify('Порт должен быть от 0 до 65535');return}p[k]=Number(f.value||0)}$('save-ports').disabled=true;try{const r=await fetch('api/ports',{method:'POST',headers:{'X-Tunnel-Control':'1','Content-Type':'application/json'},body:JSON.stringify(p)});if(!r.ok)throw Error(await r.text());render(await r.json());$('ports-result').textContent='Сервер сохранён. Перезапустите приложение.'}catch(e){$('ports-result').textContent=e.message}finally{$('save-ports').disabled=false}});

// Click/tap pins help; mouse hover previews it without changing the setting.
{const trigger=$('vpn-help-toggle'),copy=$('vpn-help-text');let pinned=false,hover=false;const paint=()=>{const open=pinned||hover;copy.hidden=!open;trigger.setAttribute('aria-expanded',String(open))};trigger.addEventListener('click',()=>{pinned=!pinned;paint()});trigger.addEventListener('pointerenter',e=>{if(e.pointerType==='mouse'){hover=true;paint()}});trigger.addEventListener('pointerleave',()=>{hover=false;paint()});trigger.addEventListener('keydown',e=>{if(e.key==='Escape'){pinned=false;hover=false;paint()}})}

$('copy-errors').addEventListener('click',async()=>{if(!debug)return;try{if(native()?.copyErrors){native().copyErrors(currentMode);return}const r=await request('error-journal?profile='+encodeURIComponent(currentMode),'POST');if(await copyText(r.journal))notify('Журнал скопирован');else notify('Не удалось скопировать журнал')}catch(e){notify(e.message)}});

async function saveStartup(event){
 const main=$('autostart'),tray=$('startup-tray'),enabled=main.checked,changed=event.target,old=!changed.checked;
 main.disabled=tray.disabled=true;
 try{renderDesktop(await action('autostart',{enabled,tray:enabled&&tray.checked}));notify('Настройки автозагрузки сохранены')}
 catch(e){changed.checked=old;notify(e.message)}
 finally{main.disabled=tray.disabled=false}
}
$('autostart').addEventListener('change',saveStartup);
$('startup-tray').addEventListener('change',saveStartup);

;(()=>{
 const el=id=>document.getElementById('xr-'+id);
 let busy=false,selected=0,confirmRemove=false;
 function display(v){
  const names=v.Names||[];
  el('pending').replaceChildren(...(v.Pending||[]).map((host,Index)=>{
   const row=document.createElement('div'), label=document.createElement('p'), retry=document.createElement('button'), forget=document.createElement('button');
   label.textContent=host+' · Подписка не загружена';
   retry.textContent='Повторить';forget.textContent='Удалить ссылку';
   retry.onclick=()=>run('retry',{Index});forget.onclick=()=>run('forget',{Index});
   row.append(label,retry,forget);return row;
  }));
  el('profile').hidden=!names.length;
  el('add').open=!names.length;
  el('auto').checked=!v.Manual;
  el('clear').hidden=v.Paused;
  const list=el('list');
  function choose(i){
   selected=i;confirmRemove=false;
   for(const [j,item] of Array.from(list.children).entries())item.setAttribute('aria-pressed',String(j===i));
   el('details').textContent=v.Details?.[i]||'';
   el('refresh').hidden=!v.Feeds?.[i];
   el('remove').textContent=v.Feeds?.[i]?'Удалить подписку со всеми серверами':'Удалить ключ';
  }
  list.replaceChildren(...names.map((name,i)=>{
   const item=document.createElement('button'),label=document.createElement('strong'),source=document.createElement('small');
   label.textContent=name;source.textContent=(i===v.Index&&!v.Paused?'● Активен · ':'')+v.Sources[i];
   item.append(label,source);item.onclick=()=>choose(i);return item;
  }));
  choose(v.Index);
  if(names.length)list.scrollTop=list.children[selected].offsetTop-list.offsetTop;
  el('info').textContent=!names.length?(v.Pending?.length?'Сохранено ссылок без серверов · '+v.Pending.length:'Добавьте первый профиль'):(v.Paused?'Профиль отключён':'Выбран · '+names[v.Index])+' · Серверов: '+names.length;
 }
 async function run(Action,options={}){
  if(busy)return;
  busy=true;
  const info=el('info');
  info.textContent=Action==='get'?'Загрузка…':(['retry','refresh'].includes(Action)?'Загружаем подписку…':'Применяем…');
  const controls=()=>el('modal').querySelectorAll('button:not(#xr-close),input');
  controls().forEach(b=>b.disabled=true);
  try{
   const response=await fetch('api/xray',{method:'POST',headers:{'X-Tunnel-Control':'1','Content-Type':'application/json'},body:JSON.stringify({Action,...options}),cache:'no-store'});
   if(!response.ok)throw Error(await response.text());
   const v=await response.json();
   if(Action==='import'||Action==='get')el('value').value='';
   display(v);
   if(v.Warning){info.textContent=v.Warning;info.scrollIntoView({block:'nearest'})}
  }catch(e){
   if(Action==='auto')el('auto').checked=!el('auto').checked;
   info.textContent=e.message; info.scrollIntoView({block:'nearest'});
  }finally{busy=false;controls().forEach(b=>b.disabled=false)}
 }
 window.openXray=()=>{el('modal').hidden=false;document.body.classList.add('modal-open');el('close').focus();run('get')};
 el('settings').onclick=()=>{closeSettings();window.openXray()};
 el('close').onclick=()=>{el('value').value='';el('modal').hidden=true;document.body.classList.remove('modal-open')};
 el('paste').onclick=async()=>{
  try{const text=await navigator.clipboard.readText();if(!el('modal').hidden&&!busy)el('value').value=text.trim()}
  catch{el('value').focus();el('info').textContent='Удерживайте поле и нажмите «Вставить»'}
 };
 el('import').onclick=()=>run('import',{Value:el('value').value.trim()});
 el('refresh').onclick=()=>run('refresh',{Index:selected});
 el('clear').onclick=()=>run('clear');
 el('apply').onclick=()=>run('apply',{Index:selected});
 el('auto').onchange=()=>run('auto',{Manual:!el('auto').checked});
 el('remove').onclick=()=>{
  if(confirmRemove)run('remove',{Index:selected});
  else{confirmRemove=true;el('remove').textContent='Подтвердить удаление'}
 };
 el('modal').addEventListener('keydown',e=>{if(e.key==='Escape'){e.stopPropagation();el('close').click()}});
})();
