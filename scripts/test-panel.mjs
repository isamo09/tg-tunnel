// Linux CI browser smoke test. Uses only Node's built-in CDP WebSocket and installed Chrome.
import {spawn} from 'node:child_process';
import fs from 'node:fs/promises';
import os from 'node:os';
import path from 'node:path';
import assert from 'node:assert/strict';
const sleep=ms=>new Promise(r=>setTimeout(r,ms));
const dir=await fs.mkdtemp(path.join(os.tmpdir(),'tg-panel-'));
const proxy=spawn(process.argv[2],['-port','0','-web-port','0'],{env:{...process.env,XDG_CONFIG_HOME:dir},stdio:['ignore','pipe','pipe']});
let output='';proxy.stdout.on('data',x=>output+=x.toString());proxy.stderr.on('data',x=>output+=x.toString());
let chrome,ws;
try{
 let url;
 for(let i=0;i<100&&!url;i++){url=output.match(/http:\/\/127\.0\.0\.1:\d+\/[a-f0-9]+\//)?.[0];if(!url)await sleep(100)}
 assert.ok(url,'local panel did not start');
 const chromeBin=process.env.CHROME_BIN||'google-chrome';
 let port,chromeLog='';
 // Hosted runners can be slow to start Chrome. Keep the actual UI test
 // mandatory; retry only browser launch, never an assertion in the test.
 for(let attempt=0;attempt<2&&!port;attempt++){
   const profile=dir+'/chrome-'+attempt;
   chrome=spawn(chromeBin,['--headless','--no-sandbox','--disable-gpu','--disable-dev-shm-usage','--no-first-run','--no-default-browser-check','--remote-debugging-port=0','--user-data-dir='+profile,'--window-size=1100,850','about:blank'],{stdio:['ignore','ignore','pipe']});
   let launchError='';
   chrome.on('error',e=>{launchError=e.message});
   chrome.stderr.on('data',x=>{chromeLog=(chromeLog+x.toString()).slice(-8000)});
   for(let i=0;i<450&&!port&&!launchError&&chrome.exitCode===null;i++){
     try{port=(await fs.readFile(profile+'/DevToolsActivePort','utf8')).split('\n')[0]}catch{}
     if(!port)await sleep(100)
   }
   if(!port){chrome.kill();chromeLog+='\nLaunch '+attempt+': '+launchError;await sleep(300)}
 }
 assert.ok(port,'Chrome CDP did not start: '+chromeLog);
 const pages=await (await fetch('http://127.0.0.1:'+port+'/json/list')).json();
 ws=new WebSocket(pages.find(p=>p.type==='page').webSocketDebuggerUrl);
 await new Promise((ok,fail)=>{ws.addEventListener('open',ok,{once:true});ws.addEventListener('error',fail,{once:true})});
 let id=0;const inflight=new Map();
 ws.addEventListener('message',e=>{const r=JSON.parse(e.data);if(r.id&&inflight.has(r.id)){const f=inflight.get(r.id);inflight.delete(r.id);r.error?f.reject(r.error):f.resolve(r.result)}});
 const send=(method,params={})=>new Promise((resolve,reject)=>{const n=++id;inflight.set(n,{resolve,reject});ws.send(JSON.stringify({id:n,method,params}))});
 const evalJS=async expression=>{const r=await send('Runtime.evaluate',{expression,returnByValue:true,awaitPromise:true});if(r.exceptionDetails)throw Error(JSON.stringify(r.exceptionDetails));return r.result.value};
 await send('Emulation.setDeviceMetricsOverride',{width:1100,height:800,deviceScaleFactor:1,mobile:false});
 await send('Page.navigate',{url});
 let ready=false;for(let i=0;i<100&&!ready;i++){try{ready=await evalJS("!!document.getElementById('toggle')&&!document.getElementById('toggle').disabled")}catch{};if(!ready)await sleep(100)}
 assert.ok(ready,'panel did not render');
 assert.equal(await evalJS("document.getElementById('diagnostics').hidden"),true);
 const before=await evalJS("document.querySelector('.hero').getBoundingClientRect().height");
 await evalJS("document.getElementById('menu-button').click();document.getElementById('debug-toggle').click()");
 assert.equal(await evalJS("document.getElementById('diagnostics').hidden"),false);
 assert.equal(await evalJS("!!document.getElementById('copy-errors')"),true);
 assert.match(await evalJS("fetch('api/error-journal?profile=telegram',{method:'POST',headers:{'X-Tunnel-Control':'1'}}).then(r=>r.json()).then(s=>s.journal)"),/^MTProto:/);
 assert.match(await evalJS("fetch('api/error-journal?profile=general',{method:'POST',headers:{'X-Tunnel-Control':'1'}}).then(r=>r.json()).then(s=>s.journal)"),/^VPN:/);
 assert.equal(await evalJS("fetch('api/error-journal?profile=general',{method:'POST',headers:{'X-Tunnel-Control':'1'}}).then(r=>r.json()).then(s=>s.journal.includes('MTProto:'))"),false);

 await evalJS("document.getElementById('diagnostics').open=true;document.getElementById('strategies').open=true");
 assert.equal(await evalJS("document.querySelector('.hero').getBoundingClientRect().height"),before,'hero stretched by debug accordion');
 await evalJS("document.getElementById('open-routes').click();document.querySelector('[data-route=IPv4]').click()");
 await sleep(2500);
 assert.equal(await evalJS("document.querySelector('[data-route=IPv4]').getAttribute('aria-pressed')"),'true');
 assert.match(await evalJS("document.getElementById('route-current').textContent"),/Выбран: IPv4/);
 assert.equal(await evalJS("fetch('api/status').then(r=>r.json()).then(s=>s.routeMode)"),'IPv4');
 await evalJS("document.getElementById('modal-close').click();document.getElementById('menu-button').click();document.getElementById('open-updates').click()");
 assert.equal(await evalJS("document.getElementById('updates-pane').hidden"),false);
 await evalJS("document.getElementById('modal-close').click();document.getElementById('mode-button').click();document.querySelector('#mode-list [data-proxy-mode=general]').click()");
 let generalReady=false;for(let i=0;i<60&&!generalReady;i++){generalReady=await evalJS("document.body.classList.contains('general-mode') && !!document.querySelector('[data-group]')");if(!generalReady)await sleep(100)}
 assert.ok(generalReady,'general mode failed');
 assert.deepEqual(await evalJS(`(()=>{
  const states=['idle','waiting','connected','failed','off'];
  return states.map(state=>{
   renderXray({running:true,xray:{state,server:2,down:2048,up:256,answered:1}});
   const card=document.getElementById('xray-live');
   return card.hidden?'off':card.dataset.state+':'+document.getElementById('xr-state').textContent;
  });
 })()`),['idle:Xray · Ожидание трафика','waiting:Xray · Ждём ответ','connected:Xray · Подключён','failed:Xray · Нет ответа','off']);
 assert.equal(await evalJS(`(()=>{const b=document.querySelector('[data-group="ChatGPT"]');let seq=b.dataset.route;for(let i=0;i<3;i++){b.click();seq+=b.dataset.route}return seq})()`),'2012');
 assert.equal(await evalJS("!!document.getElementById('xr-groups')"),false);
 assert.equal(await evalJS("document.getElementById('vpn-help-text').hidden"),true);
 await evalJS("document.getElementById('vpn-help-toggle').click()");
 assert.equal(await evalJS("document.getElementById('vpn-help-text').hidden"),false);
 await evalJS("document.getElementById('vpn-help-toggle').click()");
 assert.equal(await evalJS("document.getElementById('vpn-help-text').hidden"),true);
 assert.equal(await evalJS("fetch('api/status').then(r=>r.json()).then(s=>s.running)"),false);
 assert.equal(await evalJS("document.getElementById('tg-connect').hidden"),true);
 assert.equal(await evalJS("fetch('api/status').then(r=>r.json()).then(s=>s.mode)"),'general');
 assert.equal(await evalJS("document.getElementById('diagnostics').hidden"),false);
 assert.equal(await evalJS("document.getElementById('strategies').hidden"),false);
 await evalJS("document.getElementById('general-rules').open=false");
 assert.equal(await evalJS("document.getElementById('general-rules').open"),false);
 await evalJS("document.getElementById('general-rules').open=true;document.getElementById('open-routes').click();document.querySelector('[data-route=split]').click()");
 let generalRoute=false;for(let i=0;i<60&&!generalRoute;i++){generalRoute=await evalJS("fetch('api/status').then(r=>r.json()).then(s=>s.general.rules.technique==='split' && document.querySelector('[data-route=split]').getAttribute('aria-pressed')==='true')");if(!generalRoute)await sleep(100)}
 assert.ok(generalRoute,'general route was not persisted');
 assert.equal(await evalJS("document.querySelector('[data-route=split]').getAttribute('aria-pressed')"),'true');
 assert.equal(await evalJS("document.getElementById('reconnect-route').hidden"),true);
 await evalJS("document.getElementById('modal-close').click()");

 await evalJS("document.getElementById('custom-rules').value='*.example.org';document.getElementById('save-rules').click()");
 let saved=false;for(let i=0;i<60&&!saved;i++){saved=await evalJS("fetch('api/status').then(r=>r.json()).then(s=>s.general.rules.custom.includes('*.example.org'))");if(!saved)await sleep(100)}
 assert.ok(saved,'custom rule not saved');
 await evalJS("document.getElementById('mode-button').click();document.querySelector('#mode-list [data-proxy-mode=telegram]').click()");
 let telegramReady=false;for(let i=0;i<60&&!telegramReady;i++){telegramReady=await evalJS("!document.body.classList.contains('general-mode') && !document.getElementById('tg-connect').hidden");if(!telegramReady)await sleep(100)}
 assert.ok(telegramReady,'Telegram mode did not restore');
 await evalJS("document.getElementById('mode-button').click();document.querySelector('#mode-list [data-proxy-mode=general]').click()");
 let restored=false;for(let i=0;i<60&&!restored;i++){restored=await evalJS("document.body.classList.contains('general-mode') && document.getElementById('custom-rules').value==='*.example.org'");if(!restored)await sleep(100)}
 assert.ok(restored,'rules not restored');
 await send('Emulation.setDeviceMetricsOverride',{width:390,height:780,deviceScaleFactor:1,mobile:true});
 assert.equal(await evalJS("document.documentElement.scrollWidth <= innerWidth"),true,'mobile horizontal overflow');
 console.log('Panel smoke passed: debug, independent columns, route selection, update modal, general profile, rule persistence and mobile width');
}finally{ws?.close();chrome?.kill();proxy.kill();await sleep(200);await fs.rm(dir,{recursive:true,force:true}).catch(()=>{})}
