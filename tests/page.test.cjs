'use strict';
const {test} = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const {randomUUID} = require('node:crypto');
const html = fs.readFileSync(process.env.USAGE_STATS_TEST_PAGE, 'utf8');
const script = html.match(/<script>([\s\S]*?)<\/script>/)[1];
const origin = 'https://cpa.test.invalid';
const agent = 'isolated-page-test';
const testKey = randomUUID();
function savedAuth({version=2, remember=true, base=origin, key=testKey}={}) {
  const state = {apiBase:base,rememberPassword:remember};
  if(remember) state.managementKey=key;
  const raw = Buffer.from(JSON.stringify({state,version:0}));
  const salt = Buffer.from('cli-proxy-api-webui::secure-storage|cpa.test.invalid'+(version===1?'|'+agent:''));
  for(let i=0;i<raw.length;i++) raw[i]^=salt[i%salt.length];
  return 'enc::v'+version+'::'+raw.toString('base64');
}
const fixture = (url) => {
  const path = new URL(url, origin).pathname.split('/').pop();
  return ({summary:{events:2,inputTokens:1000,outputTokens:200,totalTokens:1200,estimatedCostUsd:0.5},timeseries:{points:[]},models:{models:[]},health:{healthy:true,collector:{}},'exchange-rate':{rate:1400},pricing:{rules:[]},cleanup:{deletedEvents:0,aggregatedDays:0}})[path] || {};
};
function boot(options={}) {
  const storage=new Map(Object.entries({'cli-proxy-auth':savedAuth(),'isLoggedIn':'true',...options.storage}));
  const requests=[],writes=[],elements=new Map(),windowEvents=new Map();
  const canvas=new Proxy({createLinearGradient:()=>({addColorStop(){}}),measureText:()=>({width:20})},{get:(o,k)=>k in o?o[k]:(()=>{})});
  function element(id) {
    if(elements.has(id)) return elements.get(id);
    const classes=new Set(['content','auth-section','key-source-pill'].includes(id)?['hidden']:[]);
    const events=new Map();
    const e={value:id==='range-select'?'7d':'',checked:false,textContent:'',innerHTML:'',className:'',style:{},clientWidth:400,clientHeight:170,children:[],events,
      classList:{add:c=>classes.add(c),remove:c=>classes.delete(c),contains:c=>classes.has(c),toggle:(c,b)=>b?classes.add(c):classes.delete(c)},
      addEventListener:(n,fn)=>events.set(n,fn),appendChild(c){this.children.push(c);},getContext:()=>canvas,showModal(){this.open=true;},close(){this.open=false;}};
    elements.set(id,e);return e;
  }
  const win={devicePixelRatio:1,addEventListener:(n,fn)=>windowEvents.set(n,fn)};
  win.parent=options.crossOrigin?{get location(){throw new Error('SecurityError');}}:win;
  const storageAPI={getItem:k=>storage.get(k)??null,setItem:(k,v)=>{writes.push(k);storage.set(k,v);},removeItem:k=>{writes.push(k);storage.delete(k);}};
  const ctx=vm.createContext({URL,Headers,AbortController,AbortSignal:options.abortSignal||AbortSignal,TextEncoder,TextDecoder,location:new URL(origin+'/v0/resource/plugins/usage-statistics/usage'),navigator:{userAgent:agent},window:win,document:{getElementById:element,createElement:()=>element('notice-'+elements.size)},localStorage:storageAPI,sessionStorage:{getItem:()=>null,setItem:(k)=>writes.push(k)},atob:s=>Buffer.from(s,'base64').toString('binary'),setTimeout:options.setTimeout||setTimeout,clearTimeout:options.clearTimeout||clearTimeout,confirm:()=>true,
    fetch:async(url,opts)=>{requests.push({url,opts});if(options.fetch)return options.fetch(url,opts,requests.length);return {status:200,ok:true,json:async()=>fixture(url)};}});
  vm.runInContext(script,ctx,{timeout:3000});
  return {ctx,storage,requests,writes,elements,windowEvents,element,run:code=>vm.runInContext(code,ctx,{timeout:3000})};
}
async function settle(){for(let i=0;i<12;i++)await new Promise(setImmediate);}

