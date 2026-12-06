// The template catalog is the only source of image URLs; storage holds an ID only.
function initLoginArt() {
    const panel = document.getElementById('loginArt');
    const image = document.getElementById('loginArtImage');
    if (!panel || !image || panel.dataset.initialized) return;
    const entries = Array.from(panel.querySelectorAll('[data-login-art-id]'));
    if (!entries.length) return;
    panel.dataset.initialized = 'true';
    const storageKey = 'supashare.loginArt';
    function show() {
        let previous;
        try { previous = window.sessionStorage.getItem(storageKey); } catch (_) { /* Optional decoration state. */ }
        let selected = panel.dataset.retry === 'true' && entries.find(entry => entry.dataset.loginArtId === previous);
        if (!selected) selected = entries[Math.floor(Math.random() * entries.length)];
        function load(entry) {
            try { window.sessionStorage.setItem(storageKey, entry.dataset.loginArtId); } catch (_) { /* Login still works. */ }
            image.style.objectPosition = entry.dataset.position || '50% 50%';
            image.src = entry.dataset.loginArtSrc;
        }
        image.onload = () => image.classList.add('is-loaded');
        image.onerror = () => {
            image.classList.remove('is-loaded');
            if (selected !== entries[0]) {
                selected = entries[0];
                load(selected);
            } else {
                image.onerror = null;
                image.onload = null;
                image.removeAttribute('src');
            }
        };
        load(selected);
    }
    const narrow = window.matchMedia('(max-width: 960px)');
    if (narrow.matches) {
        const onResize = () => {
            if (narrow.matches) return;
            narrow.removeEventListener('change', onResize);
            show();
        };
        narrow.addEventListener('change', onResize);
    } else {
        show();
    }
}

function t(key, parameters = {}) {
    let message = (window.gokapiMessages || {})[key] || key;
    return message.replace(/\{(\w+)\}/g, (match, name) =>
        Object.prototype.hasOwnProperty.call(parameters, name) ? String(parameters[name]) : match);
}

// ---- Toast notifications ----
// The toast element is part of some page templates. Pages without one get it
// created lazily, so feedback is never dropped silently.

var toastId;

function ensureToastElement() {
    let notification = document.getElementById("toastnotification");
    if (!notification) {
        notification = document.createElement('div');
        notification.id = 'toastnotification';
        notification.className = 'toastnotification';
        notification.setAttribute('role', 'status');
        notification.setAttribute('aria-live', 'polite');
        notification.setAttribute('aria-atomic', 'true');
        document.body.appendChild(notification);
    }
    return notification;
}

function showToast(timeout, text) {
    const notification = ensureToastElement();
    if (typeof text !== 'undefined')
        notification.innerText = text;
    else
        notification.innerText = notification.dataset.default || '';
    notification.classList.remove('toasterror');
    notification.classList.add("show");

    clearTimeout(toastId);
    toastId = setTimeout(() => {
        hideToast();
    }, timeout);
}

function showErrorToast(text, timeout = 8000) {
    const notification = ensureToastElement();
    notification.innerText = text;
    notification.classList.add('toasterror');
    notification.classList.add("show");

    clearTimeout(toastId);
    toastId = setTimeout(() => {
        hideToast();
    }, timeout);
}

function hideToast() {
    const notification = document.getElementById("toastnotification");
    if (notification) notification.classList.remove("show");
}

// ---- Confirmation modal ----
// Replaces native confirm() with a Bootstrap dialog that is created on demand,
// so no template changes are required on the calling page.

function showConfirmModal(options = {}) {
    return new Promise(resolve => {
        const modal = document.createElement('div');
        modal.className = 'modal';
        modal.tabIndex = -1;
        modal.setAttribute('role', 'dialog');
        modal.innerHTML = '<div class="modal-dialog gokapi-dialog"><div class="modal-content gokapi-dialog">' +
            '<div class="modal-header"><h2 class="modal-title fs-5"></h2></div>' +
            '<div class="modal-body"><p class="confirm-modal-text mb-0"></p></div>' +
            '<div class="modal-footer">' +
            '<button type="button" class="btn btn-outline-light confirm-modal-cancel" data-bs-dismiss="modal"></button>' +
            '<button type="button" class="btn confirm-modal-accept"></button>' +
            '</div></div></div>';
        modal.querySelector('.modal-title').textContent = options.title || t('common.confirm');
        modal.querySelector('.confirm-modal-text').textContent = options.body || '';
        const cancelButton = modal.querySelector('.confirm-modal-cancel');
        cancelButton.textContent = options.cancelText || t('common.cancel');
        const acceptButton = modal.querySelector('.confirm-modal-accept');
        acceptButton.textContent = options.confirmText || t('common.confirm');
        acceptButton.classList.add(options.danger === false ? 'btn-primary' : 'btn-danger');
        document.body.appendChild(modal);

        let settled = false;
        const settle = value => {
            if (settled) return;
            settled = true;
            resolve(value);
        };
        const instance = new bootstrap.Modal(modal);
        acceptButton.addEventListener('click', () => {
            settle(true);
            instance.hide();
        });
        modal.addEventListener('hidden.bs.modal', () => {
            settle(false);
            instance.dispose();
            modal.remove();
        });
        instance.show();
    });
}

