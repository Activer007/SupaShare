// Email notifications: account binding, administrator settings and the file
// request checkbox and status. All calls use browser-session keys.

const notifyPermission = 'PERM_VIEW';

class NotificationError extends Error {
    constructor(reason, status) {
        super(notificationReason(reason));
        this.reason = reason;
        this.status = status;
    }
}

function notificationReason(reason) {
    const key = 'notify.error.' + reason;
    const text = t(key);
    return text === key ? t('notify.error.internal') : text;
}

async function notifyApi(path, headers = {}) {
    const token = await getToken(notifyPermission, false);
    const response = await fetch('./api/notifications/' + path, {
        method: 'POST',
        headers: Object.assign({'Content-Type': 'application/json', 'apikey': token}, headers),
    });
    const text = await response.text();
    let data = null;
    try { data = text ? JSON.parse(text) : null; } catch { data = null; }
    if (!response.ok) {
        throw new NotificationError(data && data.ErrorMessage ? data.ErrorMessage : 'internal', response.status);
    }
    return data;
}

function notifyFormatTime(timestamp) {
    if (!timestamp) return t('notify.never');
    return new Date(timestamp * 1000).toLocaleString();
}

function notifySetStatus(element, text, isError) {
    if (!element) return;
    element.textContent = text || '';
    element.classList.toggle('text-danger', !!isError);
    element.classList.toggle('text-success', !!text && !isError);
}

// ---- Notifications page ----

let notifyMe = null;

async function initNotificationPage() {
    await Promise.all([refreshNotificationMe(), typeof notifyIsAdmin !== 'undefined' && notifyIsAdmin ? refreshNotificationAdmin() : null]);
}

async function refreshNotificationMe() {
    const status = document.getElementById('notifyUserStatus');
    try {
        notifyMe = await notifyApi('me');
    } catch (error) {
        notifySetStatus(status, error.message, true);
        return;
    }
    const me = notifyMe;
    document.getElementById('notifyUnavailable').hidden = me.available;
    document.getElementById('notifyGlobalOff').hidden = !me.available || me.globalEnabled;
    document.getElementById('notifyCurrent').textContent = me.verified ? me.email : t('notify.none');
    document.getElementById('notifyVerifiedBadge').hidden = !me.verified;
    document.getElementById('notifyLanguageRow').hidden = !me.verified;
    document.getElementById('notifyRemove').hidden = !me.verified;
    document.getElementById('notifyChangeHint').hidden = !me.verified;
    document.getElementById('notifyLanguage').value = me.language || '';
    const pendingBox = document.getElementById('notifyPendingBox');
    pendingBox.hidden = !me.pending;
    if (me.pending) {
        document.getElementById('notifyPendingText').textContent = t('notify.codeSent', {address: me.pending});
    }
    document.getElementById('notifyEmailForm').querySelectorAll('input, button').forEach(control => control.disabled = !me.available);
    const testButton = document.getElementById('notifyTest');
    if (testButton) {
        testButton.disabled = !me.verified;
        document.getElementById('notifyTestNeedsEmail').hidden = me.verified;
    }
}

async function notifyAction(button, status, action, success) {
    button.disabled = true;
    notifySetStatus(status, '');
    try {
        await action();
        if (success) notifySetStatus(status, success, false);
        return true;
    } catch (error) {
        notifySetStatus(status, error.message, true);
        return false;
    } finally {
        button.disabled = false;
    }
}

async function requestNotificationCode(event) {
    if (event) event.preventDefault();
    const input = document.getElementById('notifyNewAddress');
    if (!input.reportValidity()) return;
    const language = document.getElementById('notifyLanguage').value || document.documentElement.lang || '';
    const ok = await notifyAction(document.getElementById('notifySendCode'), document.getElementById('notifyUserStatus'),
        () => notifyApi('email/request', {'email': input.value.trim(), 'language': language}));
    if (ok) {
        input.value = '';
        await refreshNotificationMe();
        document.getElementById('notifyCode').focus();
    }
}

async function verifyNotificationCode(event) {
    if (event) event.preventDefault();
    const input = document.getElementById('notifyCode');
    const ok = await notifyAction(document.getElementById('notifyVerify'), document.getElementById('notifyUserStatus'),
        () => notifyApi('email/verify', {'code': input.value.trim()}), t('notify.verifiedToast'));
    input.value = '';
    await refreshNotificationMe();
    if (ok && typeof notifyIsAdmin !== 'undefined' && notifyIsAdmin) await refreshNotificationAdmin();
}