test('saved v2 Management Center login automatically loads the dashboard without a key form',async()=>{
  const page=boot();await settle();
  assert.equal(page.requests.length,6,'all six dashboard requests should load automatically');
  assert.equal(page.element('content').classList.contains('hidden'),false);
  assert.equal(page.element('status-pill').textContent,'연결됨');
  assert.doesNotMatch(html,/id="(?:mgmt-key|connect-btn|auth-section)"/);
  assert.deepEqual(page.writes,[],'plugin must not persist credentials');
});

test('only an active remembered login for this origin is eligible; never fall back to legacy standalone keys',async()=>{
  const invalid=[
    {'cli-proxy-auth':null},
    {'isLoggedIn':null},
    {'cli-proxy-auth':savedAuth({remember:false})},
    {'cli-proxy-auth':savedAuth({base:'https://other.test.invalid'})},
    {'cli-proxy-auth':savedAuth({base:origin+'/different-proxy'})},
    {'cli-proxy-auth':'enc::v3::unsupported'},
    {'cli-proxy-auth':'enc::v2::broken'},
    {'cli-proxy-auth':JSON.stringify({state:{managementKey:testKey}})},
    {'cli-proxy-auth':null,'managementKey':testKey},
  ];
  for(const storage of invalid){
    const p=boot({storage});await settle();
    assert.equal(p.requests.length,0,'ineligible login must not be submitted to any API');
    assert.equal(p.element('content').classList.contains('hidden'),true);
    assert.match(p.element('msg').children.at(-1)?.textContent||'',/Management Center/);
  }
  const cross=boot({crossOrigin:true});await settle();
  assert.equal(cross.requests.length,0,'cross-origin embedding must fail closed');
  const legacy=boot({storage:{'cli-proxy-auth':savedAuth({version:1})}});await settle();
  assert.equal(legacy.requests.length,6,'verified v1 remembered login remains compatible');
});

test('requests stay inside the authenticated plugin API and never forward credentials across redirects',async()=>{
  const p=boot();await settle();
  const first=p.requests[0];
  assert.equal(first.opts.redirect,'error');
  assert.equal(first.opts.credentials,'omit');
  assert.equal(first.opts.cache,'no-store');
  assert.equal(first.opts.referrerPolicy,'no-referrer');
  assert.equal(first.opts.headers.Authorization,'Bearer '+testKey);
  for(const path of ['https://evil.invalid/','//evil.invalid/','/../config','/summary/../config','/summary?key=x','/summary?from=x#fragment']) {
    await assert.rejects(p.run('api('+JSON.stringify(path)+')'));
  }
  await assert.rejects(p.run('api("/summary",{method:"PUT",body:"{}"})'));
  assert.equal(p.requests.length,6,'invalid requests never reach fetch');
  assert.doesNotMatch(script,/sessionStorage|usage-stats-key|localStorage\.(?:setItem|removeItem)/);
});

test('logout clears stale dashboard and queued requests never use a previous login',async()=>{
  const p=boot();await settle();
  p.storage.delete('isLoggedIn');
  const listener=p.windowEvents.get('storage');
  assert.equal(typeof listener,'function','observe host logout');
  listener({key:'isLoggedIn'});
  assert.equal(p.element('content').classList.contains('hidden'),true);
  assert.equal(p.run('lastData.summary'),null);
  await p.run('loadAll()');
  assert.equal(p.requests.length,6);
});

test('all ranges, currency controls and settings use the same authenticated API function',async()=>{
  const p=boot();await settle();
  for(const [range,days,bucket] of [['24h',1,'hour'],['7d',7,'hour'],['30d',30,'day'],['all',0,'day']]){
    p.element('range-select').value=range;
    const start=p.requests.length;await p.run('loadAll()');
    const urls=p.requests.slice(start).map(r=>new URL(r.url,origin));
    assert.equal(urls.length,6);
    if(days){assert.equal((Date.parse(urls[0].searchParams.get('to'))-Date.parse(urls[0].searchParams.get('from')))/86400000,days);}
    else assert.equal(urls[0].search,'');
    assert.equal(urls[1].searchParams.get('bucket'),bucket);
    assert.equal(urls[2].searchParams.get('groupBy'),'model');
  }
  p.run('setCurrency("KRW")');assert.match(p.element('summary-cards').innerHTML,/₩700/);
  p.run('setCurrency("USD")');assert.match(p.element('summary-cards').innerHTML,/\$0\.5000/);
  p.run('exchangeRate=null; setCurrency("KRW")');assert.match(p.element('summary-cards').innerHTML,/환율 미설정/);
  await p.element('pricing-btn').events.get('click')();
  p.element('p-model').value='gpt-4o';p.element('p-input').value='2.5';p.element('p-output').value='10';
  await p.element('p-save').events.get('click')();await settle();
  await p.element('rate-btn').events.get('click')();
  p.element('r-rate').value='1400';p.element('r-source').value='fixture';
  await p.element('r-save').events.get('click')();await settle();
  await p.element('cleanup-btn').events.get('click')();await settle();
  assert.ok(p.requests.some(r=>r.url.endsWith('/pricing')&&r.opts.method==='PUT'));
  assert.ok(p.requests.some(r=>r.url.endsWith('/exchange-rate')&&r.opts.method==='PUT'));
  assert.ok(p.requests.some(r=>r.url.endsWith('/cleanup')&&r.opts.method==='POST'));
  assert.ok(p.requests.every(r=>r.opts.headers.Authorization==='Bearer '+testKey));
  assert.ok(p.requests.every(r=>!r.url.includes(testKey)));
  assert.deepEqual(p.writes,[]);
});