function apiErrorMessage(error) {
    const key = 'api.error.' + error.ErrorCode;
    const translated = t(key);
    return translated !== key ? translated : (error.ErrorMessage || t('upload.unknown'));
}

function encodeHeaderText(value) {
    const bytes = new TextEncoder().encode(value);
    return 'base64:' + btoa(Array.from(bytes, byte => String.fromCharCode(byte)).join(''));
}

function languageSwitchBusy() {
    if (typeof isUploading !== 'undefined' && isUploading) return true;
    if (typeof isUploadInProgress !== 'undefined' && isUploadInProgress) return true;
    if (typeof filesMap !== 'undefined' && Array.from(filesMap.values()).some(entry =>
        !entry.removed && (entry.status === 'pending' || entry.status === 'uploading'))) return true;
    if (window.gokapiTransferBusy || window.gokapiFormBusy) return true;
    // Processing continues after Dropzone's queuecomplete event. Containers are
    // removed only after the final file metadata has been received.
    return Array.from(document.querySelectorAll('#uploadstatus .us-container')).some(item =>
        !item.querySelector('.uploaderror'));
}

function switchLanguage(language) {
    if (language !== 'en' && language !== 'zh-CN') return;
    if (window.gokapiFormBusy) {
        showErrorToast(t('settings.wait'), 4000);
        return;
    }
    if (window.gokapiBackupPending) {
        showErrorToast(t('e2e.backupBeforeLanguage'), 5000);
        return;
    }
    if (languageSwitchBusy()) {
        showErrorToast(t('language.busy'), 4000);
        return;
    }
    const target = new URL(window.location.href);
    target.searchParams.set('lang', language);
    window.location.assign(target.href);
}

function getUuid() {
    // Native UUID, not available in insecure environment
    if (typeof crypto !== "undefined" && crypto.randomUUID) {
        return crypto.randomUUID();
    }

    // CSPRNG-backed fallback
    if (typeof crypto !== "undefined" && crypto.getRandomValues) {
        const bytes = new Uint8Array(16);
        crypto.getRandomValues(bytes);

        // RFC 4122 compliance
        bytes[6] = (bytes[6] & 0x0f) | 0x40; // version 4
        bytes[8] = (bytes[8] & 0x3f) | 0x80; // variant 10

        return [...bytes]
            .map((b, i) =>
                (i === 4 || i === 6 || i === 8 || i === 10 ? "-" : "") +
                b.toString(16).padStart(2, "0")
            )
            .join("");
    }

    // If unavailable, Math.random (not cryptographically secure)
    let uuid = "",
        i;
    for (i = 0; i < 36; i++) {
        if (i === 8 || i === 13 || i === 18 || i === 23) {
            uuid += "-";
        } else if (i === 14) {
            uuid += "4";
        } else {
            const r = Math.random() * 16 | 0;
            uuid += (i === 19 ? (r & 0x3) | 0x8 : r).toString(16);
        }
    }
    return uuid;
}


function formatUnixTimestamp(unixTimestamp) {
    const date = new Date(unixTimestamp * 1000);
    const pad = (n) => String(n).padStart(2, '0');

    const year = date.getFullYear();
    const month = pad(date.getMonth() + 1); // months are 0-based
    const day = pad(date.getDate());
    const hours = pad(date.getHours());
    const minutes = pad(date.getMinutes());

    return `${year}-${month}-${day} ${hours}:${minutes}`;
}

function formatTimestampWithNegative(unixTimestamp, negative) {
    if (negative === undefined) {
        negative = t("common.neverUsed");
    }
    if (unixTimestamp == 0) {
        return negative;
    }
    return formatUnixTimestamp(unixTimestamp);
}

function insertFormattedDate(unixTimestamp, id) {
    document.getElementById(id).innerText = formatUnixTimestamp(unixTimestamp);
}

// Upload metadata uses the browser's local time, including the offset in effect
// at the upload instant. Keep the localized fallback for legacy/missing dates.
function insertLocalUploadDate(unixTimestamp, id) {
    const element = document.getElementById(id);
    const timestamp = Number(unixTimestamp);
    const date = new Date(timestamp * 1000);
    if (!element || !Number.isFinite(timestamp) || timestamp <= 0 || Number.isNaN(date.getTime())) return;
    const offset = -date.getTimezoneOffset();
    const pad = value => String(value).padStart(2, '0');
    const zone = `UTC${offset >= 0 ? '+' : '-'}${pad(Math.floor(Math.abs(offset) / 60))}:${pad(Math.abs(offset) % 60)}`;
    element.textContent = `${formatUnixTimestamp(timestamp)} (${zone})`;
    element.dateTime = date.toISOString();
    element.title = date.toISOString();
}