async function cancelNotificationCode() {
    await notifyAction(document.getElementById('notifyCancelCode'), document.getElementById('notifyUserStatus'),
        () => notifyApi('email/cancel'));
    await refreshNotificationMe();
}

async function saveNotificationLanguage() {
    await notifyAction(document.getElementById('notifyLanguageSave'), document.getElementById('notifyUserStatus'),
        () => notifyApi('email/language', {'language': document.getElementById('notifyLanguage').value}), t('settings.saved'));
}

async function removeNotificationEmail() {
    const button = document.getElementById('notifyRemove');
    button.disabled = true;
    const confirmed = await showConfirmModal({body: t('notify.removeConfirm'), confirmText: t('common.remove')});
    button.disabled = false;
    if (!confirmed) return;
    await notifyAction(button, document.getElementById('notifyUserStatus'),
        () => notifyApi('email/delete'), t('settings.saved'));
    await refreshNotificationMe();
}

async function refreshNotificationAdmin() {
    const status = document.getElementById('notifyAdminStatus');
    let view;
    try {
        view = await notifyApi('admin/status');
    } catch (error) {
        notifySetStatus(status, error.message, true);
        return;
    }
    const capability = document.getElementById('notifyCapability');
    capability.textContent = t('notify.cap.' + view.capability);
    capability.className = 'badge ' + ({available: 'bg-success', unverified: 'bg-info text-dark', error: 'bg-danger', invalid: 'bg-danger'}[view.capability] || 'bg-secondary');
    const problem = document.getElementById('notifyConfigProblem');
    problem.hidden = !view.configProblem;
    problem.textContent = view.configProblem ? t('notify.configProblem', {name: view.configProblem}) : '';
    document.getElementById('notifyServer').textContent = view.server || '—';
    document.getElementById('notifySecurity').textContent = view.security || '—';
    document.getElementById('notifyFrom').textContent = view.from || '—';
    document.getElementById('notifyAuth').textContent = view.server ? (view.authenticated ? t('notify.yes') : t('notify.no')) : '—';
    document.getElementById('notifyLastTest').textContent = view.lastTestAt ? notifyFormatTime(view.lastTestAt) + ' (' + (view.lastTestOk ? t('notify.ok') : t('notify.failed')) + ')' : t('notify.never');
    document.getElementById('notifyLastSuccess').textContent = notifyFormatTime(view.lastSuccessAt);
    document.getElementById('notifyLastFailure').textContent = view.lastFailureAt ? notifyFormatTime(view.lastFailureAt) + ' (' + view.lastFailureCategory + ')' : t('notify.never');
    document.getElementById('notifyDropped').textContent = String(view.droppedEvents || 0);
    document.getElementById('notifyEnabled').checked = view.enabled;
    document.getElementById('notifyShowName').checked = view.showRequestName;
    const usable = view.capability !== 'unconfigured' && view.capability !== 'invalid' && view.accountsAvailable;
    document.getElementById('notifyEnabled').disabled = !usable && !view.enabled;
}

async function saveNotificationSettings() {
    const ok = await notifyAction(document.getElementById('notifySettingsSave'), document.getElementById('notifyAdminStatus'),
        () => notifyApi('admin/settings', {
            'enabled': String(document.getElementById('notifyEnabled').checked),
            'showRequestName': String(document.getElementById('notifyShowName').checked),
        }), t('settings.saved'));
    if (ok) await Promise.all([refreshNotificationAdmin(), refreshNotificationMe()]);
}

async function sendNotificationTest() {
    await notifyAction(document.getElementById('notifyTest'), document.getElementById('notifyAdminStatus'),
        () => notifyApi('admin/test'), t('notify.testSent'));
    await refreshNotificationAdmin();
}

// ---- File request integration ----

let requestNotifyMe = null;
let requestNotifyPreparation = 0;
const requestNotifyStatuses = new Map();

async function loadRequestNotifyContext() {
    try {
        requestNotifyMe = await notifyApi('me');
    } catch {
        requestNotifyMe = null;
    }
    return requestNotifyMe;
}

function requestRowOwner(id) {
    const row = id ? document.getElementById('row-' + id) : null;
    return row ? Number(row.dataset.ownerId) : currentUserId;
}

