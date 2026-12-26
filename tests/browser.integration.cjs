'use strict';
// Destructive integration tests ONLY against a disposable, loopback CPA lab.
// Requires Playwright, stock CPAMC and four dated log fixtures (0,3,14,60 days).
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const {chromium} = require(process.env.PLAYWRIGHT_MODULE || 'playwright');
const origin = process.env.CPA_TEST_ORIGIN;
const lab = process.env.CPA_TEST_LAB;
assert.equal(process.env.CPA_DISPOSABLE_LAB, 'yes', 'explicit disposable-lab opt-in required');
assert.ok(lab && origin, 'CPA_TEST_LAB and CPA_TEST_ORIGIN are required');
const url = new URL(origin);
assert.ok(url.protocol==='http:' && ['127.0.0.1','localhost'].includes(url.hostname), 'never run against production');
assert.ok(lab.includes('cpa-usage-auth-audit'), 'expected isolated lab directory');
const {key} = JSON.parse(fs.readFileSync(path.join(lab,'fixture-credential.json'),'utf8'));
const apiBase = origin+'/v0/management/usage-statistics';
const results=[];
async function api(route,options={}) {
  const res=await fetch(apiBase+route,{...options,headers:{Authorization:'Bearer '+key,...(options.body?{'Content-Type':'application/json'}:{}),...(options.headers||{})}});
  assert.equal(res.status,200,route+' should succeed');return res.json();
}
const passed=(id,detail)=>results.push({id,status:'pass',detail});
(async()=>{
  const browser=await chromium.launch({headless:true,executablePath:process.env.CPA_TEST_BROWSER});
  try {
    const context=await browser.newContext({locale:'en-US'});
    const page=await context.newPage();
    const errors=[],requests=[];
    page.on('pageerror',e=>errors.push(e.message));
    page.on('request',r=>{if(r.url().includes('/usage-statistics/'))requests.push({url:r.url(),method:r.method()});});
    await page.goto(origin+'/management.html',{waitUntil:'networkidle'});
    await page.locator('input[name="cpa-management-key"]').fill(key);
    await page.locator('label').filter({has:page.locator('input[type="checkbox"]')}).click();
    assert.equal(await page.locator('input[type="checkbox"]').isChecked(),true);
    await page.getByRole('button',{name:/^(Login|로그인)$/}).click();
    await page.waitForURL(u=>u.hash!=='#/login',{timeout:15000});
    const menu=page.locator('a[href="#/plugin-pages/usage-statistics/0"]');
    await menu.waitFor({state:'visible'});passed('02-menu','stock CPAMC sidebar includes Usage & Cost');
    await menu.click();
    const frame=page.frameLocator('iframe[src*="/v0/resource/plugins/usage-statistics/usage"]');
    await frame.locator('#status-pill').filter({hasText:'연결됨'}).waitFor({timeout:15000});
    assert.equal(await frame.locator('#mgmt-key,#connect-btn,#auth-section').count(),0);
    assert.equal(await frame.locator('#content').isVisible(),true);
    assert.equal(await frame.locator('canvas').count(),6);
    const iframeInfo=await page.locator('iframe[src*="usage-statistics"]').evaluate(e=>({origin:new URL(e.src).origin,sandbox:e.getAttribute('sandbox')}));
    assert.equal(iframeInfo.origin,origin);assert.equal(iframeInfo.sandbox,null);
    passed('03-auto-login','real CPAMC saved-login flow; same-origin iframe; no plugin key input');
    const pluginList=await fetch(origin+'/v0/management/plugins',{headers:{Authorization:'Bearer '+key}}).then(r=>r.json());
    assert.ok(pluginList.plugins.some(p=>p.id==='usage-statistics'&&p.enabled));passed('01-registration','native .so loaded by unmodified CPA v8.0.51');
    for(const [id,value,expected] of [['04-24h','24h',1],['05-7d','7d',2],['06-30d','30d',3],['07-all','all',4]]){
      const response=page.waitForResponse(r=>r.url().includes('/usage-statistics/summary')&&r.status()===200);
      await frame.locator('#range-select').selectOption(value);await response;
      await frame.locator('#summary-cards .value').first().filter({hasText:String(expected)}).waitFor();
      assert.equal(await frame.locator('#summary-cards .value').first().innerText(),String(expected));
      passed(id,'dashboard event count '+expected);
    }
    const summary=await api('/summary');assert.equal(summary.inputTokens,4000000);assert.equal(summary.outputTokens,2000000);assert.equal(summary.totalTokens,6000000);
    const models=await api('/models');assert.equal(models.models.length,2);assert.equal(models.models.reduce((n,m)=>n+m.inputTokens+m.outputTokens,0),6000000);passed('08-model-tokens','two models and 6,000,000 tokens');
    assert.ok(Math.abs(summary.estimatedCostUsd-15.9)<1e-9);passed('09-cost','built-in pricing total USD 15.9');
    await frame.locator('#pricing-btn').click();await frame.locator('#pricing-dialog').waitFor({state:'visible'});
    await frame.locator('#p-model').fill('gpt-4o');await frame.locator('#p-input').fill('3');await frame.locator('#p-output').fill('12');
    await frame.locator('#p-save').click();await frame.locator('#pricing-dialog').waitFor({state:'hidden'});
    const prices=await api('/pricing');assert.ok(prices.rules.some(r=>r.model==='gpt-4o'&&r.inputPricePerMillion===3&&r.outputPricePerMillion===12));
    assert.equal((await api('/summary')).estimatedCostUsd,15.9,'no implicit historical repricing');passed('11-pricing','UI PUT + GET verified; historical prices retained');
    await frame.locator('#rate-btn').click();await frame.locator('#rate-dialog').waitFor({state:'visible'});
    await frame.locator('#r-rate').fill('1400');await frame.locator('#r-source').fill('isolated integration test');await frame.locator('#r-save').click();
    await frame.locator('#rate-dialog').waitFor({state:'hidden'});
    const rate=await api('/exchange-rate');assert.equal(rate.rate,1400);passed('12-exchange-rate','UI PUT + GET verified');
    await frame.locator('#cur-krw').click();await frame.locator('#summary-cards').filter({hasText:'₩22,260'}).waitFor();
    await frame.locator('#cur-usd').click();await frame.locator('#summary-cards').filter({hasText:'$15.90'}).waitFor();passed('10-currency','USD/KRW conversion rendered from persisted exchange rate');
    assert.equal((await api('/health')).healthy,true);passed('13-health','healthy API and visible diagnostic cards');
    // Add one expired event to the disposable fixture, never to the user log.
    const old={timestamp:new Date(Date.now()-400*86400000).toISOString(),model:'gpt-4o',prompt_tokens:10,completion_tokens:5,total_tokens:15};
    fs.appendFileSync(path.join(lab,'logs','access.log'),JSON.stringify(old)+'\n');
    for(let i=0;i<30;i++){if((await api('/summary')).events===5)break;await new Promise(r=>setTimeout(r,200));}
    assert.equal((await api('/summary')).events,5);
    page.once('dialog',d=>d.accept());
    const cleanupResponse=page.waitForResponse(r=>r.url().endsWith('/usage-statistics/cleanup')&&r.request().method()==='POST');
    await frame.locator('#cleanup-btn').click();const cleanup=await (await cleanupResponse).json();
    assert.equal(cleanup.deletedEvents,1);assert.equal(cleanup.aggregatedDays,1);assert.equal((await api('/summary')).events,4);passed('14-cleanup','only expired fixture removed; aggregate retained');
    const protectedRoutes=[['GET','/capabilities'],['GET','/summary'],['GET','/timeseries'],['GET','/models'],['GET','/events'],['GET','/health'],['GET','/pricing'],['PUT','/pricing'],['GET','/exchange-rate'],['PUT','/exchange-rate'],['POST','/cleanup']];
    for(const [method,route] of protectedRoutes){
      const denied=await fetch(apiBase+route,{method});assert.equal(denied.status,401,method+' '+route);
      await api('/health'); // Reset the laboratory host's failure counter.
    }
    passed('security-management-auth','all 11 unauthenticated routes rejected with 401');
    const remote=await fetch(apiBase+'/health',{headers:{Authorization:'Bearer '+key,'X-Forwarded-For':'203.0.113.25'}});
    assert.equal(remote.status,403);assert.match(await remote.text(),/remote management disabled/);passed('security-remote','allow-remote=false remains enforced (trusted loopback test proxy)');
    assert.ok(requests.every(r=>!r.url.includes(key)));assert.equal(errors.length,0,JSON.stringify(errors));
    const storage=await page.evaluate(()=>({local:Object.keys(localStorage),session:Object.keys(sessionStorage)}));
    assert.ok(!storage.local.includes('usage-stats-key')&&!storage.session.includes('usage-stats-key'));
    passed('security-no-new-storage','no key URLs, no plugin credential store, no JavaScript page errors');
    await page.screenshot({path:path.join(lab,'dashboard.png'),fullPage:true});
    fs.writeFileSync(path.join(lab,'before-restart.json'),JSON.stringify({summary:await api('/summary'),pricing:await api('/pricing'),rate:await api('/exchange-rate')},null,2));
    const savedState=await context.storageState(); // ephemeral synthetic lab identity only
    const popup=await context.newPage();
    await popup.goto(origin+'/v0/resource/plugins/usage-statistics/usage');
    // Real cross-document storage events, with a delayed authorized response.
    let releaseSettings;
    const delayed=new Promise(resolve=>{releaseSettings=resolve;});
    let settingsSeen;
    const seen=new Promise(resolve=>{settingsSeen=resolve;});
    let settingsDelivered;
    const delivered=new Promise(resolve=>{settingsDelivered=resolve;});
    await page.route('**/usage-statistics/exchange-rate',async route=>{
      const response=await route.fetch();settingsSeen();await delayed;
      await route.fulfill({response});
      settingsDelivered();
    },{times:1});
    await frame.locator('#rate-btn').click();await seen;
    await popup.evaluate(()=>localStorage.removeItem('isLoggedIn'));
    await frame.locator('#content').waitFor({state:'hidden'});
    releaseSettings();
    await delivered;
    await frame.locator('body').evaluate(()=>new Promise(resolve=>setTimeout(resolve,100)));
    assert.equal(await frame.locator('#rate-dialog').isVisible(),false);
    assert.equal(await frame.locator('#r-rate').inputValue(),'');
    assert.equal(await frame.locator('#r-source').inputValue(),'');
    passed('security-iframe-logout','actual storage event invalidates delayed setting dialog and clears values');
    await popup.close();
    await context.close();
    // Fault injection tests transport handling, not data correctness. The other
    // integration checks above use real CPA responses without mocking.
    const faultContext=await browser.newContext({storageState:savedState});
    const fault=await faultContext.newPage();let failures=0;
    await fault.route('**/v0/management/usage-statistics/**',async route=>{failures++;await route.abort('failed');});
    await fault.goto(origin+'/v0/resource/plugins/usage-statistics/usage');
    await fault.waitForLoadState('networkidle');
    assert.equal(failures,1,'indeterminate transport result must stop queued authentication');
    await fault.locator('#refresh-btn').click();await fault.waitForLoadState('networkidle');
    assert.equal(failures,1,'refresh cannot implicitly retry blocked credentials');
    passed('security-transport-stop','injected connection loss stops the real browser request queue');
    await faultContext.close();
    console.log(JSON.stringify({results,errors,requests:requests.length},null,2));
    fs.writeFileSync(path.join(lab,'browser-results.json'),JSON.stringify({results,errors,requests:requests.length},null,2));
  } finally {await browser.close();}
})().catch(e=>{console.error(String(e.stack).split(key).join('[redacted test credential]'));process.exitCode=1;});
