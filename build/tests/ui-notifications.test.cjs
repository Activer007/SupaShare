const {test}=require('node:test');
const assert=require('node:assert/strict');
const fs=require('node:fs');
const path=require('node:path');
const vm=require('node:vm');
const base=path.join(__dirname,'../../internal/webserver/web/static/js');

function element(extra={}) {
    return Object.assign({dataset:{},textContent:'',value:'',hidden:true,disabled:false,checked:false,
        classList:{toggle(){}}},extra);
}

function notifyContext(responses) {
    const nodes={};
    for(const id of ['requestNotifyField','mc_notify','requestNotifyHint','requestNotifySetup','row-mine','row-other',
        'notify-status-mine','notify-status-other']) nodes[id]=element();
    nodes['row-mine'].dataset={id:'mine',ownerId:'7'};
    nodes['row-other'].dataset={id:'other',ownerId:'8'};
    const calls=[],toasts=[];
    const document={getElementById:id=>nodes[id]??null,querySelectorAll:selector=>selector==='.filerequest-item'?[nodes['row-mine'],nodes['row-other']]:[]};
    const context=vm.createContext({document,currentUserId:7,
        t:(key,values={})=>{
            if(/^notify\.error\.[a-z-]+$/.test(key)) return 'T:'+key;
            return Object.keys(values).length?key+JSON.stringify(values):key;
        },
        getToken:async()=>'session-key',showToast:(timeout,text)=>toasts.push(text),
        fetch:async(url,options)=>{
            const name=url.replace('./api/notifications/','');
            calls.push({name,headers:options.headers});
            const [status,body]=responses[name]?await responses[name](options.headers):[200,{}];
            return {ok:status<300,status,text:async()=>JSON.stringify(body)};
        }});
    vm.runInContext(fs.readFileSync(path.join(base,'admin_notifications.js'),'utf8'),context);
    return {context,nodes,calls,toasts};
}

test('owner with verified address can opt in and the change is applied only after saving',async()=>{
    const {context,nodes,calls}=notifyContext({
        me:()=>[200,{available:true,globalEnabled:true,verified:true,email:'o***@example.com'}],
        subscription:()=>[200,{Result:'OK'}],
        'requests/status':()=>[200,{mine:{status:'on',owner:true}}],
    });
    await context.prepareRequestNotifyCheckbox('');
    assert.equal(nodes.mc_notify.disabled,false);
    assert.equal(nodes.mc_notify.checked,false);
    assert.match(nodes.requestNotifyHint.textContent,/o\*\*\*@example\.com/);
    assert.equal(calls.some(call=>call.name==='subscription'),false);
    nodes.mc_notify.checked=true;
    const choice=context.readRequestNotifyChoice();
    nodes.mc_notify.disabled=true; // the save dialog disables its controls while saving
    assert.equal(await context.applyRequestNotify({id:'mine',userid:7},choice),true);
    const subscription=calls.find(call=>call.name==='subscription');
    assert.equal(subscription.headers.id,'mine');
    assert.equal(subscription.headers.enabled,'true');
    assert.equal(nodes['notify-status-mine'].textContent,'notify.status.on');
    assert.equal(nodes['notify-status-mine'].hidden,false);
});

test('unchanged checkbox, other owners and unverified users never call the subscription endpoint',async()=>{
    const {context,nodes,calls}=notifyContext({me:()=>[200,{available:true,globalEnabled:true,verified:false}]});
    await context.prepareRequestNotifyCheckbox('');
    assert.equal(nodes.mc_notify.disabled,true);
    assert.equal(nodes.requestNotifySetup.hidden,false);
    assert.equal(context.readRequestNotifyChoice(),null);
    assert.equal(await context.applyRequestNotify({id:'mine',userid:7},context.readRequestNotifyChoice()),true);
    await context.prepareRequestNotifyCheckbox('other');
    assert.equal(nodes.mc_notify.disabled,true);
    assert.equal(nodes.requestNotifyHint.textContent,'request.notifyNotOwner');
    nodes.mc_notify.checked=true;
    await context.applyRequestNotify({id:'other',userid:8},context.readRequestNotifyChoice());
    nodes.mc_notify.disabled=false;
    await context.applyRequestNotify({id:'other',userid:8},context.readRequestNotifyChoice());
    assert.equal(calls.some(call=>call.name==='subscription'),false);
});

test('a failed subscription keeps the saved request and reports a translated reason',async()=>{
    const {context,nodes,toasts}=notifyContext({
        me:()=>[200,{available:true,globalEnabled:false,verified:true,email:'o***@example.com'}],
        subscription:()=>[409,{Result:'error',ErrorMessage:'no-verified-email'}],
        'requests/status':()=>[200,{}],
    });
    await context.prepareRequestNotifyCheckbox('');
    assert.match(nodes.requestNotifyHint.textContent,/request\.notifyPaused/);
    nodes.mc_notify.checked=true;
    assert.equal(await context.applyRequestNotify({id:'mine',userid:7},context.readRequestNotifyChoice()),false);
    assert.equal(toasts.length,1);
    assert.match(toasts[0],/request\.notifyFailed/);
    assert.match(toasts[0],/notify\.error\.no-verified-email/);
});

test('status labels distinguish handed to SMTP, pending, paused and errors without server text',()=>{
    const {context}=notifyContext({});
    assert.match(context.requestNotifyLabel({status:'pending',files:2}),/notify\.status\.pending.*"files":2/);
    assert.match(context.requestNotifyLabel({status:'paused',reason:'disabled'}),/notify\.reason\.disabled/);
    assert.match(context.requestNotifyLabel({status:'error',reason:'unknown'}),/notify\.reason\.unknown/);
    assert.match(context.requestNotifyLabel({status:'sent',at:1000}),/notify\.status\.sent/);
    assert.equal(context.requestNotifyLabel({status:'off'}),'');
    assert.equal(context.notificationReason('Server said 550 secret'),'T:notify.error.internal');
});