// Prepares the modal checkbox. The checkbox reflects the stored subscription;
// it is only applied after the file request itself was saved.
async function prepareRequestNotifyCheckbox(id) {
    const box = document.getElementById('requestNotifyField');
    if (!box) return;
    const checkbox = document.getElementById('mc_notify');
    const hint = document.getElementById('requestNotifyHint');
    const setup = document.getElementById('requestNotifySetup');
    const owner = requestRowOwner(id) === currentUserId;
    const preparation = ++requestNotifyPreparation;
    checkbox.disabled = true;
    checkbox.checked = false;
    checkbox.indeterminate = !!id;
    setup.hidden = true;
    if (!owner) {
        hint.textContent = t('request.notifyNotOwner');
        return;
    }

    hint.textContent = t('request.notifyLoading');
    const [me, statuses] = await Promise.all([
        requestNotifyMe || loadRequestNotifyContext(),
        id ? notifyApi('requests/status', {ids: id}).catch(() => null) : null,
    ]);
    if (preparation !== requestNotifyPreparation) return;
    const status = id ? statuses?.[id] : null;
    if (id && !status) {
        hint.textContent = t('request.notifyStatusUnavailable');
        return;
    }
    const subscribed = !!status && status.status !== 'off';
    checkbox.indeterminate = false;
    checkbox.checked = subscribed;
    checkbox.dataset.initial = String(subscribed);
    checkbox.dataset.requestId = id || '';
    if (!me || !me.available) {
        checkbox.disabled = !subscribed;
        hint.textContent = t('request.notifyUnavailable');
        return;
    }
    if (!me.verified) {
        checkbox.disabled = !subscribed;
        hint.textContent = t('request.notifyNoEmail');
        setup.hidden = false;
        return;
    }
    checkbox.disabled = false;
    hint.textContent = t('request.notifyTo', {address: me.email}) + (me.globalEnabled ? '' : ' ' + t('request.notifyPaused'));
}

// Captures the checkbox before the save dialog disables its controls.
function readRequestNotifyChoice() {
    const checkbox = document.getElementById('mc_notify');
    if (!checkbox || checkbox.disabled) return null;
    return {wanted: checkbox.checked, changed: String(checkbox.checked) !== checkbox.dataset.initial};
}

// Applies a changed checkbox after the request was saved. Failures never undo
// the saved request; they are reported separately. The result tells the caller
// whether a plain "saved" toast may follow: it must not cover the failure
// message, which already states that the request itself was saved.
async function applyRequestNotify(savedRequest, choice) {
    if (!choice || !choice.changed || !savedRequest || savedRequest.userid !== currentUserId) return true;
    const wanted = choice.wanted;
    try {
        await notifyApi('subscription', {'id': savedRequest.id, 'enabled': String(wanted)});
    } catch (error) {
        showToast(8000, t('request.notifyFailed', {reason: error.message}));
        await refreshRequestNotifyStatuses([savedRequest.id]);
        return false;
    }
    await refreshRequestNotifyStatuses([savedRequest.id]);
    return true;
}

function requestNotifyLabel(status) {
    const reason = status.reason ? t('notify.reason.' + status.reason) : '';
    switch (status.status) {
        case 'on': return t('notify.status.on');
        case 'paused': return t('notify.status.paused', {reason: reason});
        case 'pending': return t('notify.status.pending', {files: status.files || 0});
        case 'sent': return t('notify.status.sent', {time: notifyFormatTime(status.at)});
        case 'error': return t('notify.status.error', {reason: reason});
        default: return '';
    }
}

function renderRequestNotifyStatus(id) {
    const element = document.getElementById('notify-status-' + id);
    if (!element) return;
    const status = requestNotifyStatuses.get(id);
    const text = status ? requestNotifyLabel(status) : '';
    element.textContent = text;
    element.hidden = !text;
    element.classList.toggle('text-warning', !!status && (status.status === 'error' || status.status === 'paused'));
}

async function refreshRequestNotifyStatuses(ids) {
    if (!ids) ids = [...document.querySelectorAll('.filerequest-item')].map(row => row.dataset.id).filter(Boolean);
    for (let i = 0; i < ids.length; i += 100) {
        const chunk = ids.slice(i, i + 100);
        let result;
        try {
            result = await notifyApi('requests/status', {'ids': chunk.join(',')});
        } catch {
            return;
        }
        for (const id of chunk) {
            if (result && result[id]) requestNotifyStatuses.set(id, result[id]); else requestNotifyStatuses.delete(id);
            renderRequestNotifyStatus(id);
        }
    }
}

function initRequestNotifications() {
    // The init script runs before the modal templates below it are parsed,
    // so the first pass defers itself until the document is complete.
    if (document.readyState === 'loading') {
        document.addEventListener('DOMContentLoaded', initRequestNotifications, {once: true});
        return;
    }
    if (!document.getElementById('requestNotifyField')) return;
    loadRequestNotifyContext();
    refreshRequestNotifyStatuses();
}