test('logout during an in-flight response cancels queued reads and prevents stale rendering',async()=>{
  let release;
  const p=boot({fetch:async(url)=>{await new Promise(resolve=>{release=resolve;});return {status:200,ok:true,json:async()=>fixture(url)};}});
  await settle();assert.equal(p.requests.length,1);
  p.storage.delete('isLoggedIn');p.windowEvents.get('storage')({key:'isLoggedIn'});
  release();await settle();
  assert.equal(p.requests.length,1);
  assert.equal(p.element('content').classList.contains('hidden'),true);
  assert.equal(p.run('lastData.summary'),null);
});

test('a changed saved key can recover but a refused key is not retried',async()=>{
  let active=testKey;
  const p=boot({fetch:async(url,opts)=>({status:opts.headers.Authorization==='Bearer '+active?401:200,ok:opts.headers.Authorization!=='Bearer '+active,json:async()=>fixture(url)})});
  await settle();assert.equal(p.requests.length,1);
  p.storage.set('cli-proxy-auth',savedAuth({key:randomUUID()}));
  p.windowEvents.get('storage')({key:'cli-proxy-auth'});
  await p.run('loadAll()');
  assert.equal(p.requests.length,7);
  assert.equal(p.element('content').classList.contains('hidden'),false);
});

test('a transport failure pauses queued requests and never retries the uncertain credential',async()=>{
  for(const failure of [new TypeError('Network request failed'),Object.assign(new Error('Request timed out'),{name:'TimeoutError'})]){
    const p=boot({fetch:async()=>{throw failure;}});await settle();
    assert.equal(p.requests.length,1,'an uncertain response must not trigger the remaining startup probes');
    await p.run('loadAll()');
    p.windowEvents.get('storage')({key:'cli-proxy-auth'});
    await p.run('loadAll()');
    await assert.rejects(p.run('api("/pricing",{method:"PUT",body:"{}"})'),/Management Center/);
    assert.equal(p.requests.length,1,'neither refresh nor an unchanged stored login may retry the credential');
    assert.equal(p.element('content').classList.contains('hidden'),true);
    assert.deepEqual(p.writes,[]);
  }
});

test('alternating saved logins never resubmits any previously refused or uncertain credential',async()=>{
  for(const status of [401,403,0]){
    const keys=[testKey,randomUUID()];
    const p=boot({fetch:async()=>{
      if(!status) throw new TypeError('Network request failed');
      return {status,ok:false,json:async()=>({error:'refused'})};
    }});await settle();
    for(const index of [1,0,1,0]){
      p.storage.set('cli-proxy-auth',savedAuth({key:keys[index]}));
      p.windowEvents.get('storage')({key:'cli-proxy-auth'});
      await p.run('loadAll()');await settle();
    }
    assert.equal(p.requests.length,2,'A/B/A/B/A may submit each credential only once');
    assert.equal(p.element('content').classList.contains('hidden'),true);
    assert.deepEqual(p.writes,[],'blocked credentials must remain memory-only');
  }
});