test('init defers until the document is complete and then loads context and statuses',async()=>{
    const nodes={};
    for(const id of ['requestNotifyField','row-mine','notify-status-mine']) nodes[id]=element();
    nodes['row-mine'].dataset={id:'mine',ownerId:'7'};
    const calls=[],listeners=[];
    const document={
        readyState:'loading',
        getElementById:id=>nodes[id]??null,
        querySelectorAll:selector=>selector==='.filerequest-item'?[nodes['row-mine']]:[],
        addEventListener:(name,fn)=>listeners.push({name,fn}),
    };
    const context=vm.createContext({document,currentUserId:7,
        t:(key,values={})=>Object.keys(values).length?key+JSON.stringify(values):key,
        getToken:async()=>'session-key',showToast:()=>{},
        fetch:async(url)=>{
            calls.push(url.replace('./api/notifications/',''));
            return {ok:true,status:200,text:async()=>JSON.stringify({mine:{status:'on',owner:true}})};
        }});
    vm.runInContext(fs.readFileSync(path.join(base,'admin_notifications.js'),'utf8'),context);
    context.initRequestNotifications();
    assert.equal(calls.length,0,'init must not run before the modal template is parsed');
    assert.equal(listeners.length,1);
    assert.equal(listeners[0].name,'DOMContentLoaded');
    document.readyState='complete';
    listeners[0].fn();
    for(let i=0;i<8;i++) await new Promise(resolve=>setImmediate(resolve));
    assert.ok(calls.includes('me'));
    assert.ok(calls.includes('requests/status'));
    assert.equal(nodes['notify-status-mine'].textContent,'notify.status.on');
    // a repeated init after the document is complete must not defer again
    calls.length=0;
    context.initRequestNotifications();
    for(let i=0;i<8;i++) await new Promise(resolve=>setImmediate(resolve));
    assert.ok(calls.includes('me'));
    assert.equal(listeners.length,1,'no additional listener once the document is complete');
});

test('email removal requires confirmation: cancel aborts and confirm deletes',async()=>{
    for(const confirmed of [false,true]) {
        const nodes={};
        for(const id of ['notifyRemove','notifyUserStatus']) nodes[id]=element();
        const calls=[];
        let resolveConfirm;
        const lazy=()=>Object.assign(element(),{querySelectorAll:()=>[]});
        const document={getElementById:id=>nodes[id]??(nodes[id]=lazy()),querySelectorAll:()=>[]};
        const context=vm.createContext({document,
            t:key=>key,
            getToken:async()=>'session-key',showToast:()=>{},
            showConfirmModal:()=>new Promise(resolve=>{resolveConfirm=resolve;}),
            fetch:async(url)=>{
                calls.push(url.replace('./api/notifications/',''));
                return {ok:true,status:200,text:async()=>JSON.stringify({available:true,globalEnabled:true,verified:!url.includes('delete'),email:'u***@example.com'})};
            }});
        vm.runInContext(fs.readFileSync(path.join(base,'admin_notifications.js'),'utf8'),context);
        const pending=context.removeNotificationEmail();
        assert.equal(nodes.notifyRemove.disabled,true,'button stays locked while the dialog is open');
        resolveConfirm(confirmed);
        await pending;
        assert.equal(calls.includes('email/delete'),confirmed);
        assert.equal(nodes.notifyRemove.disabled,false,'button is re-enabled afterwards');
    }
});

test('existing subscriptions stay indeterminate while loading and reopen off after disabling',async()=>{
    let deliver;
    let subscribed=true;
    const first=new Promise(resolve=>{deliver=resolve;});
    let loads=0;
    const {context,nodes,calls}=notifyContext({
        me:()=>[200,{available:true,globalEnabled:true,verified:true}],
        'requests/status':()=>++loads===1?first:[200,{mine:{status:subscribed?'on':'off'}}],
        subscription:headers=>{subscribed=headers.enabled==='true';return [200,{}];},
    });
    const preparation=context.prepareRequestNotifyCheckbox('mine');
    assert.equal(nodes.mc_notify.indeterminate,true);
    assert.equal(context.readRequestNotifyChoice(),null);
    deliver([200,{mine:{status:'on'}}]);
    await preparation;
    assert.equal(nodes.mc_notify.checked,true);
    nodes.mc_notify.checked=false;
    await context.applyRequestNotify({id:'mine',userid:7},context.readRequestNotifyChoice());
    assert.equal(calls.find(call=>call.name==='subscription').headers.enabled,'false');
    await context.prepareRequestNotifyCheckbox('mine');
    assert.equal(nodes.mc_notify.indeterminate,false);
    assert.equal(nodes.mc_notify.checked,false);
    assert.equal(nodes.mc_notify.disabled,false);
});

test('a late response for a previous link cannot change the current checkbox',async()=>{
    let deliver;
    const {context,nodes}=notifyContext({
        me:()=>[200,{available:true,globalEnabled:true,verified:true}],
        'requests/status':()=>new Promise(resolve=>{deliver=resolve;}),
    });
    const previous=context.prepareRequestNotifyCheckbox('mine');
    await context.prepareRequestNotifyCheckbox('');
    deliver([200,{mine:{status:'on'}}]);
    await previous;
    assert.equal(nodes.mc_notify.checked,false);
    assert.equal(nodes.mc_notify.dataset.requestId,'');
});