function insertDateWithNegative(unixTimestamp, id, negative) {
    document.getElementById(id).innerText = formatTimestampWithNegative(unixTimestamp, negative);
}

function insertLastOnlineDate(unixTimestamp, id) {
    if ((Date.now() / 1000) - 120 < unixTimestamp) {
        document.getElementById(id).innerText = t("common.online");
        return;
    }
    insertDateWithNegative(unixTimestamp, id, t("users.neverOnline"));
}

function formatFileRequestExpiry(unixTimestamp) {
    if (unixTimestamp == 0) {
        return t("common.never");
    }
    if ((Date.now() / 1000) > unixTimestamp) {
        return t("common.expired");
    }
    return formatUnixTimestamp(unixTimestamp);
}

function insertFileRequestExpiry(unixTimestamp, id) {
    document.getElementById(id).innerText = formatFileRequestExpiry(unixTimestamp);

}

function getReadableSize(bytes) {
    if (!bytes || bytes == 0) return "0 B";
    const units = ["B", "kB", "MB", "GB", "TB"];
    let i = 0;
    while (bytes >= 1024 && i < units.length - 1) {
        bytes /= 1024;
        i++;
    }
    return `${bytes.toFixed(1)} ${units[i]}`;
}


function getReadableSizeInUnit(bytes, unit) {
    if (!bytes || bytes == 0) return "0 B";
    const units = ["B", "kB", "MB", "GB", "TB"];
    let i = 0;
    while (units[i]!=unit && i < units.length - 1) {
        bytes /= 1024;
        i++;
    }
    return `${bytes.toFixed(1)}`;
}


function insertReadableSize(bytes, multiplier, id) {
    document.getElementById(id).innerText = getReadableSize(bytes * multiplier);
}

function insertReadableSizeForcedUnit(bytes, id, unit) {
    document.getElementById(id).innerText = getReadableSizeInUnit(bytes, unit);
}

function insertReadableSizeTwoOutputs(bytes, id, idUnit) {
    let calcNumber;
    let unit;
    if (bytes < 1024) {
        calcNumber = bytes;
        unit = "B";
    } else {
        let result = getReadableSize(bytes);
        calcNumber = result.slice(0, -3);
        unit = result.slice(-2);
    }

    document.getElementById(id).innerText = calcNumber;
    document.getElementById(idUnit).innerText = unit;
}

/**
*
*  Base64 encode / decode
*  http://www.webtoolkit.info/
*
**/
var Base64={_keyStr:"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/=",encode:function(r){var t,e,o,a,h,n,c,d="",C=0;for(r=Base64._utf8_encode(r);C<r.length;)a=(t=r.charCodeAt(C++))>>2,h=(3&t)<<4|(e=r.charCodeAt(C++))>>4,n=(15&e)<<2|(o=r.charCodeAt(C++))>>6,c=63&o,isNaN(e)?n=c=64:isNaN(o)&&(c=64),d=d+this._keyStr.charAt(a)+this._keyStr.charAt(h)+this._keyStr.charAt(n)+this._keyStr.charAt(c);return d},decode:function(r){var t,e,o,a,h,n,c="",d=0;for(r=r.replace(/[^A-Za-z0-9\+\/\=]/g,"");d<r.length;)t=this._keyStr.indexOf(r.charAt(d++))<<2|(a=this._keyStr.indexOf(r.charAt(d++)))>>4,e=(15&a)<<4|(h=this._keyStr.indexOf(r.charAt(d++)))>>2,o=(3&h)<<6|(n=this._keyStr.indexOf(r.charAt(d++))),c+=String.fromCharCode(t),64!=h&&(c+=String.fromCharCode(e)),64!=n&&(c+=String.fromCharCode(o));return c=Base64._utf8_decode(c)},_utf8_encode:function(r){r=r.replace(/\r\n/g,"\n");for(var t="",e=0;e<r.length;e++){var o=r.charCodeAt(e);o<128?t+=String.fromCharCode(o):o>127&&o<2048?(t+=String.fromCharCode(o>>6|192),t+=String.fromCharCode(63&o|128)):(t+=String.fromCharCode(o>>12|224),t+=String.fromCharCode(o>>6&63|128),t+=String.fromCharCode(63&o|128))}return t},_utf8_decode:function(r){for(var t="",e=0,o=c1=c2=0;e<r.length;)(o=r.charCodeAt(e))<128?(t+=String.fromCharCode(o),e++):o>191&&o<224?(c2=r.charCodeAt(e+1),t+=String.fromCharCode((31&o)<<6|63&c2),e+=2):(c2=r.charCodeAt(e+1),c3=r.charCodeAt(e+2),t+=String.fromCharCode((15&o)<<12|(63&c2)<<6|63&c3),e+=3);return t}};