for(const dialog of ['pricing','rate']){
  test(dialog+' dialog stays cleared and closed when its delayed reopening outlives the login',async()=>{
    for(const outcome of ['logout','changed-login','refused']){
      let delayed=false,release;
      const p=boot({fetch:async(url)=>{
        if(delayed) await new Promise(resolve=>{release=resolve;});
        const status=delayed&&outcome==='refused'?401:200;
        return {status,ok:status===200,json:async()=>fixture(url)};
      }});await settle();
      const open=p.element(dialog+'-btn').events.get('click');
      await open();assert.equal(p.element(dialog+'-dialog').open,true,'the first opening must succeed');
      const fields=dialog==='pricing'?['p-model','p-input','p-output']:['r-rate','r-source'];
      for(const id of fields) p.element(id).value=id==='p-model'?'fixture-model':'123';
      p.element('p-recalc').checked=true;
      await p.element(dialog==='pricing'?'p-cancel':'r-cancel').events.get('click')();
      delayed=true;
      const pending=open();await settle();
      assert.equal(typeof release,'function','the second opening must reach the delayed request');
      if(outcome==='logout'){
        p.storage.delete('isLoggedIn');p.windowEvents.get('storage')({key:'isLoggedIn'});
      }else if(outcome==='changed-login'){
        p.storage.set('cli-proxy-auth',savedAuth({key:randomUUID()}));p.windowEvents.get('storage')({key:'cli-proxy-auth'});
      }
      release();await pending;await settle();
      assert.deepEqual({open:p.element(dialog+'-dialog').open,values:fields.map(id=>p.element(id).value),recalculate:p.element('p-recalc').checked},
        {open:false,values:fields.map(()=>''),recalculate:false},outcome+' must not reopen the dialog or retain settings');
    }
  });
}

test('dashboard works without AbortSignal.timeout and clears each request deadline',async()=>{
  const timers=new Map(),delays=[];
  const p=boot({abortSignal:{},setTimeout:(fn,ms)=>{const id=delays.push(ms);timers.set(id,fn);return id;},clearTimeout:id=>timers.delete(id)});
  await settle();
  assert.equal(p.requests.length,6,'older browsers must still fetch the dashboard');
  assert.equal(p.element('content').classList.contains('hidden'),false);
  assert.deepEqual(delays,Array(6).fill(15000),'every request must retain its bounded deadline');
  assert.equal(timers.size,0,'completed requests must clean up their deadlines');
  assert.ok(p.requests.every(r=>r.opts.signal instanceof AbortSignal&&!r.opts.signal.aborted));
});

test('request deadlines and response-body failures stop queued probes and clear their timers',async()=>{
  for(const stage of ['headers-timeout','body-timeout','body-network']){
    const timers=new Map();let rejectBody;
    const p=boot({abortSignal:{},setTimeout:(fn,ms)=>{assert.equal(ms,15000);timers.set(1,fn);return 1;},clearTimeout:id=>timers.delete(id),
      fetch:async(url,opts)=>{
        const pending=()=>new Promise((resolve,reject)=>{
          rejectBody=reject;
          opts.signal.addEventListener('abort',()=>reject(opts.signal.reason),{once:true});
        });
        if(stage==='headers-timeout') return pending();
        return {status:200,ok:true,json:pending};
      }});
    await settle();
    assert.equal(p.requests.length,1);
    assert.equal(timers.size,1,'the deadline must remain armed until the body completes');
    assert.equal(typeof rejectBody,'function');
    if(stage==='body-network') rejectBody(new TypeError('Response body interrupted'));
    else {timers.get(1)();assert.equal(p.requests[0].opts.signal.aborted,true);}
    await settle();
    assert.equal(p.requests.length,1,stage+' must not release the other startup probes');
    assert.equal(timers.size,0,'failed requests must clear their timers in finally');
    await p.run('loadAll()');
    assert.equal(p.requests.length,1,'an uncertain credential must stay blocked after the deadline');
    assert.equal(p.element('content').classList.contains('hidden'),true);
  }
});

test('an expired or denied login submits only one failed request, then stops even after refresh',async()=>{
  for(const status of [401,403]){
    const p=boot({fetch:async()=>({status,ok:false,json:async()=>({error:'refused'})})});
    await settle();
    assert.equal(p.requests.length,1,'six parallel failures can trigger the host IP ban');
    await p.run('loadAll()');
    await assert.rejects(p.run('api("/pricing",{method:"PUT",body:"{}"})'),/Management Center/);
    assert.equal(p.requests.length,1,'no automatic or manual retry with rejected credentials');
    assert.equal(p.element('content').classList.contains('hidden'),true);
  }
});
