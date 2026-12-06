const {test} = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const path = require('node:path');
const source = fs.readFileSync(path.join(__dirname, '../../internal/webserver/web/static/js/all_public.js'), 'utf8');

// Minimal DOM harness covering the toast and the confirmation modal. Elements
// are plain objects; the modal querySelector knows the fixed template that
// showConfirmModal generates.
function element(tag = 'div') {
    const el = {
        tag, id: '', className: '', innerText: '', textContent: '', tabIndex: 0,
        dataset: {}, attributes: {}, listeners: {}, children: [], removed: false,
        classes: new Set(),
        setAttribute(name, value) { this.attributes[name] = value; },
        getAttribute(name) { return this.attributes[name]; },
        appendChild(child) { this.children.push(child); return child; },
        addEventListener(name, listener) { this.listeners[name] = listener; },
        remove() { this.removed = true; },
        click() { this.listeners.click?.(); }
    };
    el.classList = {
        add: (...names) => names.forEach(name => el.classes.add(name)),
        remove: (...names) => names.forEach(name => el.classes.delete(name)),
        contains: name => el.classes.has(name),
        toggle: (name, force) => {
            const target = typeof force === 'undefined' ? !el.classes.has(name) : force;
            target ? el.classes.add(name) : el.classes.delete(name);
        }
    };
    return el;
}

function documentHarness() {
    const byId = {};
    const created = [];
    const body = element('body');
    return {
        byId, created, body,
        document: {
            body,
            getElementById: id => byId[id] || body.children.find(child => child.id === id) || null,
            createElement(tag) {
                const el = element(tag);
                created.push(el);
                return el;
            },
            querySelectorAll: () => []
        }
    };
}

function context(harness, extra = {}) {
    const sandbox = vm.createContext({
        document: harness.document, window: {gokapiMessages: {}},
        setTimeout, clearTimeout, console, ...extra
    });
    vm.runInContext(source, sandbox);
    return sandbox;
}

test('toast element is reused when present and created lazily when missing', () => {
    const harness = documentHarness();
    const existing = element();
    existing.id = 'toastnotification';
    existing.dataset.default = 'default-text';
    harness.byId.toastnotification = existing;
    const sandbox = context(harness);
    assert.equal(sandbox.ensureToastElement(), existing);
    assert.equal(harness.created.length, 0);

    const bare = documentHarness();
    const sandbox2 = context(bare);
    const created = sandbox2.ensureToastElement();
    assert.equal(created.id, 'toastnotification');
    assert.equal(created.className, 'toastnotification');
    assert.equal(created.attributes.role, 'status');
    assert.equal(created.attributes['aria-live'], 'polite');
    assert.equal(bare.body.children.includes(created), true);
    // second call reuses the lazily created element
    bare.byId.toastnotification = created;
    assert.equal(sandbox2.ensureToastElement(), created);
});

test('showToast writes text, drops the error style and falls back to the default text', async () => {
    const harness = documentHarness();
    const sandbox = context(harness);
    const toast = sandbox.ensureToastElement();
    harness.byId.toastnotification = toast;
    toast.classes.add('toasterror');
    sandbox.showToast(50, 'hello');
    assert.equal(toast.innerText, 'hello');
    assert.equal(toast.classes.has('show'), true);
    assert.equal(toast.classes.has('toasterror'), false);
    await new Promise(resolve => setTimeout(resolve, 70));
    assert.equal(toast.classes.has('show'), false);

    toast.dataset.default = 'fallback';
    sandbox.showToast(20);
    assert.equal(toast.innerText, 'fallback');
});

test('showErrorToast marks the toast as an error and hides after the timeout', async () => {
    const harness = documentHarness();
    const sandbox = context(harness);
    sandbox.showErrorToast('failure', 40);
    const toast = harness.created[0];
    assert.equal(toast.innerText, 'failure');
    assert.equal(toast.classes.has('toasterror'), true);
    assert.equal(toast.classes.has('show'), true);
    await new Promise(resolve => setTimeout(resolve, 60));
    assert.equal(toast.classes.has('show'), false);
});

function modalHarness() {
    const harness = documentHarness();
    // showConfirmModal assigns innerHTML once; the modal querySelector resolves
    // the fixed template parts.
    const parts = {
        title: element('h2'),
        body: element('p'),
        cancel: element('button'),
        accept: element('button')
    };
    harness.document.createElement = () => {
        const modal = element('div');
        modal.parts = parts;
        modal.querySelector = selector => {
            if (selector === '.modal-title') return parts.title;
            if (selector === '.confirm-modal-text') return parts.body;
            if (selector === '.confirm-modal-cancel') return parts.cancel;
            if (selector === '.confirm-modal-accept') return parts.accept;
            return null;
        };
        harness.created.push(modal);
        harness.modal = modal;
        return modal;
    };
    const instances = [];
    const bootstrap = {
        Modal: function (el) {
            const instance = {
                el, shown: false, disposed: false,
                show() { this.shown = true; },
                hide() { el.listeners['hidden.bs.modal']?.(); },
                dispose() { this.disposed = true; }
            };
            instances.push(instance);
            return instance;
        }
    };
    return {harness, parts, instances, bootstrap};
}

test('confirm modal resolves true on accept, cleans up the DOM and uses danger styling by default', async () => {
    const {harness, parts, instances, bootstrap} = modalHarness();
    const sandbox = context(harness, {bootstrap});
    const pending = sandbox.showConfirmModal({body: 'Really delete?', confirmText: 'Delete', cancelText: 'Keep'});
    const modal = harness.modal;
    assert.equal(parts.title.textContent, 'common.confirm');
    assert.equal(parts.body.textContent, 'Really delete?');
    assert.equal(parts.accept.textContent, 'Delete');
    assert.equal(parts.cancel.textContent, 'Keep');
    assert.equal(parts.accept.classes.has('btn-danger'), true);
    assert.equal(instances[0].shown, true);
    parts.accept.click();
    assert.equal(await pending, true);
    assert.equal(modal.removed, true);
    assert.equal(instances[0].disposed, true);
});

test('confirm modal resolves false on dismiss and supports non-danger styling', async () => {
    const {harness, parts, bootstrap} = modalHarness();
    const sandbox = context(harness, {bootstrap});
    const pending = sandbox.showConfirmModal({body: 'Continue?', danger: false, title: 'Question'});
    assert.equal(parts.title.textContent, 'Question');
    assert.equal(parts.accept.classes.has('btn-primary'), true);
    // dismissing (cancel or backdrop) only triggers the hidden event
    harness.modal.listeners['hidden.bs.modal']?.();
    assert.equal(await pending, false);
    assert.equal(harness.modal.removed, true);
});

test('confirm modal settles exactly once even when accept and dismiss both happen', async () => {
    const {harness, parts, bootstrap} = modalHarness();
    const sandbox = context(harness, {bootstrap});
    const pending = sandbox.showConfirmModal({body: 'x'});
    parts.accept.click(); // accept triggers hide which fires hidden.bs.modal in the bootstrap mock
    assert.equal(await pending, true);
    // a second hidden event must not reject or re-resolve
    harness.modal.listeners['hidden.bs.modal']?.();
    assert.equal(await pending, true);
});
